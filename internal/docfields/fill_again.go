package docfields

import (
	"context"
	"fmt"
	"slices"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// Looking again (docs/superpowers/specs/2026-12-27-documents-like-paperless-design.md, section 2.9):
// when what papers are read against changes, those filled and not confirmed are due once more. The
// changes are counted, and a paper keeps the count it was read at. So a change costs one write however
// many papers wait, ten in a row cost each paper one more reading, and one that comes while a paper is
// being read leaves it due.

// Change is what the person changed.
type Change string

// The changes that make the papers due again.
const (
	ChangedTypes   Change = "types"
	ChangedTags    Change = "tags"
	ChangedProfile Change = "profile"
)

// stampLook is the row of DocumentFieldsStamp with the count; "look:<change>" has the count at which that
// change last came.
const stampLook = "look"

// chatAgain are the fields a change opens to the chat model again. A new tag opens none.
var chatAgain = map[Change][]string{
	ChangedTypes:   {FieldType},
	ChangedProfile: {FieldCounterparty, FieldDocumentDate},
}

// LookAgain makes every paper that is filled and not confirmed due again.
func (s *Store) LookAgain(ctx context.Context, identityID string, changed Change) error {
	c, err := s.client(ctx, identityID)
	if err != nil {
		return err
	}
	defer lockIdentity(identityID)()
	seen, err := readLooks(ctx, c)
	if err != nil {
		return err
	}
	sc := newScript()
	for _, id := range []string{stampLook, stampLook + ":" + string(changed)} {
		sc.add("UPDATE " + arcadedb.DocumentFieldsStampType + " SET id = " + sc.bind(id) + ", n = " + sc.bind(seen.last()+1) +
			" UPSERT WHERE id = " + sc.bind(id))
	}
	if _, err := c.Script(ctx, sc.text(), sc.params); err != nil {
		return fmt.Errorf("make the papers due again: %w", err)
	}
	return nil
}

// looks are the counts, by the id of their row.
type looks map[string]int

func readLooks(ctx context.Context, c *arcadedb.Client) (looks, error) {
	rows, err := c.Query(ctx, "SELECT id, n FROM "+arcadedb.DocumentFieldsStampType+" WHERE n IS NOT NULL", nil)
	if err != nil {
		return nil, fmt.Errorf("read what changed since the papers were read: %w", err)
	}
	l := looks{}
	for _, row := range rows {
		l[str(row["id"])] = whole(row["n"])
	}
	return l, nil
}

func (l looks) last() int { return l[stampLook] }

// chatSince are the fields the changes after a count opened to the chat model.
func (l looks) chatSince(read int) []string {
	var fields []string
	for changed, opened := range chatAgain {
		if l[stampLook+":"+string(changed)] > read {
			fields = append(fields, opened...)
		}
	}
	return fields
}

// whole reads a whole number of ArcadeDB's JSON, 0 when there is none.
func whole(raw any) int {
	n, _ := raw.(float64)
	return int(n)
}

// replacedSince admits a row under whose name other bytes came since its hash was noted.
const replacedSince = "df_fill_sha <> raw_sha256 AND raw_sha256 <> ''"

// fillUnread admits the papers nobody read as they are now; one indexed again with the same bytes and the
// same text was read. The server compares the times: it writes one of a whole second in two ways. A comparison with a
// null is null, which counts as false (both measured 2026-12-28 on 26.12.1). A paper from before is read on the
// person's word, or when other bytes came under its name: it is a new paper then.
func fillUnread(l looks) string {
	before := replacedSince
	if l[stampFillBefore] > 0 {
		before = "true = true"
	}
	return "(df_fill IS NULL OR (df_fill = '" + fillBefore + "' AND " + before + ") OR " +
		"(df_fill = '" + fillFilled + "' AND df_filled_at <> indexed_at AND " +
		"(df_fill_sha IS NULL OR raw_sha256 IS NULL OR raw_sha256 = '' OR df_fill_sha <> raw_sha256 OR " +
		"ifnull(df_fill_text_sha, '') <> ifnull(normalized_text_sha256, ''))))"
}

// fillBehind admits the filled ones a change came after.
func fillBehind(l looks) string {
	return fmt.Sprintf("(df_fill = '%s' AND ifnull(df_fill_look, 0) < %d)", fillFilled, l.last())
}

// standing reads how a paper stands from its row, with unread and behind as the server answered.
func (doc *DocumentText) standing(row map[string]any, l looks) {
	unread, behind := row["unread"] == true, row["behind"] == true
	doc.look, doc.old = l.last(), whole(row["old"]) == 1
	doc.Filled = !unread && !behind
	doc.Again = !doc.Filled || row["df_fill_again"] == true
	doc.TagsOnly = doc.Filled && row["df_fill_tags_only"] == true
	if unread {
		doc.Waits = Models{Decision: true, Chat: true}
		return
	}
	doc.Waits = Models{Decision: behind || row["df_fill_no_model"] == true, Chat: row["df_fill_no_chat"] == true}
	if doc.Waits.Chat {
		for _, field := range listOf(row["df_fill_chat_for"]) {
			doc.ChatFor = append(doc.ChatFor, str(field))
		}
	}
	opened := l.chatSince(whole(row["df_fill_look"]))
	if len(opened) == 0 || doc.Waits.Chat && len(doc.ChatFor) == 0 {
		return
	}
	doc.Waits.Chat = true
	doc.ChatFor = slices.Compact(slices.Sorted(slices.Values(append(doc.ChatFor, opened...))))
}
