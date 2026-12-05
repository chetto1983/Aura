package docfields

import (
	"context"
	"fmt"
	"slices"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// NamedValue is one field value by name, as the agent reads it. Reviewed is a value the operator
// set or accepted, which is what include_unreviewed=false keeps.
type NamedValue struct {
	Name     string `json:"name"`
	Reviewed bool   `json:"reviewed"`
}

// FieldNames are one document's fields by name: what a filter matches on, so a proposed new name,
// a label since deleted and the custom fields are left out.
type FieldNames struct {
	Type         *NamedValue  `json:"type,omitempty"`
	Counterparty *NamedValue  `json:"counterparty,omitempty"`
	DocumentDate *NamedValue  `json:"document_date,omitempty"`
	Tags         []NamedValue `json:"tags,omitempty"`
	// Notes are the operator's newest notes on the document, and NotesTotal how many it has.
	Notes      []NoteExcerpt `json:"notes,omitempty"`
	NotesTotal int           `json:"notes_total,omitempty"`
}

// DocumentFields names the fields of each listed document this identity has, with its newest
// notes. An id that is no document of its is absent; a document nobody labelled maps to no field.
func (s *Store) DocumentFields(ctx context.Context, identityID string, documentIDs []string) (map[string]FieldNames, error) {
	out := make(map[string]FieldNames, len(documentIDs))
	if len(documentIDs) == 0 {
		return out, nil
	}
	c, err := s.client(ctx, identityID)
	if err != nil {
		return nil, err
	}
	rows, err := c.Query(ctx, "SELECT "+documentRowColumns+" FROM IndexedDocument WHERE search_document_id IN :ids", map[string]any{"ids": documentIDs})
	if arcadedb.IsMissingType(err, arcadedb.IndexedDocumentType) {
		return out, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the documents: %w", err)
	}
	documents, err := withFields(ctx, c, decodeRows(rows))
	if err != nil {
		return nil, err
	}
	labels, err := c.Query(ctx, "SELECT id, name FROM DocumentLabel", nil)
	if err != nil {
		return nil, fmt.Errorf("read the labels: %w", err)
	}
	names := make(map[string]string, len(labels))
	for _, label := range labels {
		names[str(label["id"])] = str(label["name"])
	}
	recordIDs := make([]string, 0, len(documents))
	for _, document := range documents {
		if document.RecordID != "" {
			recordIDs = append(recordIDs, document.RecordID)
		}
	}
	notes, totals, err := latestNotes(ctx, c, recordIDs)
	if err != nil {
		return nil, err
	}
	for _, document := range documents {
		f := nameFields(document.Values, names)
		f.Notes, f.NotesTotal = notes[document.RecordID], totals[document.RecordID]
		out[document.ID] = f
	}
	return out, nil
}

// nameFields names the projection of values, the very values a filter matches on, by their labels.
// A date is its own name; a label id with no name is left out.
func nameFields(values []Value, names map[string]string) FieldNames {
	p := (&Fields{Values: values}).projection()
	single := func(key, ok, name string) *NamedValue {
		if key == "" || name == "" {
			return nil
		}
		return &NamedValue{Name: name, Reviewed: ok != ""}
	}
	f := FieldNames{
		Type:         single(p.Type, p.TypeOK, names[p.Type]),
		Counterparty: single(p.Counterparty, p.CounterpartyOK, names[p.Counterparty]),
		DocumentDate: single(p.DocumentDate, p.DocumentDateOK, p.DocumentDate),
	}
	for _, tag := range p.Tags {
		if name := names[tag]; name != "" {
			f.Tags = append(f.Tags, NamedValue{Name: name, Reviewed: slices.Contains(p.TagsOK, tag)})
		}
	}
	return f
}
