package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/decide"
	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/docfill"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/locale"
	"github.com/chetto1983/aura/internal/onboarding"
	"github.com/chetto1983/aura/internal/settings"
)

// decisionTimeout bounds one request: a paper with every question took 40 s on four threads of a
// laptop (spikes/documents-fill/FINDINGS.md, "Time and calls").
const decisionTimeout = 2 * time.Minute

// fillPauses are the waits after each failure in a row; the last one repeats.
var fillPauses = []time.Duration{time.Minute, 5 * time.Minute, 25 * time.Minute, time.Hour}

// pause holds back what keeps failing. It lives in memory: a restart begins again from the first wait.
type pause struct {
	failures int
	until    time.Time
}

func (p *pause) failed(now time.Time) {
	p.until = now.Add(fillPauses[min(p.failures, len(fillPauses)-1)])
	p.failures++
}

// decisionModel is the installation's decision model as the fill pass asks it: one for every
// identity, so one failure pauses it for all. The pass's single worker is its only user.
//
// A failure can be the service's or one paper's: OpenRouter answers 403 for a flagged text too, and
// a dense paper may time out every time. So a paused service is tried again with docfill.Sample,
// which is nobody's paper: while the sample fails the service is down, and a paper that fails again
// once the sample was answered is at fault itself.
type decisionModel struct {
	route  func(context.Context) (decide.Route, error)
	client decide.Client
	now    func() time.Time

	service string
	pause   pause
	down    bool
	failed  map[string]bool
}

// asker is the model to ask now, nil when it is off, has no key (decide.ErrNoCredential) or is
// down. The route is read each time, so a change in Servizi counts at once and forgets the failures
// of the service it leaves.
func (m *decisionModel) asker(ctx context.Context) (docfill.Asker, error) {
	route, err := m.route(ctx)
	if err != nil {
		return nil, err
	}
	if service := route.BaseURL + " " + route.Model; service != m.service {
		m.service, m.pause, m.down, m.failed = service, pause{}, false, map[string]bool{}
	}
	if route.Off() || m.now().Before(m.pause.until) {
		return nil, nil
	}
	if route.Hosted() {
		if key, err := route.Key(ctx); err != nil || key == "" {
			return nil, decide.ErrNoCredential
		}
	}
	asker := routedAsker{client: m.client, route: route}
	if m.down {
		err := docfill.TryService(ctx, asker)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil && !decide.RequestRefused(err) {
			m.pause.failed(m.now())
			return nil, nil
		}
		// The count of failures stays until a paper is answered.
		m.down = false
	}
	return asker, nil
}

// heard keeps what came of asking about a paper, and reports whether that was the last time: it was
// answered, or refused, or failed for a second time with the service working in between.
func (m *decisionModel) heard(paper string, err error) (settled bool) {
	if err == nil || decide.RequestRefused(err) || m.failed[paper] && !ofTheAccount(err) {
		delete(m.failed, paper)
		m.pause = pause{}
		return true
	}
	m.failed[paper], m.down = true, true
	m.pause.failed(m.now())
	return false
}

// ofTheAccount is a failure no paper can cause: the key, the credits or the rate.
func ofTheAccount(err error) bool {
	switch decide.ErrorStatus(err) {
	case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusTooManyRequests:
		return true
	}
	return false
}

type routedAsker struct {
	client decide.Client
	route  decide.Route
}

func (a routedAsker) Ask(ctx context.Context, state string, qs []decide.Question) ([]decide.Answer, error) {
	ctx, cancel := context.WithTimeout(ctx, decisionTimeout)
	defer cancel()
	return a.client.Ask(ctx, a.route, state, qs)
}

// documentFiller is the store a documentFillPass fills: *docfields.Store in production.
type documentFiller interface {
	FillDue(ctx context.Context, identityID string, limit int, model bool) ([]docfields.DocumentText, error)
	FillTypes(ctx context.Context, identityID string) (types []docfields.Label, left []string, err error)
	Labels(ctx context.Context, identityID string, kind docfields.Kind) ([]docfields.Label, error)
	Fill(ctx context.Context, identityID string, doc docfields.DocumentText, values, guesses []docfields.Value, model bool) error
}

// answersReader reads what a person said of themselves: their language, their name and their firms.
type answersReader func(ctx context.Context, identityID string) (onboarding.Answers, error)

func profilesOf(pool *pgxpool.Pool) answersReader {
	store := onboarding.NewProfileStore(pool)
	return func(ctx context.Context, identityID string) (onboarding.Answers, error) {
		answers, _, err := store.Load(ctx, identityID)
		return answers, err
	}
}

// ownNames is how the rules pass knows the person's own names.
func ownNames(profile answersReader) docfields.OwnNames {
	return func(ctx context.Context, identityID string) (func(string) bool, error) {
		answers, err := profile(ctx, identityID)
		if err != nil {
			return nil, err
		}
		return docfill.OwnNames(answers.Name, answers.Company).Is, nil
	}
}

// documentFillPass gives one identity's papers their fields after documentFieldsPass has applied the
// person's rules, one paper at a time, the newest first
// (docs/superpowers/specs/2026-12-27-documents-like-paperless-design.md, section 2).
type documentFillPass struct {
	identityID string
	fields     documentFiller
	model      *decisionModel
	profile    answersReader
	// writes holds back an identity whose store refuses what was found: its paper stays due, and
	// each try costs a request to the model.
	writes pause
}

