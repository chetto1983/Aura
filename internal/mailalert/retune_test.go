package mailalert

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// sweepPoints are TestSweepPicksBestF05's points, each repeated times: the same F0.5 ratios.
func sweepPoints(times int) []Scored {
	var points []Scored
	for range times {
		points = append(points,
			Scored{Probability: 0.62, Yes: true}, Scored{Probability: 0.7, Yes: true},
			Scored{Probability: 0.58}, Scored{Probability: 0.4}, Scored{Probability: 0.2})
	}
	return points
}

func TestRetuneNeedsBothMarks(t *testing.T) {
	for name, c := range map[string]struct {
		yes, no int
		ok      bool
	}{
		"none":         {0, 0, false},
		"four yes":     {4, 9, false},
		"four no":      {9, 4, false},
		"five of each": {5, 5, true},
	} {
		var points []Scored
		for i := range c.yes {
			points = append(points, Scored{Probability: 0.5 + float64(i)/100, Yes: true})
		}
		for i := range c.no {
			points = append(points, Scored{Probability: 0.3 + float64(i)/100})
		}
		if _, ok := Retune(points); ok != c.ok {
			t.Errorf("%s: ok %v, want %v", name, ok, c.ok)
		}
	}
}

func TestRetuneUsesSweepOptimum(t *testing.T) {
	threshold, ok := Retune(sweepPoints(3))
	if !ok || threshold != 0.6 {
		t.Fatalf("threshold %v, %v; want plan 1's Sweep optimum 0.6", threshold, ok)
	}
}

// scoredRow is a mail out of the tick's two days that the model gave p, marked by mark: "yes" a
// tag, FeedbackUseful or FeedbackNotUseful an answer.
func scoredRow(ledger *fakeLedger, now time.Time, id string, p float64, mark string) {
	k := Key{Account: "a1", MessageID: id}
	ledger.rows[k] = Row{
		Key: k, Received: now.Add(-5 * 24 * time.Hour), Verdict: VerdictQuiet, Probability: &p,
		Text: Text{From: "Z <z" + id + "@other.it>", Subject: "Passata " + id, Lead: "una riga"},
	}
	switch mark {
	case "yes":
		ledger.tagged[k] = true
	default:
		ledger.feedback[k] = mark
	}
}

func seedScored(ledger *fakeLedger, now time.Time, points []Scored) {
	for i, s := range points {
		mark := FeedbackNotUseful
		if s.Yes {
			mark = "yes"
			if i%2 == 0 {
				mark = FeedbackUseful
			}
		}
		scoredRow(ledger, now, fmt.Sprintf("s%d", i), s.Probability, mark)
	}
}

// The person's answers move the threshold before the tick judges: a mail at 0.59 that 0.5 would
// alert stays quiet at the tuned 0.6, and its row says so.
func TestTickRetunesAndRecordsThreshold(t *testing.T) {
	now := fixedNow()
	ledger := newFakeLedger()
	seedScored(ledger, now, sweepPoints(3))
	g := tickWorld(now, row("1", "a1", "eve@y.it", now.Add(-time.Minute)))
	settings := &fakeSettings{s: chosen("")}
	w := tickWatch(g, &fakeCRM{}, ledger, now)
	w.Decide, w.Settings = (&tickDecider{p: map[string]float64{"1": 0.59}}).decide, settings
	out := tick(t, w)
	if len(settings.set) != 1 || settings.set[0] != 0.6 {
		t.Fatalf("thresholds kept %v, want [0.6]", settings.set)
	}
	judged := ledger.rows[Key{Account: "a1", MessageID: "1"}]
	if judged.Verdict != VerdictQuiet || judged.Threshold == nil || *judged.Threshold != 0.6 {
		t.Fatalf("judged row %+v, want quiet at 0.6", judged)
	}
	if out.Notice != "" || !strings.HasSuffix(out.Summary, " retune=0.60 failing=none") {
		t.Fatalf("notice %q, summary %q", out.Notice, out.Summary)
	}
}

// A threshold the marks leave where it is is not written again, and too few marks write nothing.
func TestTickKeepsAThresholdTheMarksDoNotMove(t *testing.T) {
	now := fixedNow()
	for name, c := range map[string]struct {
		points []Scored
		stored float64
	}{
		"already tuned": {sweepPoints(3), 0.6},
		"too few marks": {sweepPoints(2), DefaultThreshold},
	} {
		ledger := newFakeLedger()
		seedScored(ledger, now, c.points)
		settings := &fakeSettings{s: chosen("")}
		settings.s.Threshold = c.stored
		w := tickWatch(tickWorld(now), &fakeCRM{}, ledger, now)
		w.Decide, w.Settings = (&tickDecider{}).decide, settings
		out := tick(t, w)
		if len(settings.set) != 0 || strings.Contains(out.Summary, "retune") {
			t.Errorf("%s: thresholds kept %v, summary %q", name, settings.set, out.Summary)
		}
	}
}

