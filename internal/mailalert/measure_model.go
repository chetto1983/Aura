package mailalert

import (
	"context"
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/chetto1983/aura/internal/decide"
)

// Decider asks the decision model one question about state: decide.Client.Choose on a route.
type Decider func(ctx context.Context, state string, q decide.Question) (decide.Answer, error)

// Arm is one model arm on the test half, at the threshold Sweep chose on the tune half.
// InputTokens counts both halves' calls.
type Arm struct {
	Name        string
	Threshold   float64
	Score       Score
	InputTokens int
}

// ModelReport is the arms that finished. Stopped is the error class of the call that ended the
// rest: a failed call is never scored, so an arm it cut prints no score at all.
type ModelReport struct {
	Arms    []Arm
	Stopped string
}

// runModel scores the model with the user's examples, then with their sentence as well when there
// is one: without it the second arm would repeat the first.
func runModel(ctx context.Context, d Decider, sentence string, tune, test []Marked) *ModelReport {
	arms := []struct{ name, sentence string }{{"model_examples", ""}}
	if strings.TrimSpace(sentence) != "" {
		arms = append(arms, struct{ name, sentence string }{"model_sentence", sentence})
	}
	report := &ModelReport{}
	for _, a := range arms {
		arm, err := runArm(ctx, d, a.sentence, tune, test)
		if err != nil {
			report.Stopped = decide.ErrorClass(err)
			return report
		}
		arm.Name = a.name
		report.Arms = append(report.Arms, arm)
	}
	return report
}

func runArm(ctx context.Context, d Decider, sentence string, tune, test []Marked) (Arm, error) {
	onTune, tuneTokens, err := alertProbabilities(ctx, d, sentence, tune, tune)
	if err != nil {
		return Arm{}, err
	}
	onTest, testTokens, err := alertProbabilities(ctx, d, sentence, tune, test)
	if err != nil {
		return Arm{}, err
	}
	arm := Arm{Threshold: Sweep(tune, onTune), InputTokens: tuneTokens + testTokens}
	for _, it := range test {
		arm.Score.add(onTest[it.Mail.key()] >= arm.Threshold, it.Yes)
	}
	return arm, nil
}

// alertProbabilities asks about each mail, with its examples drawn from the tune half. An answer
// with no usable probability for alert is malformed: read as 0, or as NaN, which passes no
// threshold, it would score a silent no.
func alertProbabilities(ctx context.Context, d Decider, sentence string, tune, mails []Marked) (map[string]float64, int, error) {
	p := make(map[string]float64, len(mails))
	tokens := 0
	for _, it := range mails {
		picked := Examples(tune, it.Mail, exampleCount)
		ex := make([]Example, len(picked))
		for i, e := range picked {
			ex[i] = Example{Text: e.Text, Yes: e.Yes}
		}
		q, state := Ask(it.Ctx, it.Text, ex, sentence)
		answer, err := d(ctx, state, q)
		if err != nil {
			return nil, 0, err
		}
		alert, ok := answer.Probabilities[optionAlert]
		if !ok || math.IsNaN(alert) || alert < 0 || alert > 1 {
			return nil, 0, fmt.Errorf("%w: no probability for %s", decide.ErrMalformed, optionAlert)
		}
		p[it.Mail.key()] = alert
		tokens += answer.InputTokens
	}
	return p, tokens, nil
}

func (m ModelReport) writeText(w io.Writer) {
	for _, arm := range m.Arms {
		_, _ = fmt.Fprintf(w, "%s_threshold: %.2f\n", arm.Name, arm.Threshold)
		writeScore(w, arm.Name, arm.Score)
		_, _ = fmt.Fprintf(w, "%s_input_tokens: %d\n", arm.Name, arm.InputTokens)
	}
	if m.Stopped != "" {
		_, _ = fmt.Fprintf(w, "model_stopped: %s\n", m.Stopped)
	}
}
