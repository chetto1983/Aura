package mailalert

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/gofermail"

	"github.com/chetto1983/aura/internal/decide"
)

const (
	// DefaultThreshold is the probability an alert needs until the person's answers tune it.
	DefaultThreshold = 0.5
	// dailyModelCalls is how many decision calls a person's day starts, answered or not (spec,
	// Volume; ruling 7): past it the baseline decides until midnight in their zone.
	dailyModelCalls = 200
	// askMargin is how much of the run a mail must find left to be started, and its decision call
	// too: the reads and two arm lookups come first and can eat into it. Later mail waits unjudged
	// for the next tick (Review Focus 4).
	askMargin = 30 * time.Second
	// settleGrace is the run kept for the write: the mail's work ends that much before the run
	// does, and a run that ended anyway still writes what it decided (m1).
	settleGrace = 10 * time.Second
	// The reason of a model's alert when no context fact held.
	reasonSentence = "secondo il tuo criterio"
	reasonExamples = "simile alle mail che hai segnato"
	// armJoin puts the memory and document texts on the judged mail's one arm line.
	armJoin = " | "
)

// A person's answers on an alert, as the ledger's feedback column holds them.
const (
	FeedbackUseful    = "useful"
	FeedbackNotUseful = "not_useful"
)

// ErrSentenceTooLong is a criterion past SentenceRunes characters.
var ErrSentenceTooLong = errors.New("the sentence is longer than 300 characters")

var (
	errCapped = errors.New("the day's decision calls are spent")
	errNoTime = errors.New("too little of the run is left for a decision call")
	errDown   = errors.New("the decision model failed earlier in this tick")
	errArm    = errors.New("an arm the person switched on failed")
)

// CleanSentence is the person's criterion as it is kept: on one line, with no control character,
// which Postgres text would refuse, and at most SentenceRunes characters.
func CleanSentence(s string) (string, error) {
	s = gofermail.OneLine(s)
	if utf8.RuneCountInString(s) > SentenceRunes {
		return "", ErrSentenceTooLong
	}
	return s, nil
}

// Settings is what the person chose for their alerts, and when the day's tag pass last ran.
type Settings struct {
	Sentence          string
	Memory, Documents bool
	Threshold         float64
	TagsReadAt        time.Time
}

// defaultSettings is a person who never chose: no criterion, no arm, the starting threshold.
var defaultSettings = Settings{Threshold: DefaultThreshold}

// SettingsStore reads a person's settings, a person who never chose having the defaults, and keeps
// the threshold their marks tuned.
type SettingsStore interface {
	Get(ctx context.Context, identityID string) (Settings, error)
	SetThreshold(ctx context.Context, identityID string, threshold float64) error
}

// model is what one tick asks the decision model with: the person's settings and example pool, and
// the ledger that counts the calls of their day, which began at day. capped is the counter having
// refused one this tick, and asked the calls started. A nil *model is the route switched off: the
// baseline decides.
type model struct {
	decide            Decider
	settings          Settings
	pool              []Marked
	memory, documents ArmLookup
	ledger            Ledger
	identityID        string
	day               time.Time
	capped            bool
	asked             int
	// failures are the decision calls that failed and answered the ones that were answered, class
	// the last failure's: the tick's summary names it, and an hour of them alarms.
	failures, answered int
	class              string
	// down is a failure that was the route's, not one question's: the rest of the tick's mail waits
	// unjudged for the next one instead of failing one call each.
	down bool
}

// model reads what the tick asks with. It runs the day's tag pass first, so its marks are in the
// pool and the scored points, then tunes the threshold on those points; both note their outcome in
// t. A settings or pool read that fails fails the tick before any mail is judged: a mail asked
// without the person's criterion or examples would be judged on a guess.
func (w *Watch) model(ctx context.Context, identityID string, now time.Time, t *tally) (*model, error) {
	if w.Decide == nil {
		return nil, nil
	}
	settings := defaultSettings
	if w.Settings != nil {
		var err error
		if settings, err = w.Settings.Get(ctx, identityID); err != nil {
			return nil, err
		}
	}
	t.tags = w.tagPass(ctx, identityID, settings, now)
	pool, err := w.Ledger.Pool(ctx, identityID, now.Add(-ledgerKeep))
	if err != nil {
		return nil, err
	}
	settings.Threshold, t.retune = w.retune(ctx, identityID, settings.Threshold, now)
	return &model{
		decide: w.Decide, settings: settings, pool: pool, memory: w.Memory, documents: w.Documents,
		ledger: w.Ledger, identityID: identityID, day: startOfDay(now, w.zone(ctx, identityID)),
	}, nil
}

// startOfDay is the midnight that began now's day in loc.
func startOfDay(now time.Time, loc *time.Location) time.Time {
	local := now.In(loc)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
}

// judge decides each fresh mail and returns every row, an unjudged one included, so the next tick
// asks again and a mail past the two days is dropped with a ledger line. The mails' work runs on a
// context that ends settleGrace before the run, and neither a mail nor its decision call is started
// with less than askMargin of it left: what was decided before the end is kept. reach says how far
// the mail got, which the clock reads.
func (w *Watch) judge(ctx context.Context, fresh []Mail, m *model, t *tally) ([]Row, []alert, reach) {
	var work context.Context
	var cancel context.CancelFunc
	if deadline, ok := ctx.Deadline(); ok {
		work, cancel = context.WithDeadline(ctx, deadline.Add(-settleGrace))
	} else {
		work, cancel = context.WithCancel(ctx)
	}
	defer cancel()
	g := NewGatherer(w.Mail, w.CRM)
	rows := make([]Row, 0, len(fresh))
	var alerts []alert
	var r reach
	for _, mail := range fresh {
		row, alerted := w.judgeOne(work, g, mail, m, &r)
		t.count(row, alerted)
		if alerted {
			alerts = append(alerts, alert{row: row, kind: mail.Kind})
		}
		rows = append(rows, row)
	}
	if m != nil {
		t.asked = m.asked
		if m.failures > 0 {
			t.model = m.class
		}
	}
	return rows, alerts, r
}

