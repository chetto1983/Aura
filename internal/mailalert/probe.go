package mailalert

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// Probe is what Gofer's tools gave on one identity's mail, as counts and booleans: no sender,
// subject or id. It decides which signals the alerts can use (spec, "Calls made").
type Probe struct {
	Accounts, Inbox2d, WindowMails int
	WindowFrom, WindowTo           time.Time
	// HasThreadID: read_message returns a reply header or a thread id on some sampled mail.
	// HasBulk: it returns a list or bulk marker. TagFilter: a tag seen on the window's rows is
	// found again by Tagged. SentSearch: every account has a Sent folder and search_messages
	// answers on them. StableIDs: the window's ids are the same after sync_accounts.
	HasThreadID, HasBulk, TagFilter, SentSearch, StableIDs bool
	// Failing holds the provider kinds that could not be read.
	Failing []string
}

const (
	// sampleReads is how many window mails read_message is tried on.
	sampleReads = 10
	// probeAddress is looked up in Sent only to see that the search answers; it matches no one.
	probeAddress  = "probe@invalid.example"
	inboxLookback = 48 * time.Hour
)

// syncSettle is how long sync_accounts, which runs in the background, is given before the second read.
var syncSettle = 5 * time.Second

// RunProbe reads the newest window inbox mails across the accounts and asks Gofer each question
// the pipeline will rely on.
func RunProbe(ctx context.Context, c Caller, now time.Time, window int) (Probe, error) {
	if window <= 0 {
		return Probe{}, errors.New("the window is a positive count of mails")
	}
	accounts, err := mailAccounts(ctx, c)
	if err != nil {
		return Probe{}, err
	}
	p := Probe{Accounts: len(accounts)}
	recent, failed, err := newest(ctx, c, window)
	if err != nil {
		return Probe{}, err
	}
	p.WindowMails = len(recent)
	if len(recent) > 0 {
		p.WindowTo, p.WindowFrom = recent[0].Received, recent[len(recent)-1].Received
	}
	lately, failedLately, err := Inbox(ctx, c, now.Add(-inboxLookback))
	if err != nil {
		return Probe{}, err
	}
	p.Inbox2d = len(lately)
	p.Failing = kinds(append(failed, failedLately...))
	if p.HasThreadID, p.HasBulk, err = sampleHeaders(ctx, c, recent); err != nil {
		return Probe{}, err
	}
	if p.TagFilter, err = tagFound(ctx, c, recent); err != nil {
		return Probe{}, err
	}
	p.SentSearch = sentSearches(ctx, c)
	if p.StableIDs, err = stableIDs(ctx, c, recent, window); err != nil {
		return Probe{}, err
	}
	return p, nil
}

func kinds(failed []AccountError) []string {
	seen := map[string]bool{}
	var out []string
	for _, f := range failed {
		if !seen[f.Kind] {
			seen[f.Kind] = true
			out = append(out, f.Kind)
		}
	}
	sort.Strings(out)
	return out
}

// sampleHeaders reads the newest mails one by one: Gofer lists no thread id, so a reply header
// (in_reply_to) or a thread or bulk key in read_message is the only place one could be.
func sampleHeaders(ctx context.Context, c Caller, mails []Mail) (thread, bulk bool, err error) {
	for _, m := range mails[:min(sampleReads, len(mails))] {
		var raw map[string]any
		if err := call(ctx, c, "read_message", map[string]any{"message_id": m.ID, "max_chars": 1}, &raw); err != nil {
			return false, false, err
		}
		if reply, _ := raw["in_reply_to"].(string); reply != "" || raw["thread_id"] != nil {
			thread = true
		}
		for key := range raw {
			if strings.Contains(key, "unsubscribe") || strings.Contains(key, "list_id") || strings.Contains(key, "bulk") {
				bulk = true
			}
		}
	}
	return thread, bulk, nil
}

// tagFound takes a tag seen on the window's rows and asks Tagged for it over the window's dates.
func tagFound(ctx context.Context, c Caller, window []Mail) (bool, error) {
	for _, m := range window {
		if len(m.Tags) == 0 {
			continue
		}
		got, err := Tagged(ctx, c, m.Tags[0], window[len(window)-1].Received, window[0].Received)
		return len(got) > 0, err
	}
	return false, nil
}

// sentSearches is true when every account has a Sent folder and search_messages answers on them.
func sentSearches(ctx context.Context, c Caller) bool {
	accounts, err := mailAccounts(ctx, c)
	if err != nil {
		return false
	}
	sent, err := foldersWithRole(ctx, c, "sent")
	if err != nil {
		return false
	}
	has := map[string]bool{}
	for _, f := range sent {
		has[f.AccountID] = true
	}
	for _, a := range accounts {
		if !has[a.ID] {
			return false
		}
	}
	_, err = WroteTo(ctx, c, probeAddress)
	return err == nil
}

// stableIDs reads the window again after one sync_accounts. Every id of the first read that is
// still inside the second window must be there, and an empty window proves nothing.
func stableIDs(ctx context.Context, c Caller, first []Mail, window int) (bool, error) {
	if len(first) == 0 {
		return false, nil
	}
	if _, err := c.Call(ctx, "sync_accounts", map[string]any{}); err != nil {
		return false, fmt.Errorf("sync_accounts: %w", err)
	}
	select {
	case <-time.After(syncSettle):
	case <-ctx.Done():
		return false, ctx.Err()
	}
	second, failed, err := newest(ctx, c, window)
	if err != nil {
		return false, err
	}
	if len(failed) > 0 || len(second) == 0 {
		return false, nil
	}
	ids := map[string]bool{}
	for _, m := range second {
		ids[m.ID] = true
	}
	oldest := second[len(second)-1].Received
	for _, m := range first {
		if !m.Received.Before(oldest) && !ids[m.ID] {
			return false, nil
		}
	}
	return true, nil
}

// WriteText prints the probe as key: value lines.
func (p Probe) WriteText(w io.Writer) {
	date := func(t time.Time) string {
		if t.IsZero() {
			return "none"
		}
		return t.UTC().Format("2006-01-02")
	}
	failing := "none"
	if len(p.Failing) > 0 {
		failing = strings.Join(p.Failing, ",")
	}
	_, _ = fmt.Fprintf(w, "accounts: %d\ninbox_2d: %d\nwindow_mails: %d\nwindow_from: %s\nwindow_to: %s\n"+
		"has_thread_id: %t\nhas_bulk: %t\ntag_filter: %t\nsent_search: %t\nstable_ids: %t\nfailing: %s\n",
		p.Accounts, p.Inbox2d, p.WindowMails, date(p.WindowFrom), date(p.WindowTo),
		p.HasThreadID, p.HasBulk, p.TagFilter, p.SentSearch, p.StableIDs, failing)
}
