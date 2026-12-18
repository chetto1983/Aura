package mailalert

import (
	"context"
	"fmt"
	"io"
	"math"
	"slices"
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
// rest, and StoppedStatus its HTTP status, 0 for none: a failed call is never scored, so an arm it
// cut prints no score at all. Reads is set when a context arm's lookups ran, and ArmStopped when
// every one of them failed.
type ModelReport struct {
	Arms          []Arm
	Reads         *ArmReads
	ArmStopped    *ArmStop
	Stopped       string
	StoppedStatus int
}

// stoppedEmptyHalf is the stop when a half holds no mail: a threshold swept on nothing, or a score
// over nothing, would print as a measurement.
const stoppedEmptyHalf = "empty_half"

// stoppedEmptyWindow is the baseline's stop when no mail was scored. The test half takes the larger
// half of each mark, so it is empty only when the window is, and its zeros would print as a score.
const stoppedEmptyWindow = "empty_window"

type armPlan struct {
	name, sentence string
	withArm        bool
}

// modelPlan is the model with the user's examples, then with their sentence as well when there is
// one: without it the second arm would repeat the first. With a context arm, the reference is the
// sentence arm when there is a sentence, else the examples arm, and the arm runs once on top of it.
// armName is "" for no context arm.
func modelPlan(sentence, armName string) []armPlan {
	examples := armPlan{name: "model_examples"}
	if strings.TrimSpace(sentence) == "" {
		if armName == "" {
			return []armPlan{examples}
		}
		return []armPlan{examples, {name: "model_" + armName, withArm: true}}
	}
	withSentence := armPlan{name: "model_sentence", sentence: sentence}
	if armName == "" {
		return []armPlan{examples, withSentence}
	}
	return []armPlan{withSentence, {name: "model_" + armName, sentence: sentence, withArm: true}}
}

func runModel(ctx context.Context, req Request, tune, test []Marked) *ModelReport {
	report := &ModelReport{}
	if len(tune) == 0 || len(test) == 0 {
		report.Stopped = stoppedEmptyHalf
		return report
	}
	armName := ""
	if req.Arm != nil {
		armName = req.ArmName
	}
	for _, p := range modelPlan(req.Sentence, armName) {
		var texts map[string]string
		if p.withArm {
			var reads ArmReads
			var err error
			texts, reads, err = readArm(ctx, armName, req.Arm, slices.Concat(tune, test))
			if class := armStopClass(err); class != "" {
				report.Reads = &reads
				report.ArmStopped = &ArmStop{Name: p.name, Class: class, Status: decide.ErrorStatus(err)}
				return report
			}
			if err != nil {
				report.stop(err)
				return report
			}
			report.Reads = &reads
		}
		scored, err := runArm(ctx, req.Decide, p.sentence, texts, tune, test)
		if err != nil {
			report.stop(err)
			return report
		}
		scored.Name = p.name
		report.Arms = append(report.Arms, scored)
	}
	return report
}

func (m *ModelReport) stop(err error) {
	m.Stopped, m.StoppedStatus = decide.ErrorClass(err), decide.ErrorStatus(err)
}

func runArm(ctx context.Context, d Decider, sentence string, arm map[string]string, tune, test []Marked) (Arm, error) {
	onTune, tuneTokens, err := alertProbabilities(ctx, d, sentence, arm, tune, tune)
	if err != nil {
		return Arm{}, err
	}
	onTest, testTokens, err := alertProbabilities(ctx, d, sentence, arm, tune, test)
	if err != nil {
		return Arm{}, err
	}
	scored := Arm{Threshold: Sweep(tune, onTune), InputTokens: tuneTokens + testTokens}
	for _, it := range test {
		scored.Score.add(onTest[it.Mail.key()] >= scored.Threshold, it.Yes)
	}
	return scored, nil
}

// alertProbabilities asks about each mail, with its examples drawn from the tune half and its
// arm text, when arm is set, on the judged mail alone: the examples stay as the reference shows
// them, so the arm is the only difference.
func alertProbabilities(ctx context.Context, d Decider, sentence string, arm map[string]string, tune, mails []Marked) (map[string]float64, int, error) {
	p := make(map[string]float64, len(mails))
	tokens := 0
	for _, it := range mails {
		judged := it.Text
		if arm != nil {
			judged = WithArm(judged, arm[it.Mail.key()])
		}
		q, state := Ask(it.Ctx, judged, examplesFor(tune, it.Mail), sentence)
		answer, err := d(ctx, state, q)
		if err != nil {
			return nil, 0, err
		}
		alert, err := alertProbability(answer)
		if err != nil {
			return nil, 0, err
		}
		p[it.Mail.key()] = alert
		tokens += answer.InputTokens
	}
	return p, tokens, nil
}

// alertProbability is the answer's probability for alert. One that is missing, NaN or outside
// [0, 1] is malformed: read as 0, or as NaN, which passes no threshold, it would be a silent no,
// and the ledger's CHECK would refuse the whole tick's rows.
func alertProbability(answer decide.Answer) (float64, error) {
	alert, ok := answer.Probabilities[optionAlert]
	if !ok || math.IsNaN(alert) || alert < 0 || alert > 1 {
		return 0, fmt.Errorf("%w: no probability for %s", decide.ErrMalformed, optionAlert)
	}
	return alert, nil
}

func (m ModelReport) writeText(w io.Writer) {
	if m.Reads != nil {
		writeByMark(w, "arm_empty", m.Reads.Empty)
		writeByMark(w, "arm_errors", m.Reads.Errors)
	}
	for _, arm := range m.Arms {
		_, _ = fmt.Fprintf(w, "%s_threshold: %.2f\n", arm.Name, arm.Threshold)
		writeScore(w, arm.Name, arm.Score)
		_, _ = fmt.Fprintf(w, "%s_input_tokens: %d\n", arm.Name, arm.InputTokens)
	}
	if m.ArmStopped != nil {
		writeStop(w, m.ArmStopped.Name, m.ArmStopped.Class, m.ArmStopped.Status)
	}
	if m.Stopped != "" {
		writeStop(w, "model", m.Stopped, m.StoppedStatus)
	}
}

// writeStop prints the stop's class, then its HTTP status when it has one: a number, never the body.
func writeStop(w io.Writer, name, class string, status int) {
	_, _ = fmt.Fprintf(w, "%s_stopped: %s\n", name, class)
	if status != 0 {
		_, _ = fmt.Fprintf(w, "%s_stopped_status: %d\n", name, status)
	}
}
