package mailalert

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"time"

	"github.com/chetto1983/aura/internal/gofermail"
)

// Marked is one window mail, whether the operator tagged it, its gathered context, and its text
// when the model arms read it.
type Marked struct {
	Mail Mail
	Yes  bool
	Ctx  Context
	Text Text
}

// Baseline is the dumb rule the decision model has to beat.
func Baseline(x Context) bool {
	return x.InCRM || x.WroteBefore || x.OwnThread
}

// Split halves items into tune and test. Yeses and nos are shuffled by seed and halved apart,
// so both halves keep the yeses; an odd one goes to test.
func Split(items []Marked, seed int64) (tune, test []Marked) {
	// A reproducible shuffle, not a secret: the same seed must give the same split.
	rng := rand.New(rand.NewPCG(uint64(seed), 0)) //nolint:gosec // G404: reproducibility is the point
	for _, want := range []bool{true, false} {
		var stratum []Marked
		for _, it := range items {
			if it.Yes == want {
				stratum = append(stratum, it)
			}
		}
		rng.Shuffle(len(stratum), func(i, j int) { stratum[i], stratum[j] = stratum[j], stratum[i] })
		half := len(stratum) / 2
		tune = append(tune, stratum[:half]...)
		test = append(test, stratum[half:]...)
	}
	return tune, test
}

// Score is a confusion matrix: predicted against the operator's mark.
type Score struct{ TP, FP, FN, TN int }

func (s *Score) add(predicted, actual bool) {
	switch {
	case predicted && actual:
		s.TP++
	case predicted:
		s.FP++
	case actual:
		s.FN++
	default:
		s.TN++
	}
}

func ratio(num, den int) float64 {
	if den == 0 {
		return 0
	}
	return float64(num) / float64(den)
}

// Precision is the share of predicted yeses that are yes; 0 when none were predicted.
func (s Score) Precision() float64 { return ratio(s.TP, s.TP+s.FP) }

// Recall is the share of yeses that were predicted; 0 when there are none.
func (s Score) Recall() float64 { return ratio(s.TP, s.TP+s.FN) }

// F05 weighs precision over recall: an alert that is wrong costs more than one that is late.
func (s Score) F05() float64 {
	p, r := s.Precision(), s.Recall()
	if p == 0 && r == 0 {
		return 0
	}
	return 1.25 * p * r / (0.25*p + r)
}

// Arms counts the scored mails that hit each context fact. DealHits is a deal of any stage:
// Relaticle's search does not say which are open.
type Arms struct{ InCRM, DealHits, WroteBefore, OwnThread int }

// ByMark counts mails by the operator's mark.
type ByMark struct{ Yes, No int }

func (b *ByMark) add(yes bool) {
	if yes {
		b.Yes++
	} else {
		b.No++
	}
}

// Report is one measurement: counts and scores, never a mail. Scored is the mail both halves are
// drawn from. Gone is tagged mail that is not in the window's inbox; ListSkipped is list mail,
// skipped before every arm (spec, step 2); ContextErrors and ReadErrors are mail whose context or
// text could not be read. None of them is in a score. Model is nil when no model was asked.
type Report struct {
	Scored, ListSkipped, ContextErrors, ReadErrors ByMark
	Gone                                           int
	ArmsYes, ArmsNo                                Arms
	Tune, Test                                     int
	Baseline                                       Score
	Model                                          *ModelReport
}

// Request is one measurement: the window's inbox mail tagged Tag is the yes. With Decide set, the
// decision model's arms run on the same halves as the baseline; Sentence is the user's own
// criterion, empty for none, and Arm the lookup of the context arm ArmName (ArmMemory or
// ArmDocuments) to measure, nil for none.
type Request struct {
	Tag      string
	From, To time.Time
	Decide   Decider
	Sentence string
	ArmName  string
	Arm      ArmLookup
}

const splitSeed = 20261216