func hasTime(ctx context.Context) bool {
	deadline, ok := ctx.Deadline()
	return ctx.Err() == nil && (!ok || time.Until(deadline) >= askMargin)
}

// judgeOne is one mail's row and whether it is alerted, and how far it got in r. List mail is
// skipped before any lookup, and a mail with no sender, who has nothing to look up, is settled by
// the baseline at once (m7). A mail whose context, text, arm or decision could not be had stays
// unjudged, its text kept when it was read: never quiet on a guess. A mail whose question the route
// refused is settled by the baseline: the same question gets the same refusal (Ruling 13).
func (w *Watch) judgeOne(ctx context.Context, g *Gatherer, mail Mail, m *model, r *reach) (Row, bool) {
	row := Row{Key: mail.ledgerKey(), Received: mail.Received, Verdict: VerdictUnjudged}
	switch {
	case mail.Bulk:
		row.Verdict = VerdictSkippedList
		return row, false
	case gofermail.BareAddress(mail.From) == "":
		return settled(row, Baseline(Context{}))
	case !hasTime(ctx):
		return row, false
	}
	x, err := g.Gather(ctx, mail)
	if err == nil {
		row.Text, err = ReadText(ctx, w.Mail, mail)
	}
	if err != nil {
		return r.miss(ctx, row)
	}
	row.Reason = reasonLine(x)
	if m == nil {
		r.gathered++
		return settled(row, Baseline(x))
	}
	p, err := m.ask(ctx, x, mail, row.Text)
	if errors.Is(err, errArm) {
		return r.miss(ctx, row)
	}
	r.gathered++
	switch {
	case errors.Is(err, errCapped):
		return baselineRow(row, Baseline(x), VerdictBaselineCap, VerdictBaselineCapAlerted)
	case decide.RequestRefused(err):
		return baselineRow(row, Baseline(x), VerdictBaselineRejected, VerdictBaselineRejectedAlerted)
	case err != nil:
		return row, false
	}
	threshold := m.settings.Threshold
	row.Probability, row.Threshold = &p, &threshold
	if p >= threshold && row.Reason == "" {
		row.Reason = reasonExamples
		if m.settings.Sentence != "" {
			row.Reason = reasonSentence
		}
	}
	return settled(row, p >= threshold)
}

func settled(row Row, alerted bool) (Row, bool) {
	row.Verdict = VerdictQuiet
	if alerted {
		row.Verdict = VerdictAlerted
	}
	return row, alerted
}

// baselineRow is a mail the baseline decided in the model's place, past the day's calls or because
// the route refused its question. Its row says which, and whether it alerted, so one it did not
// alert past the cap is an example of "no" (Task 2 m2).
func baselineRow(row Row, alerted bool, quiet, alert Verdict) (Row, bool) {
	row.Verdict = quiet
	if alerted {
		row.Verdict = alert
	}
	return row, alerted
}

// miss is a mail whose context, text or arms could not be had: it stays unjudged, and counts for
// the clock unless the run had already ended.
func (r *reach) miss(ctx context.Context, row Row) (Row, bool) {
	if ctx.Err() == nil {
		r.missed++
	}
	return row, false
}

// ask is the model's probability of alert for the mail, with its examples from the pool and the
// person's arms on the judged mail alone. It is errCapped once the day's calls are spent, errDown
// once the route failed in this tick, and errArm when an arm fails.
func (m *model) ask(ctx context.Context, x Context, mail Mail, text Text) (float64, error) {
	if m.capped {
		return 0, errCapped
	}
	if m.down {
		return 0, errDown
	}
	background, err := m.background(ctx, mail, text)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", errArm, err)
	}
	text.Background = background
	q, state := Ask(x, text, examplesFor(m.pool, mail), m.settings.Sentence)
	if err := m.take(ctx); err != nil {
		return 0, err
	}
	return m.answer(ctx, state, q)
}

// take counts the decision call about to start: only with askMargin of the run left, and only
// while the day has calls left, every call started counting whether or not it is answered (I1).
func (m *model) take(ctx context.Context) error {
	if !hasTime(ctx) {
		return errNoTime
	}
	taken, err := m.ledger.TakeModelCall(ctx, m.identityID, m.day)
	if err != nil {
		return err
	}
	if !taken {
		m.capped = true
		return errCapped
	}
	m.asked++
	return nil
}

// background is the arms the person switched on, each cut at armRunes, on one line. An arm whose
// mount the person does not have gives no text, as a CRM they do not have gives no facts (Ruling
// 4); one that fails fails the mail.
func (m *model) background(ctx context.Context, mail Mail, text Text) (string, error) {
	var parts []string
	for _, arm := range []struct {
		on     bool
		name   string
		lookup ArmLookup
	}{{m.settings.Memory, ArmMemory, m.memory}, {m.settings.Documents, ArmDocuments, m.documents}} {
		query := armQuery(arm.name, mail, text)
		if !arm.on || arm.lookup == nil || query == "" {
			continue
		}
		found, err := arm.lookup(ctx, query, mail.Received)
		if errors.Is(err, gofermail.ErrNotConfigured) {
			continue
		}
		if err != nil {
			return "", err
		}
		if found = armText(found); found != "" {
			parts = append(parts, found)
		}
	}
	return strings.Join(parts, armJoin), nil
}
