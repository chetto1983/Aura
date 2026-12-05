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
		n := Note{ID: str(row["note_id"]), Text: str(row["text"]), Author: str(row["author"])}
		n.At, _ = time.Parse(timeLayout, str(row["at"]))
		out = append(out, n)
	}
	slices.SortFunc(out, func(a, b Note) int { return cmp.Or(b.At.Compare(a.At), strings.Compare(a.ID, b.ID)) })
	return out, nil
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
