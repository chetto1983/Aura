package mailfollow

import (
	"bytes"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
)

var (
	fromAda = map[string]any{"from": address("Ada Rossi", "ada@example.net"), "to": []any{address("", "me@example.com")}}
	bob     = []any{address("Bob", "bob@example.net")}
)

// "La tua mail" is said of a mail one of the person's own addresses sent, and of no other: one that
// cannot be read may be anyone's.
func TestAMailIsCalledThePersonsOnlyWhenTheySentIt(t *testing.T) {
	const (
		asked   = "Ada Rossi non ha ancora risposto alla tua mail «File» del 21 dicembre.\nVuoi che prepari un sollecito?"
		replied = "Ada ha risposto alla tua mail «File»."
		silent  = "Ada Rossi non ti ha ancora scritto dopo la mail «File» del 21 dicembre.\nVuoi che prepari un messaggio?"
		wrote   = "Ada ti ha scritto: «File»."
	)
	reads := func(anchor map[string]any) func(*fakeGofer) {
		return func(m *fakeGofer) { m.anchors["a1/t-1"] = anchor }
	}
	for name, c := range map[string]struct {
		spoil             func(*fakeGofer)
		deadline, arrives string
	}{
		"theirs":                      {reads(nil), asked, replied},
		"theirs from another account": {reads(map[string]any{"from": address("Me", "ME@example.org")}), asked, replied},
		"received":                    {reads(fromAda), silent, wrote},
		"from an alias not listed":    {reads(map[string]any{"from": address("Me", "alias@example.com")}), silent, wrote},
		"with no sender":              {reads(map[string]any{"from": address("", "")}), silent, wrote},
		"that could not be read":      {func(m *fakeGofer) { m.fail["read_message/a1/t-1"] = errors.New("502") }, "", wrote},
		"no longer there": {
			func(m *fakeGofer) { m.threads["a1/t-1"] = "" },
			"Non trovo più la mail «File» nella posta: smetto di seguirla.", wrote,
		},
	} {
		w, _, mail := world(due(1, "a1", "t-1", "File"))
		c.spoil(mail)
		if got := tick(t, w).Notice; got != c.deadline {
			t.Errorf("%s, at the deadline: %q", name, got)
		}
		w, _, mail = world(watched(1, "a1", "t-1", "File"))
		c.spoil(mail)
		replyFrom(mail, "a1", "t-1", "Ada", tickNow.Add(-time.Minute))
		if got := tick(t, w).Notice; got != c.arrives {
			t.Errorf("%s, answered: %q", name, got)
		}
	}
}

// Why a mail reads as nobody's is in the log, and nothing of the mail is.
func TestAToldMailThatCannotBeReadIsLogged(t *testing.T) {
	defer func(l *slog.Logger) { slog.SetDefault(l) }(slog.Default())
	var log bytes.Buffer
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	w, _, mail := world(watched(1, "a1", "t-1", "File"))
	mail.fail["read_message/a1/t-1"] = errors.New("502 for ada@example.net")
	replyFrom(mail, "a1", "t-1", "Ada", tickNow.Add(-time.Minute))
	tick(t, w)
	if got := log.String(); !strings.Contains(got, "level=WARN") || !strings.Contains(got, "follow_id=1") || strings.Contains(got, "ada@") {
		t.Errorf("log %q", got)
	}
}

// A delivery report is found by its conversation and names no address here: a person is named only
// when the mail went to nobody else.
func TestAnUndeliveredMailNamesThePersonOnlyWhenItWentToNobodyElse(t *testing.T) {
	const (
		one      = "La tua mail «Offerta» a Ada Rossi non risulta consegnata."
		everyone = "La tua mail «Offerta» non risulta consegnata a tutti."
		nobody   = "La tua mail «Offerta» non risulta consegnata."
	)
	ada := []any{address("Ada Rossi", "ada@example.net")}
	for name, c := range map[string]struct {
		anchor map[string]any
		want   string
	}{
		"one":                    {nil, one},
		"one, in copy":           {map[string]any{"to": nil, "cc": ada}, one},
		"two":                    {map[string]any{"to": slices.Concat(ada, bob)}, everyone},
		"one and a copy":         {map[string]any{"cc": bob}, everyone},
		"one and a hidden copy":  {map[string]any{"bcc": bob}, everyone},
		"nobody":                 {map[string]any{"to": nil}, nobody},
		"a mail they received":   {fromAda, nobody},
		"sent by who knows whom": {map[string]any{"from": address("", "")}, nobody},
	} {
		w, _, mail := world(watched(1, "a1", "t-1", "Offerta"))
		mail.anchors["a1/t-1"] = c.anchor
		mail.put("a1", "inbox", mailRow("2", "t-1", "Postmaster", "postmaster@example.net", tickNow.Add(-time.Minute)))
		out := tick(t, w)
		if out.Notice != c.want || (out.Told[0].Who == "") != (c.want != one) || out.Told[0].Several != (c.want == everyone) {
			t.Errorf("%s: %q, told %+v", name, out.Notice, out.Told)
		}
	}
}

