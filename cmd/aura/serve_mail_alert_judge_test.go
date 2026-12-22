package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/gofermail"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/decide"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mailalert"
)

// countingCaller fails every call and counts them: a tick that must not read mail reads none.
type countingCaller struct{ calls int }

func (c *countingCaller) Call(context.Context, string, map[string]any) (string, error) {
	c.calls++
	return "", errors.New("no mail here")
}

// The route is read on every tick, as the cockpit may change it at any time. A route that is off
// gives the baseline; one that cannot be read fails the tick before any mail is read, so the
// baseline never settles a mail as quiet for want of a read (fail closed).
func TestTheMailAlertTickReadsTheRouteEachTick(t *testing.T) {
	for name, c := range map[string]struct {
		route decide.Route
		on    bool
	}{
		"off":        {decide.Route{}, false},
		"no base":    {decide.Route{Model: "liquid/d1.3-ultra"}, false},
		"local":      {decide.Route{BaseURL: "http://decide:8080"}, true},
		"openrouter": {decide.Route{BaseURL: "https://openrouter.ai/api/v1", Model: "liquid/d1.3-ultra"}, true},
	} {
		ticker := mailAlertTicker{route: func(context.Context) (decide.Route, error) { return c.route, nil }}
		d, err := ticker.decider(context.Background())
		if err != nil || (d != nil) != c.on {
			t.Fatalf("%s: decider %v, err %v", name, d != nil, err)
		}
	}
	mail := &countingCaller{}
	ledger := &failNoter{}
	broken := mailAlertTicker{
		watch: &mailalert.Watch{Mail: mail, Ledger: ledger},
		route: func(context.Context) (decide.Route, error) { return decide.Route{}, errors.New("settings down") },
	}
	if _, err := broken.Tick(context.Background(), alertOwner); !errors.Is(err, mailalert.ErrUnreachable) || mail.calls != 0 || ledger.failed != 1 {
		t.Fatalf("err %v, mail calls %d, failures noted %d", err, mail.calls, ledger.failed)
	}
}

// failNoter is a ledger that only notes failures: a route that cannot be read counts for the hour
// clock before any mail is read (I3).
type failNoter struct {
	mailalert.Ledger
	failed int
}

func (f *failNoter) Fail(context.Context, string, time.Time, time.Duration, string) (mailalert.Stretch, bool, error) {
	f.failed++
	return mailalert.Stretch{}, false, nil
}

func TestTheMailAlertSettingsAreKeptForThePerson(t *testing.T) {
	alerts := alertSwitch(&fakeAlertTasks{}, &fakeMarker{})
	settings := &fakeAlertSettings{}
	alerts.settings = settings
	sentence, on := "clienti con problemi è urgenti", true
	status, err := alerts.Apply(context.Background(), alertOwner, agui.MailAlertChange{Sentence: &sentence, Documents: &on})
	if err != nil || status.Sentence != sentence || settings.got.Sentence != sentence || status.Enabled || status.Memory || !status.Documents {
		t.Fatalf("status %+v, kept %+v, err %v", status, settings.got, err)
	}
	settings.err = errors.New("postgres down")
	if _, err := alerts.Apply(context.Background(), alertOwner, agui.MailAlertChange{Memory: &on}); !errors.Is(err, settings.err) {
		t.Fatalf("err %v", err)
	}
}

// The settings are written before the switch: a switch-on cannot be undone, so settings that fail
// must leave the alerts as they were, and a switch that fails keeps the settings already written.
func TestTheSettingsAreWrittenBeforeTheSwitch(t *testing.T) {
	sentence, on := "clienti", true
	change := agui.MailAlertChange{Enabled: &on, Sentence: &sentence, Memory: &on}

	tasks, marker := &fakeAlertTasks{}, &fakeMarker{}
	alerts := alertSwitch(tasks, marker)
	alerts.settings = &fakeAlertSettings{err: errors.New("postgres down")}
	if _, err := alerts.Apply(context.Background(), alertOwner, change); err == nil || marker.marks != 0 || len(tasks.created) != 0 {
		t.Fatalf("err %v, marked %d, created %d", err, marker.marks, len(tasks.created))
	}

	alerts = alertSwitch(&fakeAlertTasks{}, &fakeMarker{err: errors.New("gofer down")})
	settings := &fakeAlertSettings{}
	alerts.settings = settings
	if _, err := alerts.Apply(context.Background(), alertOwner, change); err == nil || settings.got.Sentence != sentence || !settings.got.Memory {
		t.Fatalf("err %v, kept %+v", err, settings.got)
	}
}

// The arms read the library document_search reads and the memory the turn preload reads: a library
// that could not be built is said once at boot, not taken in silence as a library with no
// documents, and with nothing behind either arm each says it is not configured.
func TestTheMailAlertArmsReadTheRuntimesLibraryAndMemory(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), "postgres://unused:unused@127.0.0.1:1/unused")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	logs := captureLogs(t)
	chat := &chatEnv{pool: pool, cfg: &config.Config{}, toolHandles: runtimeToolHandles{
		Documents:     &documentLibrary{retrievalErr: errors.New("arcadedb is not configured")},
		MemoryContext: newMemoryContextProvider(nil, defaultPreloadTopK, time.Second),
	}}
	ticker, ok := mailAlertHandler(chat).Watch.(mailAlertTicker)
	if !ok {
		t.Fatal("no ticker")
	}
	if got := strings.Count(logs(), "the document library could not be built"); got != 1 || !strings.Contains(logs(), "arcadedb is not configured") {
		t.Fatalf("warned %d times: %s", got, logs())
	}
	ctx := identityctx.WithIdentityID(context.Background(), alertOwner)
	if _, err := ticker.watch.Documents(ctx, "fattura", time.Now()); !errors.Is(err, gofermail.ErrNotConfigured) {
		t.Fatalf("documents: %v", err)
	}
	if _, err := ticker.watch.Memory(ctx, "anna@example.com", time.Now()); !errors.Is(err, gofermail.ErrNotConfigured) {
		t.Fatalf("memory: %v", err)
	}
}
