package mailalert

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// DefaultThreshold is the probability an alert needs until the person's answers tune it.
	DefaultThreshold = 0.5
	// dailyModelCalls is how many mails a person's day sends to the decision model (spec, Volume):
	// past it the baseline decides until midnight in their zone.
	dailyModelCalls = 200
	// askMargin is how much of the run a mail must find left to be started: its reads, two arm
	// lookups and a decision call. Later mail waits unjudged for the next tick (Review Focus 4).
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

// CleanSentence is the person's criterion as it is kept: on one line, with no control character,
// which Postgres text would refuse, and at most SentenceRunes characters.
func CleanSentence(s string) (string, error) {
	s = oneLine(s)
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

// SettingsStore reads a person's settings; a person who never chose has the defaults.
type SettingsStore interface {
	Get(ctx context.Context, identityID string) (Settings, error)
}

// model is what one tick asks the decision model with: the person's settings, their example pool,
// and the calls left in their day. A nil *model is the route switched off: the baseline decides.
type model struct {
	decide            Decider
	settings          Settings
	pool              []Marked
	left              int
	memory, documents ArmLookup
}

// model reads what the tick asks with, and runs the day's tag pass first so its marks are in the
// pool. A read that fails fails the tick before any mail is judged: a mail asked without the
// person's criterion or examples would be judged on a guess.
func (w *Watch) model(ctx context.Context, identityID string, now time.Time) (*model, string, error) {
	if w.Decide == nil {
		return nil, "", nil
	}
	settings := defaultSettings
	if w.Settings != nil {
		var err error
		if settings, err = w.Settings.Get(ctx, identityID); err != nil {
			return nil, "", err
		}
	}
	tags := w.tagPass(ctx, identityID, settings, now)
	pool, err := w.Ledger.Pool(ctx, identityID, now.Add(-ledgerKeep))
	if err != nil {
		return nil, "", err
	}
	calls, err := w.Ledger.ModelCallsSince(ctx, identityID, startOfDay(now, w.zone(ctx, identityID)))
	if err != nil {
		return nil, "", err
	}
	return &model{
		decide: w.Decide, settings: settings, pool: pool, left: dailyModelCalls - calls,
		memory: w.Memory, documents: w.Documents,
	}, tags, nil
}

// startOfDay is the midnight that began now's day in loc.
func startOfDay(now time.Time, loc *time.Location) time.Time {
	local := now.In(loc)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
}

// judge decides each fresh mail and returns every row, an unjudged one included, so the next tick
// asks again and a mail past the two days is dropped with a ledger line. The mails' work runs on a
// context that ends settleGrace before the run, and a mail is not started with less than askMargin
// of it left: what was decided before the end is kept.
func (w *Watch) judge(ctx context.Context, fresh []Mail, m *model, t *tally) ([]Row, []alert) {
	work, cancel := context.WithCancel(ctx)
	if deadline, ok := ctx.Deadline(); ok {
		work, cancel = context.WithDeadline(ctx, deadline.Add(-settleGrace))
	}
	defer cancel()
	g := NewGatherer(w.Mail, w.CRM)
	rows := make([]Row, 0, len(fresh))
	var alerts []alert
	for _, mail := range fresh {
		row, alerted := w.judgeOne(work, g, mail, m)
		t.count(row, alerted)
		if alerted {
			alerts = append(alerts, alert{row: row, kind: mail.Kind})
		}
		rows = append(rows, row)
	}
	return rows, alerts
}

func hasTime(ctx context.Context) bool {
	deadline, ok := ctx.Deadline()
	return ctx.Err() == nil && (!ok || time.Until(deadline) >= askMargin)
}

// judgeOne is one mail's row and whether it is alerted. List mail is skipped before any lookup. A
// mail whose context, text, arm or decision could not be had stays unjudged, its text kept when
// it was read: never quiet on a guess.
func (w *Watch) judgeOne(ctx context.Context, g *Gatherer, mail Mail, m *model) (Row, bool) {
	row := Row{Key: mail.ledgerKey(), Received: mail.Received, Verdict: VerdictUnjudged}
	if mail.Bulk {
		row.Verdict = VerdictSkippedList
		return row, false
	}
	if !hasTime(ctx) {
		return row, false
	}
	x, err := g.Gather(ctx, mail)
	if err != nil {
		return row, false
	}
	if row.Text, err = ReadText(ctx, w.Mail, mail); err != nil {
		return row, false
	}
	row.Reason = reasonLine(x)
	switch {
	case m == nil:
		return settled(row, Baseline(x))
	case m.left <= 0:
		row.Verdict = VerdictBaselineCap
		return row, Baseline(x)
	}
	p, err := m.ask(ctx, x, mail, row.Text)
	if err != nil {
		return row, false
	}
	m.left--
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

// ask is the model's probability of alert for the mail, with its examples from the pool and the
// person's arms on the judged mail alone.
func (m *model) ask(ctx context.Context, x Context, mail Mail, text Text) (float64, error) {
	background, err := m.background(ctx, mail, text)
	if err != nil {
		return 0, err
	}
	text.Background = background
	q, state := Ask(x, text, examplesFor(m.pool, mail), m.settings.Sentence)
	answer, err := m.decide(ctx, state, q)
	if err != nil {
		return 0, err
	}
	return alertProbability(answer)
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
		if errors.Is(err, ErrNotConfigured) {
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
