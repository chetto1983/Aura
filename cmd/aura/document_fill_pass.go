package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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
type decisionModel struct {
	route  func(context.Context) (decide.Route, error)
	client decide.Client
	now    func() time.Time

	service string
	pause   pause
}

// asker is the model to ask now, nil when it is off, has no key (decide.ErrNoCredential) or is
// paused. The route is read each time, so a change in Servizi counts at once and ends the pause of
// the service it leaves.
func (m *decisionModel) asker(ctx context.Context) (docfill.Asker, error) {
	route, err := m.route(ctx)
	if err != nil {
		return nil, err
	}
	if service := route.BaseURL + " " + route.Model; service != m.service {
		m.service, m.pause = service, pause{}
	}
	if route.Off() || m.now().Before(m.pause.until) {
		return nil, nil
	}
	if route.Hosted() {
		if key, err := route.Key(ctx); err != nil || key == "" {
			return nil, decide.ErrNoCredential
		}
	}
	return routedAsker{model: m, route: route}, nil
}

type routedAsker struct {
	model *decisionModel
	route decide.Route
}

// Ask puts the questions and keeps the pause: an answer, or a refusal of this one request, says the
// service works.
func (a routedAsker) Ask(ctx context.Context, state string, qs []decide.Question) ([]decide.Answer, error) {
	limited, cancel := context.WithTimeout(ctx, decisionTimeout)
	defer cancel()
	answers, err := a.model.client.Ask(limited, a.route, state, qs)
	switch {
	case err == nil || decide.RequestRefused(err):
		a.model.pause = pause{}
	case ctx.Err() == nil:
		a.model.pause.failed(a.model.now())
	}
	return answers, err
}

// documentFiller is the store a documentFillPass fills: *docfields.Store in production.
type documentFiller interface {
	FillDue(ctx context.Context, identityID string, limit int, model bool) ([]docfields.DocumentText, error)
	FillTypes(ctx context.Context, identityID string) (types []docfields.Label, left []string, err error)
	Fill(ctx context.Context, identityID string, doc docfields.DocumentText, values, guesses []docfields.Value, model bool) error
}

// documentFillPass gives one identity's papers their fields after documentFieldsPass has applied the
// person's rules, one paper at a time, the newest first
// (docs/superpowers/specs/2026-12-27-documents-like-paperless-design.md, section 2).
type documentFillPass struct {
	identityID string
	fields     documentFiller
	model      *decisionModel
	language   func(ctx context.Context, identityID string) (locale.Lang, error)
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
		docfill.Paper{FileName: doc.FileName, Text: doc.Text, HeaderPairs: doc.HeaderPairs}, lists)
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	answered := asker != nil && (askErr == nil || decide.RequestRefused(askErr))
	if err := p.fields.Fill(ctx, p.identityID, doc, valuesOf(result.Values), valuesOf(result.Guesses), answered); err != nil {
		p.writes.failed(p.model.now())
		return 0, err
	}
	p.writes = pause{}
	slog.Info("documents filled", "identity", p.identityID, "documents", 1, "values", len(result.Values), "guesses", len(result.Guesses),
		"model", answered, "ms", time.Since(started).Milliseconds(), "error", decide.ErrorClass(errors.Join(askErr, offErr)))
	return 1, nil
}

func (p *documentFillPass) lists(ctx context.Context) (docfill.Lists, error) {
	language, err := p.language(ctx, p.identityID)
	if err != nil {
		return docfill.Lists{}, fmt.Errorf("fill documents: read the profile: %w", err)
	}
	labels, left, err := p.fields.FillTypes(ctx, p.identityID)
	if err != nil {
		return docfill.Lists{}, err
	}
	own := make([]docfill.Name, 0, len(labels))
	for _, label := range labels {
		own = append(own, docfill.Name{ID: label.ID, Name: label.Name})
	}
	return docfill.Lists{Types: docfill.Types(own, left, language), Language: language}, nil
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
	profiles := onboarding.NewProfileStore(pool)
	language := func(ctx context.Context, identityID string) (locale.Lang, error) {
		answers, _, err := profiles.Load(ctx, identityID)
		return locale.ResolveLang(answers.Lang), err
	}
	worker := newRuntimeIngestionWorker("document fill pass", &runtimeTenantIngestionProcessor{
		identities:     identity.New(pool),
		width:          1,
		workerIDPrefix: "aura-document-fill",
		heat:           heat,
		retainWorkers:  true,
		worker: func(identityID, _ string) runtimeIngestionProcessor {
			return &documentFillPass{identityID: identityID, fields: fields, model: model, language: language}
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
