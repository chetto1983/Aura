package mailalert

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/gofermail"
)

// The optional context arms (spec, step 3): each is measured alone against the model without it.
const (
	ArmMemory    = "memory"
	ArmDocuments = "documents"
	// armRunes bounds an arm's text, as leadRunes bounds the body's.
	armRunes = 600
	armLabel = "Found in the person's own memory or documents: "
)

// ArmLookup reads what the identity's memory or documents hold about query as of the mail's
// arrival, which a live alert could not see past; "" for nothing. A source with no time bound
// ignores asOf. The arm's name picks the query (armQuery).
type ArmLookup func(ctx context.Context, query string, asOf time.Time) (string, error)

// ArmReads counts the scored mails whose arm came back empty, or whose lookup failed: those are
// asked without arm text, never dropped, so the arm scores the reference's own test half.
type ArmReads struct{ Empty, Errors ByMark }

// ArmStop is a context arm stopped before its first decision call: Name is its key prefix, Class
// and Status the error class and HTTP status, 0 for none, of its source's last failure.
type ArmStop struct {
	Name, Class string
	Status      int
}

// errArmDown is every lookup failing, and errArmNoQuery no mail having a query to look up: either
// way no mail gets arm text, and the arm would be a paid re-run of the reference under its name.
var (
	errArmDown    = errors.New("every arm lookup failed")
	errArmNoQuery = errors.New("no mail has a query for the arm")
)

// armStopClass names why an arm stopped before its first call; armStopClass of any other error is
// "". A lookup is no decision call, so decide's classes do not fit it: "unreachable" would misname a
// source that answered with an error or an unreadable result.
func armStopClass(err error) string {
	switch {
	case errors.Is(err, errArmNoQuery):
		return "empty"
	case errors.Is(err, errArmDown) && errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, errArmDown):
		return "lookup_failed"
	}
	return ""
}

// WithArm appends at most armRunes of extra to the mail's data, on one line.
func WithArm(t Text, extra string) Text {
	t.Background = armText(extra)
	return t
}

// armText is one arm's text as the model reads it: collapsed first, so a fact or a passage cannot
// forge the judged-mail header or an example line, then cut at armRunes.
func armText(extra string) string {
	extra = gofermail.OneLine(extra)
	if runes := []rune(extra); len(runes) > armRunes {
		extra = string(runes[:armRunes])
	}
	return extra
}

// armQuery takes the mail and its text, never its mark, so no label can reach a lookup: the
// sender's bare address for memory, the subject for documents.
func armQuery(name string, m Mail, t Text) string {
	if name == ArmMemory {
		return gofermail.BareAddress(m.From)
	}
	return strings.TrimSpace(t.Subject)
}

// readArm looks each mail up once, for both halves' calls, before the arm's first decision call.
// A cancelled run stops it; every lookup failing, or no lookup to make, returns the counts with
// errArmDown or errArmNoQuery.
func readArm(ctx context.Context, name string, lookup ArmLookup, mails []Marked) (map[string]string, ArmReads, error) {
	texts := map[string]string{}
	var reads ArmReads
	var lookups, failed int
	var last error
	for _, it := range mails {
		query := armQuery(name, it.Mail, it.Text)
		if query == "" {
			reads.Empty.add(it.Yes)
			continue
		}
		lookups++
		text, err := lookup(ctx, query, it.Mail.Received)
		switch {
		case ctx.Err() != nil:
			return nil, ArmReads{}, ctx.Err()
		case err != nil:
			failed++
			last = err
			reads.Errors.add(it.Yes)
		case gofermail.OneLine(text) == "":
			reads.Empty.add(it.Yes)
		default:
			texts[it.Mail.key()] = text
		}
	}
	switch {
	case lookups == 0:
		return nil, reads, errArmNoQuery
	case failed == lookups:
		return nil, reads, fmt.Errorf("%w: %w", errArmDown, last)
	}
	return texts, reads, nil
}
