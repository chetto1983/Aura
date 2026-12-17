package mailalert

import (
	"context"
	"strings"
)

// The optional context arms (spec, step 3): each is measured alone against the model without it.
const (
	ArmMemory    = "memory"
	ArmDocuments = "documents"
	// armRunes bounds an arm's text, as leadRunes bounds the body's.
	armRunes = 600
	armLabel = "Found in the person's own memory or documents: "
)

// ArmLookup reads what the identity's memory or documents hold about query; "" for nothing.
type ArmLookup func(ctx context.Context, query string) (string, error)

// ArmSource is one context arm. Name picks the query: the sender's bare address for memory, the
// subject for documents.
type ArmSource struct {
	Name   string
	Lookup ArmLookup
}

// ArmReads counts the scored mails whose arm came back empty, or whose lookup failed: those are
// asked without arm text, never dropped, so the arm scores the reference's own test half.
type ArmReads struct{ Empty, Errors ByMark }

// WithArm appends at most armRunes of extra to the mail's data, on one line: collapsed first, so a
// fact or a passage cannot forge the judged-mail header or an example line.
func WithArm(t Text, extra string) Text {
	extra = oneLine(extra)
	if runes := []rune(extra); len(runes) > armRunes {
		extra = string(runes[:armRunes])
	}
	t.Arm = extra
	return t
}

// query takes the mail and its text, never its mark, so no label can reach a lookup.
func (s ArmSource) query(m Mail, t Text) string {
	if s.Name == ArmMemory {
		return bareAddress(m.From)
	}
	return strings.TrimSpace(t.Subject)
}

// readArm looks each mail up once, for both halves' calls. Only a cancelled run stops it.
func readArm(ctx context.Context, s ArmSource, mails []Marked) (map[string]string, ArmReads, error) {
	texts := map[string]string{}
	var reads ArmReads
	for _, it := range mails {
		query := s.query(it.Mail, it.Text)
		if query == "" {
			reads.Empty.add(it.Yes)
			continue
		}
		text, err := s.Lookup(ctx, query)
		switch {
		case ctx.Err() != nil:
			return nil, ArmReads{}, ctx.Err()
		case err != nil:
			reads.Errors.add(it.Yes)
		case oneLine(text) == "":
			reads.Empty.add(it.Yes)
		default:
			texts[it.Mail.key()] = text
		}
	}
	return texts, reads, nil
}
