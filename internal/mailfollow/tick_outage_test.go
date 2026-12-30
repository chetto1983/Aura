package mailfollow

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

const wholeOutage = "Non riesco a leggere la tua posta. Continuo a provare, ma per ora non so se qualcuno ti ha risposto."

// outageStep is one tick at tickNow+at: spoil sets what is down for it, and want is what it tells.
type outageStep struct {
	at    time.Duration
	spoil func(*fakeGofer)
	want  string
}

func listsDown(m *fakeGofer) { m.fail["list_accounts"] = errors.New("502 for me@example.com") }

func addressesDown(m *fakeGofer) { m.fail["list_identities"] = errors.New("502") }

func gmailDown(m *fakeGofer) { m.fail["search_messages/a1"] = errors.New("502") }

func gmailGone(m *fakeGofer) { m.accounts = m.accounts[1:] }

func wellAgain(*fakeGofer) {}

// play ticks through steps, each on a mail server with only its own faults. A new Watch every time:
// nothing may hang on the memory of a process that can restart.
func play(t *testing.T, store *memoryFollows, mail *fakeGofer, steps []outageStep) {
	t.Helper()
	accounts := mail.accounts
	for _, step := range steps {
		mail.fail, mail.accounts = map[string]error{}, accounts
		step.spoil(mail)
		now := tickNow.Add(step.at)
		out, _ := (&Watch{Store: store, Mail: mail, Now: func() time.Time { return now }}).Tick(context.Background(), tickOwner)
		if out.Notice != step.want {
			t.Fatalf("at %s: %q, want %q", step.at, out.Notice, step.want)
		}
	}
}

func TestTickTellsOnceADayThatTheMailCannotBeRead(t *testing.T) {
	for name, down := range map[string]func(*fakeGofer){"the accounts": listsDown, "the addresses": addressesDown} {
		first, second := watched(1, "a1", "t-1", "uno"), watched(2, "a2", "t-2", "due")
		_, store, mail := world(first, second)
		play(t, store, mail, []outageStep{
			{0, down, ""}, {59 * time.Minute, down, ""}, {60 * time.Minute, down, wholeOutage}, {65 * time.Minute, down, ""},
			// It ends and starts again the same day: a new hour, and still once a day.
			{2 * time.Hour, wellAgain, ""}, {3 * time.Hour, down, ""}, {24 * time.Hour, down, ""},
			{25 * time.Hour, down, wholeOutage}, {26 * time.Hour, down, ""}, {49 * time.Hour, down, wholeOutage},
		})
		for i, was := range []Follow{first, second} {
			got := store.rows[i]
			if got.State != StateOpen || !got.Deadline.Equal(was.Deadline) || !got.LineAt.Equal(was.LineAt) {
				t.Errorf("%s: row %+v", name, got)
			}
		}
	}
}

func TestTickSaysInItsSummaryThatNothingCouldBeRead(t *testing.T) {
	w, _, mail := world(failingSince(2*time.Hour), watched(2, "a2", "t-2", "due"))
	listsDown(mail)
	if out := tick(t, w); out.Notice != wholeOutage || out.Buttons != nil || out.Summary != "open=2 answered=0 removed=0 unread=all" {
		t.Fatalf("%+v", out)
	}
}

// Accounts whose clocks started apart, or told apart, still have one sentence a day between them.
func TestTickTellsAWholeOutageOnceForAccountsThatFailedApart(t *testing.T) {
	for name, steps := range map[string][]outageStep{
		"one was failing already": {
			{0, gmailDown, ""}, {30 * time.Minute, listsDown, ""}, {61 * time.Minute, listsDown, wholeOutage},
			{95 * time.Minute, listsDown, ""}, {24 * time.Hour, listsDown, ""}, {86 * time.Hour, listsDown, wholeOutage},
		},
		"one was told already": {
			{0, gmailDown, ""}, {61 * time.Minute, gmailDown, outage}, {2 * time.Hour, listsDown, ""},
			{3 * time.Hour, listsDown, wholeOutage}, {26 * time.Hour, listsDown, ""}, {27 * time.Hour, listsDown, wholeOutage},
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, store, mail := world(watched(1, "a1", "t-1", "uno"), watched(2, "a2", "t-2", "due"))
			play(t, store, mail, steps)
		})
	}
}

// The lists answer again and one account does not: it has not been read since the lists went.
func TestTickRunsOnAnOutageOfTheListsInOneAccount(t *testing.T) {
	for name, steps := range map[string][]outageStep{
		"told already": {
			{0, listsDown, ""}, {61 * time.Minute, listsDown, wholeOutage}, {70 * time.Minute, gmailDown, ""},
			{24 * time.Hour, gmailDown, ""}, {26 * time.Hour, gmailDown, outage},
		},
		"not told yet": {{0, listsDown, ""}, {55 * time.Minute, gmailDown, ""}, {61 * time.Minute, gmailDown, outage}},
	} {
		t.Run(name, func(t *testing.T) {
			_, store, mail := world(watched(1, "a1", "t-1", "uno"), watched(2, "a2", "t-2", "due"))
			play(t, store, mail, steps)
			if !store.rows[1].FailingSince.IsZero() {
				t.Fatalf("the account that reads: %+v", store.rows[1])
			}
		})
	}
}

