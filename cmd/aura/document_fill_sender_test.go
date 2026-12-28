package main

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/onboarding"
)

const fromFerrobruno = "Ferrobruno Utensili S.r.l.\nSpett.le IMPIANTI SORGENTE SPA\nc.a. Davide Prova\nFattura riservata\nData: 14/04/2026"

// worksForTwoFirms is a person with two firms, whose papers are all from Ferrobruno to one of them.
func (b *fillBench) worksForTwoFirms() {
	b.profile.Name, b.profile.Company = "Davide Prova", "Falegnameria Brentasole, Impianti Sorgente S.p.A."
	for _, p := range b.store.papers {
		p.text = fromFerrobruno
	}
}

func senderIn(values []docfields.Value) docfields.Value {
	i := slices.IndexFunc(values, func(v docfields.Value) bool { return v.Field == docfields.FieldCounterparty })
	if i < 0 {
		return docfields.Value{}
	}
	return values[i]
}

// The own names are the profile's, both firms of it: the paper is from the other party. Once the person
// has its name on the list nothing is asked about it.
func TestThePassSaysWhoAPaperIsFrom(t *testing.T) {
	logged := captureLog(t)
	b := newFillBench(t, papers(1))
	b.worksForTwoFirms()
	b.run(t)
	if v := senderIn(b.store.papers[0].values); v.ValueKey != "new:Ferrobruno Utensili S.r.l." || v.SetBy != docfields.SetByClassifier || b.model.requests() != 2 {
		t.Fatalf("%d requests, sender = %+v", b.model.requests(), v)
	}
	b = newFillBench(t, papers(1))
	b.worksForTwoFirms()
	b.store.senders = []docfields.Label{{ID: "lbl-f", Name: "FERROBRUNO UTENSILI"}}
	b.run(t)
	want := docfields.Value{Field: docfields.FieldCounterparty, ValueKey: "lbl-f", Display: "FERROBRUNO UTENSILI", SetBy: docfields.SetByExtractor}
	if v := senderIn(b.store.papers[0].values); v != want || b.model.requests() != 1 {
		t.Fatalf("%d requests, sender = %+v", b.model.requests(), v)
	}
	for _, secret := range []string{"errobruno", "ERROBRUNO", "Prova", "Sorgente"} {
		if strings.Contains(logged.String(), secret) {
			t.Fatalf("%q reached the log: %s", secret, logged)
		}
	}
}

// A name Aura added and nobody confirmed answers for no other paper: one wrong name would spread.
func TestOnlyAConfirmedNameIsKnownWithoutAQuestion(t *testing.T) {
	for _, added := range []bool{true, false} {
		b := newFillBench(t, papers(1))
		b.worksForTwoFirms()
		b.store.papers[0].text = "Ferrobruno Utensili S.r.l.\nSpett.le Impianti Sorgente S.p.A.\nAll'attenzione di Risorse Umane\nFattura n. 7\nData: 14/04/2026"
		b.store.senders = []docfields.Label{{ID: "lbl-r", Name: "Risorse Umane", AddedByAura: added}}
		b.run(t)
		key, by := "lbl-r", docfields.SetByExtractor
		if added {
			key, by = "new:Ferrobruno Utensili S.r.l.", docfields.SetByClassifier
		}
		if v := senderIn(b.store.papers[0].values); v.ValueKey != key || v.SetBy != by {
			t.Errorf("added by Aura %v: sender = %+v, want %s by the %s", added, v, key, by)
		}
	}
}

// The second request failing is the paper's failing: what is known is written, the service is paused,
// and the paper is completed when it is back.
func TestAFailureOfTheSecondRequestPausesTheService(t *testing.T) {
	b := newFillBench(t, papers(1))
	b.worksForTwoFirms()
	b.model.answer(func(w http.ResponseWriter) bool { return b.model.n == 2 && status(http.StatusBadGateway)(w) })
	b.run(t)
	p := b.store.papers[0]
	if !p.noModel || len(p.values) != 1 || senderIn(p.guesses).ValueKey != "new:Ferrobruno Utensili S.r.l." || b.model.requests() != 2 {
		t.Fatalf("%d requests, %+v", b.model.requests(), p)
	}
	b.clock = b.clock.Add(time.Minute)
	b.run(t)
	// The sample, then the paper's two.
	if p.noModel || len(p.values) != 3 || len(p.guesses) != 0 || b.model.requests() != 5 {
		t.Fatalf("back: %d requests, %+v", b.model.requests(), p)
	}
}

func TestTheOwnNamesAreReadFromTheProfile(t *testing.T) {
	down := errors.New("no database")
	read := ownNames(func(_ context.Context, identityID string) (onboarding.Answers, error) {
		if identityID != "a" {
			return onboarding.Answers{}, down
		}
		return onboarding.Answers{Name: "Davide Prova", Company: "Falegnameria Brentasole, Impianti Sorgente S.p.A."}, nil
	})
	own, err := read(t.Context(), "a")
	if err != nil || !own("IMPIANTI SORGENTE") || !own("Prova Davide") || own("Ferrobruno") {
		t.Fatalf("own names of the profile: %v", err)
	}
	if _, err := read(t.Context(), "b"); !errors.Is(err, down) {
		t.Fatalf("err = %v", err)
	}
}
