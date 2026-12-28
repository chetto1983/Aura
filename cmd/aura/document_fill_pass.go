package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/decide"
	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/docfill"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/locale"
	"github.com/chetto1983/aura/internal/onboarding"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/chetto1983/aura/internal/settings"
)

// documentFiller is the store a documentFillPass fills: *docfields.Store in production.
type documentFiller interface {
	FillDue(ctx context.Context, identityID string, limit int, there docfields.Models) ([]docfields.DocumentText, error)
	FillTypes(ctx context.Context, identityID string) (types []docfields.Label, left []string, err error)
	Labels(ctx context.Context, identityID string, kind docfields.Kind) ([]docfields.Label, error)
	Fill(ctx context.Context, identityID string, doc docfields.DocumentText, found docfields.Filling) error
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
// (docs/superpowers/specs/2026-12-27-documents-like-paperless-design.md, section 2). A paper is read
// with the decision model, and what is still empty is asked to the chat model in a second reading: what
// the first found is on the page meanwhile, and a restart does not ask it again.
type documentFillPass struct {
	identityID string
	fields     documentFiller
	model      *decisionModel
	chat       *chatModel
	profile    answersReader
	// writes holds back an identity whose store refuses what was found: its paper stays due, and
	// each try costs a request to the model.
	writes pause
}

// ProcessOnce reads one paper once. A failure of a service is not an error of the pass: the paper keeps
// what was found without it, and stays due for when it is back.
func (p *documentFillPass) ProcessOnce(ctx context.Context) (int, error) {
	if p.model.now().Before(p.writes.until) {
		return 0, nil
	}
	asker, waiting, offErr := p.model.asker(ctx)
	if offErr != nil && !errors.Is(offErr, decide.ErrNoCredential) {
		return 0, fmt.Errorf("fill documents: %w", offErr)
	}
	// While the decision model is down its papers wait for it: they do not all go to the paid other.
	var writer docfill.Writer
	var chatErr error
	if !waiting {
		if writer, chatErr = p.chat.writer(ctx, p.identityID); ctx.Err() != nil {
			return 0, ctx.Err()
		}
	}
	there := docfields.Models{Decision: asker != nil, Chat: writer != nil}
	docs, err := p.fields.FillDue(ctx, p.identityID, 1, there)
	if err != nil {
		return 0, err
	}
	if len(docs) == 0 {
		p.forget(there)
		return 0, nil
	}
	lists, err := p.lists(ctx)
	if err != nil {
		return 0, err
	}
	doc, started := docs[0], time.Now()
	paper := docfill.Paper{FileName: doc.FileName, Text: doc.Text, HeaderPairs: doc.HeaderPairs, Held: doc.Held}
	var read reading
	if !doc.Filled || doc.Waits.Decision && there.Decision {
		read = p.recognise(ctx, asker, doc, paper, lists)
		read.err = errors.Join(read.err, offErr, chatErr)
	} else {
		read = p.askChat(ctx, writer, doc, paper, lists)
	}
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	if err := p.fields.Fill(ctx, p.identityID, doc, read.Filling); err != nil {
		p.writes.failed(p.model.now())
		return 0, err
	}
	p.writes = pause{}
	slog.Info("documents filled", "identity", p.identityID, "documents", 1, "values", len(read.Values), "guesses", len(read.Guesses),
		"model", read.byModel, "chat", read.byChat, "ms", time.Since(started).Milliseconds(), "error", fillErrorClass(read.err))
	return 1, nil
}

// forget is for when nothing waits for the models there are.
func (p *documentFillPass) forget(there docfields.Models) {
	if there.Decision {
		p.model.forget(p.identityID)
	}
	if there.Chat {
		p.chat.forget(p.identityID)
	}
}

// reading is what one reading of a paper gives the store and the log: byModel and byChat say which
// model answered.
type reading struct {
	docfields.Filling
	byModel, byChat bool
	err             error
}

// recognise reads a paper with the decision model, or by its text alone when asker is nil.
func (p *documentFillPass) recognise(ctx context.Context, asker *routedAsker, doc docfields.DocumentText, paper docfill.Paper, lists docfill.Lists) reading {
	var model docfill.Asker
	if asker != nil {
		model = asker
	}
	result, err := docfill.Recognise(ctx, model, docfill.Measured, paper, lists)
	if ctx.Err() != nil {
		return reading{err: ctx.Err()}
	}
	asked := asker != nil && asker.asked
	settled := asker != nil && (!asked || p.model.heard(versionOf(p.identityID, doc), err))
	for _, found := range result.Values {
		paper.Held = append(paper.Held, found.Field)
	}
	return reading{byModel: asked && err == nil, err: err, Values: valuesOf(result.Values), Guesses: valuesOf(result.Guesses),
		Waits: docfields.Models{Decision: !settled, Chat: doc.Waits.Chat && docfill.OpenToChat(paper, lists)}}
}

// askChat asks the chat model for the fields still empty. The guesses stay under those it leaves so.
func (p *documentFillPass) askChat(ctx context.Context, writer docfill.Writer, doc docfields.DocumentText, paper docfill.Paper, lists docfill.Lists) reading {
	asked := docfill.OpenToChat(paper, lists)
	found, err := docfill.AskChat(ctx, writer, paper, lists)
	if ctx.Err() != nil {
		return reading{err: ctx.Err()}
	}
	settled := !asked || p.chat.heard(versionOf(p.identityID, doc), err)
	values := valuesOf(found)
	for i := range values {
		values[i].SetBy = docfields.SetByLLM
	}
	return reading{byChat: asked && err == nil, err: err, Values: values, SameGuesses: true,
		Waits: docfields.Models{Decision: doc.Waits.Decision, Chat: !settled}}
}

func versionOf(identityID string, doc docfields.DocumentText) string {
	return paperKey(identityID, doc.SourceKey, doc.IndexedAt)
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
// at a time. The worker of an identity is kept for its pauses. chats is nil when the installation has
// no chat models by person.
func newDocumentFillWorker(cfg *config.Config, pool *pgxpool.Pool, fields *docfields.Store, heat *identityHeat, chats *runner.IdentityLLMResolver) *runtimeIngestionWorker {
	model := &decisionModel{route: decisionRoute(cfg, pool), now: time.Now}
	profile := profilesOf(pool)
	worker := newRuntimeIngestionWorker("document fill pass", &runtimeTenantIngestionProcessor{
		identities:     identity.New(pool),
		width:          1,
		workerIDPrefix: "aura-document-fill",
		heat:           heat,
		retainWorkers:  true,
		worker: func(identityID, _ string) runtimeIngestionProcessor {
			chat := &chatModel{now: time.Now}
			if chats != nil {
				chat.snapshot = chats.SnapshotFor
			}
			return &documentFillPass{identityID: identityID, fields: fields, model: model, chat: chat, profile: profile}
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
