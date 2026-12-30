package crm

// The rows a save leaves in the history, in the form of the rows an installation already holds.

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// save is what one call changes in one record, a row of the history for each thing.
type save struct {
	caller Caller
	origin Origin
	entity Entity
	id     string
	at     pgtype.Timestamp
	rows   []historyRow
}

type historyRow struct {
	event string
	// record is what changed in the record's own columns: under `attributes` what they hold now, under
	// `old` what they held.
	record  map[string]any
	changes []loggedChange
}

// add tells what happened to the record itself.
func (s *save) add(event string, record map[string]any) {
	s.rows = append(s.rows, historyRow{event: event, record: record})
}

// change tells one custom field or link before and after.
func (s *save) change(code, label, kind string, old, now loggedValue) {
	s.rows = append(s.rows, historyRow{
		event:   "custom_field_changes",
		changes: []loggedChange{{Code: code, Label: label, Type: kind, Old: old, New: now}},
	})
}

// none is how the history writes that there is no value.
var none = loggedValue{Value: json.RawMessage("null"), Label: noValue}

func logged(value any, label string) loggedValue {
	written, err := json.Marshal(value)
	if err != nil {
		return none // a text, a number or a list of texts has a JSON
	}
	return loggedValue{Value: written, Label: label}
}

// logged is the value as the history keeps it, with what a person reads for it.
func (v value) logged() loggedValue {
	if v.empty() {
		return none
	}
	kept := v.kept
	switch fieldKinds[v.field.Type].column {
	case stringColumn:
		return logged(kept.StringValue.String, v.field.label(kept.StringValue.String))
	case booleanColumn:
		return logged(kept.BooleanValue.Bool, map[bool]string{true: "Sì", false: "No"}[kept.BooleanValue.Bool])
	case integerColumn:
		return logged(kept.IntegerValue.Int64, strconv.FormatInt(kept.IntegerValue.Int64, 10))
	case floatColumn:
		return logged(kept.FloatValue.Float64, plainNumber(kept.FloatValue.Float64))
	case dateColumn:
		return logged(moment(kept.DateValue.Time), kept.DateValue.Time.Format(time.DateOnly))
	case datetimeColumn:
		return logged(moment(kept.DatetimeValue.Time), kept.DatetimeValue.Time.Format(time.DateTime))
	case jsonColumn:
		list := v.list()
		labels := make([]string, len(list))
		for i, one := range list {
			labels[i] = v.field.label(one)
		}
		return logged(list, strings.Join(labels, ", "))
	}
	return logged(kept.TextValue.String, kept.TextValue.String)
}

// run is the agent's run in a row of the history.
type run struct {
	Run   string `json:"run"`
	Actor string `json:"actor"`
}

type historyProperties struct {
	Changes []loggedChange `json:"custom_field_changes,omitempty"`
	Source  string         `json:"source"`
	Aura    *run           `json:"aura,omitempty"`
}

// addHistory writes the rows of what one call saved in their order, as one.
func (s *Store) addHistory(ctx context.Context, saves ...save) error {
	batch := uuid.New()
	var rows [][]any
	for _, saved := range saves {
		added, err := saved.historyOf(batch)
		if err != nil {
			return err
		}
		rows = append(rows, added...)
	}
	if len(rows) == 0 {
		return nil
	}
	_, err := s.db.CopyFrom(ctx, pgx.Identifier{"activity_log"}, []string{
		"workspace_id", "log_name", "description", "subject_type", "subject_id", "event", "causer_type", "causer_id",
		"attribute_changes", "properties", "batch_uuid", "created_at", "updated_at",
	}, pgx.CopyFromRows(rows))
	if err != nil {
		return fmt.Errorf("write the history: %w", err)
	}
	return nil
}

// historyOf are the rows of one record's changes.
func (saved save) historyOf(batch uuid.UUID) ([][]any, error) {
	properties := historyProperties{Source: saved.origin.Source}
	if saved.origin.RunID != "" {
		properties.Aura = &run{Run: saved.origin.RunID, Actor: saved.origin.ActorRole}
	}
	rows := make([][]any, len(saved.rows))
	for i, row := range saved.rows {
		// PHP writes an object with nothing in it as [].
		attributes := []byte("[]")
		var err error
		if len(row.record) > 0 {
			if attributes, err = json.Marshal(row.record); err != nil {
				return nil, err
			}
		}
		properties.Changes = row.changes
		written, err := json.Marshal(properties)
		if err != nil {
			return nil, err
		}
		rows[i] = []any{
			saved.caller.WorkspaceID, "crm", row.event, saved.entity.Type, saved.id, row.event, "user", saved.caller.UserID,
			attributes, written, pgtype.UUID{Bytes: batch, Valid: true}, saved.at, saved.at,
		}
	}
	return rows, nil
}