// The clock that runs in a whole outage says nothing about an account a good list lacks: its hour
// starts there.
func TestTickGivesAnAccountMissingAfterAWholeOutageItsHour(t *testing.T) {
	for name, down := range map[string][]outageStep{
		"told":            {{0, listsDown, ""}, {61 * time.Minute, listsDown, wholeOutage}, {3 * time.Hour, listsDown, ""}},
		"around the hour": {{0, listsDown, ""}, {59 * time.Minute, listsDown, ""}},
		"twice in a day": {
			{-20 * time.Hour, listsDown, ""}, {-19 * time.Hour, listsDown, wholeOutage}, {-18 * time.Hour, wellAgain, ""},
			{0, listsDown, ""}, {2 * time.Hour, listsDown, ""},
		},
		"over a day": {
			{0, listsDown, ""}, {time.Hour, listsDown, wholeOutage}, {25 * time.Hour, addressesDown, wholeOutage},
			{30 * time.Hour, listsDown, ""},
		},
		"after its own": {{0, gmailDown, ""}, {30 * time.Minute, listsDown, ""}, {59 * time.Minute, listsDown, ""}},
	} {
		t.Run(name, func(t *testing.T) {
			_, store, mail := world(watched(1, "a1", "t-1", "uno"), watched(2, "a2", "t-2", "due"))
			back := down[len(down)-1].at + 5*time.Minute
			play(t, store, mail, append(down,
				outageStep{back, gmailGone, ""}, outageStep{back + 59*time.Minute, gmailGone, ""},
				outageStep{back + 60*time.Minute, gmailGone, removed}, outageStep{back + 65*time.Minute, gmailGone, ""},
			))
			if store.rows[0].State != StateDropped || store.rows[1].State != StateOpen {
				t.Fatalf("rows %+v", store.rows)
			}
		})
	}
}

// A run that ends while it lists is not the mail's failure; a server that hangs is.
func TestTickTellsAHangingServerFromARunThatEnds(t *testing.T) {
	defer func(d time.Duration) { accountReadTimeout = d }(accountReadTimeout)
	accountReadTimeout = 20 * time.Millisecond
	w, store, _ := world(watched(1, "a1", "t-1", "uno"))
	w.Mail = hangingMail{}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Millisecond)
	defer cancel()
	if _, err := w.Tick(ctx, tickOwner); !errors.Is(err, context.DeadlineExceeded) || store.writes != 0 {
		t.Fatalf("the run ended: %v, %d writes", err, store.writes)
	}
	ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := w.Tick(ctx, tickOwner); err == nil || !store.rows[0].FailingSince.Equal(tickNow) {
		t.Fatalf("the server hung: %v, row %+v", err, store.rows[0])
	}
}

type hangingMail struct{}

func (hangingMail) Call(ctx context.Context, _ string, _ map[string]any) (string, error) {
	<-ctx.Done()
	return "", ctx.Err()
}

func TestTickTwiceAtOnceTellsAWholeOutageOnce(t *testing.T) {
	other := watched(2, "a2", "t-2", "due")
	other.FailingSince = tickNow.Add(-3 * time.Hour)
	w, _, mail := world(failingSince(2*time.Hour), other)
	listsDown(mail)
	notices := make(chan string, 2)
	for range 2 {
		go func() {
			out, _ := w.Tick(context.Background(), tickOwner)
			notices <- out.Notice
		}()
	}
	if both := <-notices + <-notices; both != wholeOutage {
		t.Fatalf("told %q", both)
	}
}

// The run's ledger keeps the failure while there is nothing to tell, the store's own included.
func TestTickFailsWhileAWholeOutageIsNotTold(t *testing.T) {
	broken := errors.New("the database went away")
	w, store, mail := world(failingSince(2 * time.Hour))
	listsDown(mail)
	store.fail["lists"] = broken
	if out, err := w.Tick(context.Background(), tickOwner); !errors.Is(err, broken) || out.Notice != "" {
		t.Fatalf("%+v, %v", out, err)
	}
}

func TestTickLogsAWholeOutageAndADroppedFollowUpWithoutTheMail(t *testing.T) {
	defer func(l *slog.Logger) { slog.SetDefault(l) }(slog.Default())
	for want, spoil := range map[string]func(*fakeGofer){
		"level=WARN|class=\"call failed\"":                             listsDown,
		"level=INFO|follow_id=1|account_id=a1|reason=\"account gone\"": gmailGone,
	} {
		var log bytes.Buffer
		slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
		w, _, mail := world(failingSince(2 * time.Hour))
		spoil(mail)
		tick(t, w)
		for part := range strings.SplitSeq(want, "|") {
			if !strings.Contains(log.String(), part) {
				t.Errorf("the log lacks %s: %q", part, log.String())
			}
		}
		for _, secret := range []string{"@", "uno", "502", "Ada"} {
			if strings.Contains(log.String(), secret) {
				t.Errorf("the log carries %q: %q", secret, log.String())
			}
		}
	}
}