// ProcessOnce fills one paper. A failure of the service is not an error of the pass: the paper is
// filled by its text alone, and stays due for when there is a model.
func (p *documentFillPass) ProcessOnce(ctx context.Context) (int, error) {
	if p.model.now().Before(p.writes.until) {
		return 0, nil
	}
	asker, offErr := p.model.asker(ctx)
	if offErr != nil && !errors.Is(offErr, decide.ErrNoCredential) {
		return 0, fmt.Errorf("fill documents: %w", offErr)
	}
	docs, err := p.fields.FillDue(ctx, p.identityID, 1, asker != nil)
	if err != nil || len(docs) == 0 {
		return 0, err
	}
	lists, err := p.lists(ctx)
	if err != nil {
		return 0, err
	}
	doc, started := docs[0], time.Now()
	result, askErr := docfill.Recognise(ctx, asker, docfill.Measured,
		docfill.Paper{FileName: doc.FileName, Text: doc.Text, HeaderPairs: doc.HeaderPairs, Held: doc.Held}, lists)
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	settled := asker != nil && p.model.heard(strings.Join([]string{p.identityID, doc.SourceKey, doc.IndexedAt}, "\x00"), askErr)
	if err := p.fields.Fill(ctx, p.identityID, doc, valuesOf(result.Values), valuesOf(result.Guesses), settled); err != nil {
		p.writes.failed(p.model.now())
		return 0, err
	}
	p.writes = pause{}
	slog.Info("documents filled", "identity", p.identityID, "documents", 1, "values", len(result.Values), "guesses", len(result.Guesses),
		"model", settled, "ms", time.Since(started).Milliseconds(), "error", decide.ErrorClass(errors.Join(askErr, offErr)))
	return 1, nil
}

func (p *documentFillPass) lists(ctx context.Context) (docfill.Lists, error) {
	profile, err := p.profile(ctx, p.identityID)
	if err != nil {
		return docfill.Lists{}, fmt.Errorf("fill documents: read the profile: %w", err)
	}
	types, left, err := p.fields.FillTypes(ctx, p.identityID)
	if err != nil {
		return docfill.Lists{}, err
	}
	correspondents, err := p.fields.Labels(ctx, p.identityID, docfields.KindCounterparty)
	if err != nil {
		return docfill.Lists{}, err
	}
	confirmed := slices.DeleteFunc(slices.Clone(correspondents), func(l docfields.Label) bool { return l.AddedByAura })
	language := locale.ResolveLang(profile.Lang)
	return docfill.Lists{Types: docfill.Types(listNames(types), left, language), Correspondents: listNames(confirmed),
		Own: docfill.OwnNames(profile.Name, profile.Company), Language: language}, nil
}

func listNames(labels []docfields.Label) []docfill.Name {
	out := make([]docfill.Name, 0, len(labels))
	for _, label := range labels {
		out = append(out, docfill.Name{ID: label.ID, Name: label.Name})
	}
	return out
}

func valuesOf(found []docfill.Found) []docfields.Value {
	out := make([]docfields.Value, 0, len(found))
	for _, f := range found {
		v := docfields.Value{Field: f.Field, ValueKey: f.Name.ID}
		switch {
		case f.Date != "":
			v.ValueKey = f.Date
		case f.Name.ID == "":
			v = docfields.Proposed(f.Field, f.Name.Name)
		default:
			v.Display = f.Name.Name
		}
		v.SetBy, v.Evidence = docfields.SetByExtractor, f.Evidence
		if f.ByModel {
			v.SetBy = docfields.SetByClassifier
		}
		out = append(out, v)
	}
	return out
}

// newDocumentFillWorker runs the fill pass over the identities heat holds, one paper of one identity
// at a time. The worker of an identity is kept for its pause.
func newDocumentFillWorker(cfg *config.Config, pool *pgxpool.Pool, fields *docfields.Store, heat *identityHeat) *runtimeIngestionWorker {
	model := &decisionModel{route: decisionRoute(cfg, pool), now: time.Now}
	profile := profilesOf(pool)
	worker := newRuntimeIngestionWorker("document fill pass", &runtimeTenantIngestionProcessor{
		identities:     identity.New(pool),
		width:          1,
		workerIDPrefix: "aura-document-fill",
		heat:           heat,
		retainWorkers:  true,
		worker: func(identityID, _ string) runtimeIngestionProcessor {
			return &documentFillPass{identityID: identityID, fields: fields, model: model, profile: profile}
		},
	}, runtimeIngestionPollInterval)
	worker.interruptible = true
	return worker
}

// decisionRoute reads the decision model the cockpit sets. A settings store that cannot be opened
// fails every pass: the route is unknown.
func decisionRoute(cfg *config.Config, pool *pgxpool.Pool) func(context.Context) (decide.Route, error) {
	store, err := settings.NewStore(pool, cfg.AuthulaSecret)
	if err != nil {
		return func(context.Context) (decide.Route, error) { return decide.Route{}, err }
	}
	return func(ctx context.Context) (decide.Route, error) {
		return settings.DecideRoute(ctx, store, bootDecideLookup)
	}
}
