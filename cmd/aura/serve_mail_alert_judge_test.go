package main

import (
	"context"
	"errors"
	"testing"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/decide"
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
	broken := mailAlertTicker{
		watch: &mailalert.Watch{Mail: mail},
		route: func(context.Context) (decide.Route, error) { return decide.Route{}, errors.New("settings down") },
	}
	if _, err := broken.Tick(context.Background(), alertOwner); err == nil || mail.calls != 0 {
		t.Fatalf("err %v, mail calls %d", err, mail.calls)
	}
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

// A switch that fails (the mail cannot be marked seen) saves none of the settings sent with it.
func TestAFailedSwitchSavesNoneOfTheSettingsSentWithIt(t *testing.T) {
	alerts := alertSwitch(&fakeAlertTasks{}, &fakeMarker{err: errors.New("gofer down")})
	settings := &fakeAlertSettings{}
	alerts.settings = settings
	sentence, on := "clienti", true
	_, err := alerts.Apply(context.Background(), alertOwner, agui.MailAlertChange{Enabled: &on, Sentence: &sentence, Memory: &on})
	if err == nil || settings.got.Sentence != "" || settings.got.Memory {
		t.Fatalf("err %v, kept %+v", err, settings.got)
	}
}
