package mailalert

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Review Focus 3: a subject is the sender's text. The notice carries it as written, with no
// escaping, because the scheduler's Telegram push sends plain text with no parse mode, which
// internal/channels/telegram's TestAPushIsPlainTextWithNoLinkPreview pins on the send call.
func TestNoticeShowsMarkupLiterally(t *testing.T) {
	now := fixedNow()
	const subject = "<b>*x*</b> [a](b)"
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-time.Minute)))
	g.read["1"]["subject"] = subject
	g.read["1"]["from"] = map[string]any{"name": "_Bob_ <i>", "email": "bob@x.it"}
	out, err := tickWatch(g, &fakeCRM{}, newFakeLedger(), now).Tick(context.Background(), tickOwner)
	if err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if want := "📬 Gmail · _Bob_ <i> <bob@x.it> — " + subject + "\n"; !strings.HasPrefix(out.Notice, want) {
		t.Fatalf("notice = %q, want it to open with %q", out.Notice, want)
	}
}

func TestNoticeSaysTheAgeOfALateMail(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC) // 13:00 in Rome
	for name, c := range map[string]struct {
		received time.Time
		want     string
	}{
		"fifteen minutes is on time": {now.Add(-15 * time.Minute), "le hai già scritto"},
		"later the same day":         {now.Add(-16 * time.Minute), "le hai già scritto · arrivata alle 12:44"},
		"yesterday in Rome":          {time.Date(2026, 12, 15, 22, 30, 0, 0, time.UTC), "le hai già scritto · arrivata il 15/12 alle 23:30"},
		"today in Rome, not in UTC":  {time.Date(2026, 12, 15, 23, 30, 0, 0, time.UTC), "le hai già scritto · arrivata alle 00:30"},
	} {
		a := alert{kind: "gmail", row: Row{Received: c.received, Reason: "le hai già scritto", Text: Text{From: "Bob", Subject: "S"}}}
		got := notice([]alert{a}, now, rome)
		if want := "📬 Gmail · Bob — S\n" + c.want; got != want {
			t.Errorf("%s: notice = %q, want %q", name, got, want)
		}
	}
}

// Review Focus 4's half that Task 1 owns: a backlog is one notice of ten alerts and a count.
func TestNoticeListsTenAlertsAndCountsTheRest(t *testing.T) {
	now := fixedNow()
	var alerts []alert
	for i := range 12 {
		alerts = append(alerts, alert{kind: "imap", row: Row{Received: now, Reason: "è nel tuo CRM", Text: Text{From: "P" + strconv.Itoa(i)}}})
	}
	got := notice(alerts, now, time.UTC)
	if strings.Count(got, "📬 IMAP · ") != 10 || !strings.HasSuffix(got, "\n\ne altre 2") || !strings.Contains(got, "P9 — (senza oggetto)") || strings.Contains(got, "P10") {
		t.Fatalf("notice = %q", got)
	}
	if notice(nil, now, time.UTC) != "" {
		t.Fatal("no alert must be no notice")
	}
}

func TestNoticeReasonListsEveryFactThatHeld(t *testing.T) {
	got := reasonLine(Context{InCRM: true, OpenDeal: true, WroteBefore: true, OwnThread: true})
	if got != "è nel tuo CRM, trattativa aperta, le hai già scritto, risponde a un tuo thread" {
		t.Fatalf("reason = %q", got)
	}
	if reasonLine(Context{}) != "" {
		t.Fatal("no fact must be no reason")
	}
	if providerName("") != "Posta" || providerName("fastmail") != "fastmail" || providerName("microsoft") != "Microsoft" {
		t.Fatal("provider names")
	}
}

// The identity's zone tells the age; with none the notice reads UTC.
func TestTickTellsTheAgeInTheIdentitysZone(t *testing.T) {
	now := fixedNow()
	g := tickWorld(now, row("1", "a1", "bob@x.it", now.Add(-time.Hour)))
	w := tickWatch(g, &fakeCRM{}, newFakeLedger(), now)
	w.Zone = func(_ context.Context, identityID string) *time.Location {
		if identityID != tickOwner {
			t.Errorf("zone asked for %q", identityID)
		}
		return time.FixedZone("UTC+1", 3600)
	}
	out, err := w.Tick(context.Background(), tickOwner)
	if err != nil || !strings.HasSuffix(out.Notice, "arrivata alle 12:00") {
		t.Fatalf("notice %q, err %v", out.Notice, err)
	}
}