// A retune that cannot read or keep the marks leaves the stored threshold in use and says so in
// the summary: the alerts go on, and the next tick tries again.
func TestRetuneFailureKeepsTheThreshold(t *testing.T) {
	now := fixedNow()
	broken := errors.New("ledger down")
	for name, breakIt := range map[string]func(*fakeLedger, *fakeSettings){
		"read":  func(l *fakeLedger, _ *fakeSettings) { l.failScored = broken },
		"write": func(_ *fakeLedger, s *fakeSettings) { s.setErr = broken },
	} {
		ledger := newFakeLedger()
		seedScored(ledger, now, sweepPoints(3))
		settings := &fakeSettings{s: chosen("")}
		breakIt(ledger, settings)
		g := tickWorld(now, row("1", "a1", "eve@y.it", now.Add(-time.Minute)))
		w := tickWatch(g, &fakeCRM{}, ledger, now)
		w.Decide, w.Settings = (&tickDecider{p: map[string]float64{"1": 0.59}}).decide, settings
		out := tick(t, w)
		judged := ledger.rows[Key{Account: "a1", MessageID: "1"}]
		if judged.Verdict != VerdictAlerted || *judged.Threshold != DefaultThreshold || !strings.Contains(out.Summary, " retune=failed ") {
			t.Errorf("%s: row %+v, summary %q", name, judged, out.Summary)
		}
	}
}

// marks builds points at the given probabilities, yes or no.
func marks(yes bool, probabilities ...float64) []Scored {
	out := make([]Scored, len(probabilities))
	for i, p := range probabilities {
		out[i] = Scored{Probability: p, Yes: yes}
	}
	return out
}

// Answers with little signal make alerting every marked mail the best cut, and every grid cut up to
// the lowest mark scores the same: the threshold must not fall to the grid's floor and start
// alerting mail the model scored 0.30.
func TestRetuneDoesNotFallOnLittleSignal(t *testing.T) {
	points := append(marks(true, 0.55, 0.6, 0.7, 0.8, 0.9), marks(false, 0.6, 0.7, 0.8, 0.9, 0.95)...)
	threshold, ok := Retune(points)
	if !ok || threshold < DefaultThreshold {
		t.Fatalf("threshold %v, %v; want %v or higher", threshold, ok, DefaultThreshold)
	}
}

// Of equal cuts the retune takes the highest: every cut from 0.45 to 0.70 separates these marks.
func TestRetuneTakesTheHighestOfEqualCuts(t *testing.T) {
	points := append(marks(true, 0.7, 0.7, 0.7, 0.7, 0.7), marks(false, 0.4, 0.4, 0.4, 0.4, 0.4)...)
	if threshold, ok := Retune(points); !ok || threshold != 0.7 {
		t.Fatalf("threshold %v, %v; want 0.7", threshold, ok)
	}
}

// A scored point carries the pool's one mark: the answer, else the tag, else "no" for a mail not
// alerted. An alerted mail nobody answered is no point.
func TestScoredPointsMarkAsThePoolDoes(t *testing.T) {
	for name, c := range map[string]struct {
		verdict          Verdict
		tagged           bool
		feedback         string
		yes, wantPointed bool
	}{
		"quiet, unmarked":           {verdict: VerdictQuiet, wantPointed: true},
		"quiet, tagged":             {verdict: VerdictQuiet, tagged: true, yes: true, wantPointed: true},
		"alerted, unmarked":         {verdict: VerdictAlerted},
		"alerted, not useful, tag":  {verdict: VerdictAlerted, tagged: true, feedback: FeedbackNotUseful, wantPointed: true},
		"alerted, useful":           {verdict: VerdictAlerted, feedback: FeedbackUseful, yes: true, wantPointed: true},
		"capped, alerted, unmarked": {verdict: VerdictBaselineCapAlerted},
	} {
		point, ok := scoredPoint(0.4, c.verdict, c.tagged, c.feedback)
		if ok != c.wantPointed || (ok && (point.Yes != c.yes || point.Probability != 0.4)) {
			t.Errorf("%s: %+v, %v", name, point, ok)
		}
	}
}