// Measure marks the window's inbox mail by tag, scores the baseline on the test half, then the
// model arms when asked. An account that could not be read fails the measurement: its mail would
// count as gone or as untagged for want of a read.
func Measure(ctx context.Context, c gofermail.Caller, crm CRM, req Request) (Report, error) {
	if req.Tag == "" || req.To.Before(req.From) {
		return Report{}, errors.New("a tag and a window that ends after it starts")
	}
	inbox, failed, err := InboxBetween(ctx, c, req.From, req.To)
	if err != nil {
		return Report{}, err
	}
	if len(failed) > 0 {
		return Report{}, fmt.Errorf("%d accounts could not be read (%v)", len(failed), kinds(failed))
	}
	tagged, err := Tagged(ctx, c, req.Tag, req.From, req.To)
	if err != nil {
		return Report{}, err
	}
	pending := map[string]bool{}
	for _, m := range tagged {
		pending[m.key()] = true
	}
	var r Report
	marked, err := r.mark(ctx, c, crm, inbox, pending, req.Decide != nil)
	if err != nil {
		return Report{}, err
	}
	r.Gone = len(pending)
	tune, test := Split(marked, splitSeed)
	r.Tune, r.Test = len(tune), len(test)
	for _, it := range test {
		r.Baseline.add(Baseline(it.Ctx), it.Yes)
	}
	if req.Decide != nil {
		r.Model = runModel(ctx, req, tune, test)
	}
	return r, nil
}

// mark takes each inbox mail off pending and keeps the ones every arm can score. List mail is
// skipped before its context is gathered, and before the split, so both halves are stratified on
// the mail that is scored. withText reads each kept mail's text, which the model arms need.
func (r *Report) mark(ctx context.Context, c gofermail.Caller, crm CRM, inbox []Mail, pending map[string]bool, withText bool) ([]Marked, error) {
	var marked []Marked
	g := NewGatherer(c, crm)
	for _, m := range inbox {
		yes := pending[m.key()]
		delete(pending, m.key())
		if m.Bulk {
			r.ListSkipped.add(yes)
			continue
		}
		it := Marked{Mail: m, Yes: yes}
		var err error
		if it.Ctx, err = g.Gather(ctx, m); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			r.ContextErrors.add(yes)
			continue
		}
		if withText {
			if it.Text, err = ReadText(ctx, c, m); err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				r.ReadErrors.add(yes)
				continue
			}
		}
		marked = append(marked, it)
		r.count(yes, it.Ctx)
	}
	return marked, nil
}

func (r *Report) count(yes bool, x Context) {
	r.Scored.add(yes)
	arms := &r.ArmsNo
	if yes {
		arms = &r.ArmsYes
	}
	for _, arm := range []struct {
		hit bool
		n   *int
	}{{x.InCRM, &arms.InCRM}, {x.OpenDeal, &arms.DealHits}, {x.WroteBefore, &arms.WroteBefore}, {x.OwnThread, &arms.OwnThread}} {
		if arm.hit {
			*arm.n++
		}
	}
}

// WriteText prints the report as key: value lines, each count split by the operator's mark. The
// read errors and the model arms print only when the model was asked.
func (r Report) WriteText(w io.Writer) {
	_, _ = fmt.Fprintf(w, "yes: %d\nno: %d\ngone: %d\n", r.Scored.Yes, r.Scored.No, r.Gone)
	type count struct {
		name string
		by   ByMark
	}
	counts := []count{
		{"list_skipped", r.ListSkipped}, {"context_errors", r.ContextErrors},
		{"in_crm", ByMark{r.ArmsYes.InCRM, r.ArmsNo.InCRM}}, {"deal_hits", ByMark{r.ArmsYes.DealHits, r.ArmsNo.DealHits}},
		{"wrote_before", ByMark{r.ArmsYes.WroteBefore, r.ArmsNo.WroteBefore}}, {"own_thread", ByMark{r.ArmsYes.OwnThread, r.ArmsNo.OwnThread}},
	}
	if r.Model != nil {
		counts = append(counts, count{"read_errors", r.ReadErrors})
	}
	for _, c := range counts {
		writeByMark(w, c.name, c.by)
	}
	_, _ = fmt.Fprintf(w, "tune: %d\ntest: %d\n", r.Tune, r.Test)
	if r.Test == 0 {
		writeStop(w, "baseline", stoppedEmptyWindow, 0)
	} else {
		writeScore(w, "baseline", r.Baseline)
	}
	if r.Model != nil {
		r.Model.writeText(w)
	}
}

func writeByMark(w io.Writer, name string, b ByMark) {
	_, _ = fmt.Fprintf(w, "%s_yes: %d\n%s_no: %d\n", name, b.Yes, name, b.No)
}

func writeScore(w io.Writer, name string, s Score) {
	_, _ = fmt.Fprintf(w, "%s_tp: %d\n%s_fp: %d\n%s_fn: %d\n%s_tn: %d\n", name, s.TP, name, s.FP, name, s.FN, name, s.TN)
	_, _ = fmt.Fprintf(w, "%s_precision: %.3f\n%s_recall: %.3f\n%s_f05: %.3f\n", name, s.Precision(), name, s.Recall(), name, s.F05())
}
