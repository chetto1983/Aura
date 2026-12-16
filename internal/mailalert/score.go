package mailalert

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"time"
)

// Marked is one window mail, whether the operator tagged it, and its gathered context.
type Marked struct {
	Mail Mail
	Yes  bool
	Ctx  Context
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

// Arms counts the mails that hit each context fact. DealHits is a deal of any stage: Relaticle's
// search does not say which are open.
type Arms struct{ InCRM, DealHits, WroteBefore, OwnThread, List int }

// Report is one measurement: counts and scores, never a mail. Gone is tagged mail that is not in
// the window's inbox; ErrorsYes and ErrorsNo are window mail whose context could not be gathered.
// Neither is in a score.
type Report struct {
	Yes, No, Gone, ErrorsYes, ErrorsNo int
	ArmsYes, ArmsNo                    Arms
	Tune, Test                         int
	Baseline                           Score
}

const splitSeed = 20261216

// Measure marks the window's inbox mail by tag, gathers each one's context, and scores the
// baseline on the test half. An account that could not be read fails the measurement: its mail
// would count as gone or as untagged for want of a read.
func Measure(ctx context.Context, c Caller, crm CRM, tag string, from, to time.Time) (Report, error) {
	if tag == "" || to.Before(from) {
		return Report{}, errors.New("a tag and a window that ends after it starts")
	}
	inbox, failed, err := InboxBetween(ctx, c, from, to)
	if err != nil {
		return Report{}, err
	}
	if len(failed) > 0 {
		return Report{}, fmt.Errorf("%d accounts could not be read (%v)", len(failed), kinds(failed))
	}
	tagged, err := Tagged(ctx, c, tag, from, to)
	if err != nil {
		return Report{}, err
	}
	pending := map[string]bool{}
	for _, m := range tagged {
		pending[m.Account+"/"+m.ID] = true
	}
	var r Report
	var marked []Marked
	g := NewGatherer(c, crm)
	for _, m := range inbox {
		id := m.Account + "/" + m.ID
		isYes := pending[id]
		delete(pending, id)
		x, err := g.Gather(ctx, m)
		if err != nil {
			if ctx.Err() != nil {
				return Report{}, ctx.Err()
			}
			if isYes {
				r.ErrorsYes++
			} else {
				r.ErrorsNo++
			}
			continue
		}
		marked = append(marked, Marked{Mail: m, Yes: isYes, Ctx: x})
		r.count(isYes, x)
	}
	r.Gone = len(pending)
	tune, test := Split(marked, splitSeed)
	r.Tune, r.Test = len(tune), len(test)
	for _, it := range test {
		r.Baseline.add(Baseline(it.Ctx), it.Yes)
	}
	return r, nil
}

func (r *Report) count(yes bool, x Context) {
	arms := &r.ArmsNo
	if yes {
		r.Yes++
		arms = &r.ArmsYes
	} else {
		r.No++
	}
	for _, arm := range []struct {
		hit bool
		n   *int
	}{{x.InCRM, &arms.InCRM}, {x.OpenDeal, &arms.DealHits}, {x.WroteBefore, &arms.WroteBefore}, {x.OwnThread, &arms.OwnThread}, {x.List, &arms.List}} {
		if arm.hit {
			*arm.n++
		}
	}
}

// WriteText prints the report as key: value lines, each arm split by the operator's mark.
func (r Report) WriteText(w io.Writer) {
	_, _ = fmt.Fprintf(w, "yes: %d\nno: %d\ngone: %d\ncontext_errors_yes: %d\ncontext_errors_no: %d\n", r.Yes, r.No, r.Gone, r.ErrorsYes, r.ErrorsNo)
	for _, arm := range []struct {
		name    string
		yes, no int
	}{
		{"in_crm", r.ArmsYes.InCRM, r.ArmsNo.InCRM}, {"deal_hits", r.ArmsYes.DealHits, r.ArmsNo.DealHits},
		{"wrote_before", r.ArmsYes.WroteBefore, r.ArmsNo.WroteBefore}, {"own_thread", r.ArmsYes.OwnThread, r.ArmsNo.OwnThread},
		{"list", r.ArmsYes.List, r.ArmsNo.List},
	} {
		_, _ = fmt.Fprintf(w, "%s_yes: %d\n%s_no: %d\n", arm.name, arm.yes, arm.name, arm.no)
	}
	_, _ = fmt.Fprintf(w, "tune: %d\ntest: %d\nbaseline_tp: %d\nbaseline_fp: %d\nbaseline_fn: %d\nbaseline_tn: %d\n"+
		"baseline_precision: %.3f\nbaseline_recall: %.3f\nbaseline_f05: %.3f\n",
		r.Tune, r.Test, r.Baseline.TP, r.Baseline.FP, r.Baseline.FN, r.Baseline.TN,
		r.Baseline.Precision(), r.Baseline.Recall(), r.Baseline.F05())
}
