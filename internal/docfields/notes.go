package docfields

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// FieldNote names a note in a document's history: its value key is the note's text.
const FieldNote = "note"

// noteMaxRunes bounds one note: a note is a remark on a document, not a second document.
const noteMaxRunes = 10_000

// Note is a remark the operator left on a document (spec A3). It is plain text: the UI never
// renders it as markup.
type Note struct {
	ID     string    `json:"id"`
	Text   string    `json:"text"`
	Author string    `json:"author"`
	At     time.Time `json:"at"`
}

// Notes returns a document's notes, newest first.
func (s *Store) Notes(ctx context.Context, identityID, documentID string) ([]Note, error) {
	c, recordID, err := s.noteRecord(ctx, identityID, documentID)
	if err != nil {
		return nil, err
	}
	rows, err := c.Query(ctx, "SELECT note_id, text, author, at FROM "+arcadedb.DocumentNoteType+" WHERE record_id = :r",
		map[string]any{"r": recordID})
	if err != nil {
		return nil, fmt.Errorf("read notes: %w", err)
	}
	out := make([]Note, 0, len(rows))
	for _, row := range rows {
		out = append(out, decodeNote(row))
	}
	slices.SortFunc(out, newestFirst)
	return out, nil
}

func decodeNote(row map[string]any) Note {
	n := Note{ID: str(row["note_id"]), Text: str(row["text"]), Author: str(row["author"])}
	n.At, _ = time.Parse(timeLayout, str(row["at"]))
	return n
}

func newestFirst(a, b Note) int { return cmp.Or(b.At.Compare(a.At), strings.Compare(a.ID, b.ID)) }

// What the agent reads of a document's notes with its fields (plan 2026-12-05): the newest few,
// each cut short, so a search over many documents stays bounded. A note holds up to noteMaxRunes.
const (
	agentNotesShown  = 5
	noteExcerptRunes = 600
)

// NoteExcerpt is one note as the agent reads it. Truncated marks a text cut at noteExcerptRunes.
type NoteExcerpt struct {
	Text      string    `json:"text"`
	At        time.Time `json:"at"`
	Truncated bool      `json:"truncated,omitempty"`
}

// latestNotes reads the notes of the given records in one query, and returns for each the newest
// agentNotesShown as excerpts and how many it has. It only reads: a document with no record has
// no notes, and none is created for it.
func latestNotes(ctx context.Context, c *arcadedb.Client, recordIDs []string) (map[string][]NoteExcerpt, map[string]int, error) {
	if len(recordIDs) == 0 {
		return nil, nil, nil
	}
	rows, err := c.Query(ctx, "SELECT record_id, note_id, text, at FROM "+arcadedb.DocumentNoteType+" WHERE record_id IN :r",
		map[string]any{"r": recordIDs})
	if err != nil {
		return nil, nil, fmt.Errorf("read notes: %w", err)
	}
	byRecord := map[string][]Note{}
	for _, row := range rows {
		byRecord[str(row["record_id"])] = append(byRecord[str(row["record_id"])], decodeNote(row))
	}
	shown, totals := make(map[string][]NoteExcerpt, len(byRecord)), make(map[string]int, len(byRecord))
	for record, notes := range byRecord {
		slices.SortFunc(notes, newestFirst)
		totals[record] = len(notes)
		for _, n := range notes[:min(len(notes), agentNotesShown)] {
			shown[record] = append(shown[record], excerpt(n))
		}
	}
	return shown, totals, nil
}

func excerpt(n Note) NoteExcerpt {
	runes := []rune(n.Text)
	if len(runes) <= noteExcerptRunes {
		return NoteExcerpt{Text: n.Text, At: n.At}
	}
	return NoteExcerpt{Text: string(runes[:noteExcerptRunes]) + "…", At: n.At, Truncated: true}
}

// AddNote leaves a note on a document, with its history event in the same script.
func (s *Store) AddNote(ctx context.Context, identityID, documentID, text string) (Note, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return Note{}, invalid("a note needs text")
	}
	if utf8.RuneCountInString(text) > noteMaxRunes {
		return Note{}, invalid("a note holds at most %d characters", noteMaxRunes)
	}
	c, recordID, err := s.noteRecord(ctx, identityID, documentID)
	if err != nil {
		return Note{}, err
	}
	note := Note{ID: uuid.NewString(), Text: text, Author: SetByOperator, At: s.now()}
	sc := newScript()
	sc.add("INSERT INTO " + arcadedb.DocumentNoteType + " SET record_id = " + sc.bind(recordID) +
		", note_id = " + sc.bind(note.ID) + ", text = " + sc.bind(note.Text) +
		", author = " + sc.bind(note.Author) + ", at = " + sc.bind(note.At.Format(timeLayout)))
	sc.writeEvents([]Event{noteEvent(recordID, text, ActionSet, note.At)})
	if _, err := c.Script(ctx, sc.text(), sc.params); err != nil {
		return Note{}, fmt.Errorf("write note: %w", err)
	}
	return note, nil
}

// DeleteNote removes one of a document's notes, with its history event in the same script. A
// note of another document is not found.
func (s *Store) DeleteNote(ctx context.Context, identityID, documentID, noteID string) error {
	c, recordID, err := s.noteRecord(ctx, identityID, documentID)
	if err != nil {
		return err
	}
	// Two deletes of one note at once would each write a removed event.
	defer lockIdentity(identityID)()
	rows, err := c.Query(ctx, "SELECT text FROM "+arcadedb.DocumentNoteType+" WHERE note_id = :n AND record_id = :r",
		map[string]any{"n": noteID, "r": recordID})
	if err != nil {
		return fmt.Errorf("read note: %w", err)
	}
	if len(rows) == 0 {
		return fmt.Errorf("%w: note %s", ErrNotFound, noteID)
	}
	sc := newScript()
	sc.add("DELETE FROM " + arcadedb.DocumentNoteType + " WHERE note_id = " + sc.bind(noteID))
	sc.writeEvents([]Event{noteEvent(recordID, str(rows[0]["text"]), ActionRemoved, s.now())})
	if _, err := c.Script(ctx, sc.text(), sc.params); err != nil {
		return fmt.Errorf("delete note: %w", err)
	}
	return nil
}

// noteRecord resolves a document to its record, creating the record of a document nobody
// labelled: a note is the first thing some documents get.
func (s *Store) noteRecord(ctx context.Context, identityID, documentID string) (*arcadedb.Client, string, error) {
	recordIDs, err := s.documentRecords(ctx, identityID, []string{documentID})
	if err != nil {
		return nil, "", err
	}
	c, err := s.client(ctx, identityID)
	return c, recordIDs[0], err
}

func noteEvent(recordID, text string, action Action, at time.Time) Event {
	return Event{RecordID: recordID, Field: FieldNote, ValueKey: text, Action: action, Actor: SetByOperator, At: at}
}