// The recipients read are the followed mail's: once the person has written again in the conversation,
// the report may be about that one, sent to others too.
func TestAnUndeliveredMailNamesNobodyOnceThePersonWroteAgain(t *testing.T) {
	for name, c := range map[string]struct {
		wrote time.Time
		own   bool
		want  string
	}{
		"after the followed mail": {tickNow.Add(-90 * time.Minute), true, "La tua mail «Offerta» non risulta consegnata."},
		"the followed mail alone": {tickNow.Add(-2 * time.Hour), true, "La tua mail «Offerta» a Ada Rossi non risulta consegnata."},
		"in another conversation": {tickNow.Add(-90 * time.Minute), false, "La tua mail «Offerta» a Ada Rossi non risulta consegnata."},
	} {
		row := watched(1, "a1", "t-1", "Offerta")
		// Followed as soon as it was sent: the line starts at the mail.
		row.AnchorAt, row.LineAt = tickNow.Add(-2*time.Hour), tickNow.Add(-2*time.Hour)
		w, _, mail := world(row)
		thread := "t-1"
		if !c.own {
			thread = "t-7"
		}
		sentByMe(mail, thread, c.wrote)
		mail.put("a1", "inbox", mailRow("2", "t-1", "Postmaster", "postmaster@example.net", tickNow.Add(-time.Minute)))
		if got := tick(t, w).Notice; got != c.want {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// The button says what the question asked, and carries the same answer.
func TestTheFirstButtonPreparesWhatTheQuestionOffers(t *testing.T) {
	w, _, mail := world(due(7, "a1", "t-1", "uno"), due(9, "a1", "t-2", "due"))
	mail.anchors["a1/t-2"] = fromAda
	out := tick(t, w)
	if len(out.Buttons) != 6 ||
		out.Buttons[0] != (Button{Text: "1 · Prepara il sollecito", Data: AnswerData(7, ActionPrepare)}) ||
		out.Buttons[3] != (Button{Text: "2 · Prepara il messaggio", Data: AnswerData(9, ActionPrepare)}) {
		t.Errorf("buttons %+v", out.Buttons)
	}
	want := "Ada Rossi non ha ancora risposto alla tua mail «uno» del 21 dicembre.\n\n" +
		"Ada Rossi non ti ha ancora scritto dopo la mail «due» del 21 dicembre."
	if got := Headline(out.Record); got != want {
		t.Errorf("a locked screen says %q", got)
	}
}

const oneOutage = "Non riesco a leggere uno dei tuoi account di posta. Continuo a provare, ma per ora non so se qualcuno ti ha risposto."

// "La tua posta IMAP" says nothing to a person, and a kind of account nobody has named says less.
func TestAnOutageNamesOnlyAProviderPeopleKnow(t *testing.T) {
	for provider, want := range map[string]string{
		"gmail": outage, "imap": oneOutage, "": oneOutage, "jmap": oneOutage,
		"outlook": "Non riesco a leggere la tua posta Microsoft. Continuo a provare, ma per ora non so se qualcuno ti ha risposto.",
	} {
		w, _, mail := world(failingSince(2 * time.Hour))
		mail.accounts[0]["provider"], mail.accounts[0]["sync_error"] = provider, "down"
		if got := tick(t, w).Notice; got != want {
			t.Errorf("%q: %q", provider, got)
		}
	}
}

func TestAMissingSubjectOrNameStillMakesASentence(t *testing.T) {
	for want, told := range map[string]Told{
		"Ada ha risposto alla tua mail senza oggetto.":                         {Case: CaseAnswered, Own: true, Who: "Ada"},
		"Ada ti ha scritto.":                                                   {Case: CaseAnswered, Who: "Ada"},
		"Qualcuno ti ha scritto: «x».":                                         {Case: CaseAnswered, Subject: "x"},
		"Non trovo più la mail senza oggetto nella posta: smetto di seguirla.": {Case: CaseMailGone},
	} {
		if got := told.text(tickNow); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
