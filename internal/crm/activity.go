package crm

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ActivityQuery is what the history is asked: one record's, or everybody's.
type ActivityQuery struct {
	RecordType, RecordID string
	// Days is how far back; zero is all of one record's history, and recentDays of everybody's.
	Days int
	// Page starts at 1; zero is 1.
	Page int
}

const (
	activityPerPage = 25
	recentDays      = 7
	// allDays is further back than any history goes, and no further than time can count.
	allDays = 36500
	// historyLayout writes a moment with its offset, `+00:00` in UTC too.
	historyLayout = "2006-01-02T15:04:05-07:00"
)

// ActivityPage is one page of the history, the newest save first.
type ActivityPage struct {
	Items []Save `json:"items"`
	Total int    `json:"total"`
	Page  int    `json:"page"`
	// Days is how far back the history was read; null is all of it.
	Days     *int `json:"days"`
	HasMore  bool `json:"has_more"`
	NextPage *int `json:"next_page"`
}

// Save is what one person changed in one record at once.
type Save struct {
	At     string      `json:"at"`
	By     *string     `json:"by"`
	Source *string     `json:"source"`
	Event  string      `json:"event"`
	Record SavedRecord `json:"record"`
	// Changes are the record's own columns first, then the custom fields and links, the last written
	// first.
	Changes []Change `json:"changes"`
	// Aura is the agent's run behind the save, null for a person's own.
	Aura json.RawMessage `json:"aura"`
}

// SavedRecord names the record of a save.
type SavedRecord struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Change is one field, as a person reads it before and after; null is no value.
type Change struct {
	Field string  `json:"field"`
	Old   *string `json:"old"`
	New   *string `json:"new"`
}

// Activity answers the history of one record, or of every record to an administrator, with one
// statement for the page: the saves counted and cut by Postgres, each with its rows.
func (s *Store) Activity(ctx context.Context, c Caller, q ActivityQuery) (ActivityPage, error) {
	if err := s.mayRead(ctx, c, q); err != nil {
		return ActivityPage{}, err
	}
	page := max(q.Page, 1)
	if page > MaxPage || q.Days < 0 {
		return ActivityPage{}, &InputError{fmt.Sprintf("La pagina va da 1 a %d, e i giorni sono almeno 1.", MaxPage)}
	}
	days := q.Days
	if days == 0 && q.RecordID == "" {
		days = recentDays
	}
	zone, err := s.zone(c)
	if err != nil {
		return ActivityPage{}, err
	}
	encrypted, err := s.encrypted(ctx, c.WorkspaceID)
	if err != nil {
		return ActivityPage{}, err
	}
	sql, args := s.historySQL(c.WorkspaceID, q, days, page)
	read, err := s.query(ctx, sql, args)
	if err != nil {
		return ActivityPage{}, fmt.Errorf("read the history: %w", err)
	}
	total := takeTotal(read)
	answered := ActivityPage{Items: s.saves(read, zone, encrypted), Total: total, Page: page, HasMore: page*activityPerPage < total}
	if days > 0 {
		answered.Days = &days
	}
	if answered.HasMore {
		next := page + 1
		answered.NextPage = &next
	}
	return answered, nil
}

// mayRead refuses a history that is not the caller's to read, or of a record that is not there.
func (s *Store) mayRead(ctx context.Context, c Caller, q ActivityQuery) error {
	var e Entity
	if q.RecordType != "" {
		var known bool
		if e, known = EntityOf(q.RecordType); !known {
			return &InputError{fmt.Sprintf("Tipo di record sconosciuto: %q. Ammessi: %s.", q.RecordType, strings.Join(entityTypes(), ", "))}
		}
	}
	switch {
	case q.RecordID == "":
		if c.Role != RoleAdmin {
			return &InputError{"Il tuo ruolo non legge la cronologia di tutto il CRM: indica record_type e record_id di un record."}
		}
		return nil
	case q.RecordType == "":
		return &InputError{"Con record_id serve anche record_type."}
	}
	notThere := &InputError{"Record non trovato."}
	if !isID(q.RecordID) {
		return notThere
	}
	sql := &statement{}
	var there bool
	err := s.pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM "+e.Table+" r WHERE r.id = "+sql.arg(q.RecordID)+
		" AND "+sql.live("r", e.Table, c.WorkspaceID)+")", sql.args...).Scan(&there)
	if err != nil {
		return fmt.Errorf("look for the %s: %w", e.Type, err)
	}
	if !there {
		return notThere
	}
	return nil
}

func entityTypes() []string {
	types := make([]string, len(entities))
	for i, e := range entities {
		types[i] = e.Type
	}
	return types
}

// historySQL reads a page of saves with the rows each is made of. A save is what one request wrote
// of one record (batch_uuid; a row without one is its own). The newest come first and, of the same
// moment, the one written last, or pages would repeat some and lose others. The total is joined to
// the page, so that a page past the end still has it.
func (s *Store) historySQL(workspaceID string, q ActivityQuery, days, page int) (string, []any) {
	query := &statement{}
	workspace := query.arg(workspaceID)
	where := "l.workspace_id = " + workspace + " AND l.subject_type = ANY (" + query.arg(entityTypes()) + "::text[])"
	if q.RecordType != "" {
		where += " AND l.subject_type = " + query.arg(q.RecordType)
	}
	if q.RecordID != "" {
		where += " AND l.subject_id = " + query.arg(q.RecordID)
	}
	if days > 0 && days < allDays {
		where += " AND l.created_at >= " + query.arg(s.options.Now().UTC().Add(-time.Duration(days)*24*time.Hour)) + "::timestamp"
	}
	saves := "SELECT l.subject_type, l.subject_id, coalesce(l.batch_uuid::text, l.id::text) AS batch, max(l.created_at) AS at, " +
		"max(l.id) AS newest, array_agg(l.id) AS ids FROM activity_log l WHERE " + where + " GROUP BY 1, 2, 3"
	names := make([]string, len(entities))
	var joins strings.Builder
	for i, e := range entities {
		alias := "n" + strconv.Itoa(i)
		names[i] = alias + "." + e.name
		joins.WriteString(" LEFT JOIN " + e.Table + " " + alias + " ON p.subject_type = '" + e.Type + "' AND " + alias +
			".id = p.subject_id AND " + alias + ".workspace_id = " + workspace)
	}
	order := " ORDER BY at DESC NULLS LAST, newest DESC"
	return "WITH saves AS (" + saves + ") SELECT n.total, p.subject_type, p.subject_id, p.newest, p.at, coalesce(" +
		strings.Join(names, ", ") + ", '') AS name, l.event, l.attribute_changes, l.properties, u.name AS by" +
		" FROM (SELECT count(*) AS total FROM saves) n LEFT JOIN (SELECT * FROM saves" + order + " LIMIT " +
		query.arg(activityPerPage) + " OFFSET " + query.arg((page-1)*activityPerPage) + ") p ON true" + joins.String() +
		" LEFT JOIN activity_log l ON l.id = ANY (p.ids)" +
		" LEFT JOIN users u ON l.causer_type = 'user' AND u.id = l.causer_id" +
		" ORDER BY p.at DESC NULLS LAST, p.newest DESC, l.id DESC", query.args
}

// saves folds the rows of a page, the last written of each save first, into saves.
func (s *Store) saves(read []map[string]any, zone *time.Location, encrypted map[[2]string]string) []Save {
	saves := []Save{}
	var rows []map[string]any
	for i, row := range read {
		if row["newest"] == nil {
			continue // an empty page is one row of nothing beside the total
		}
		rows = append(rows, row)
		if i+1 == len(read) || read[i+1]["newest"] != row["newest"] {
			saves = append(saves, s.save(rows, zone, encrypted))
			rows = nil
		}
	}
	return saves
}

// save reads who and when from the last row written, and the changes from all of them.
func (s *Store) save(rows []map[string]any, zone *time.Location, encrypted map[[2]string]string) Save {
	last := rows[0]
	morph, _ := last["subject_type"].(string)
	e, _ := EntityOf(morph)
	id, _ := last["subject_id"].(string)
	name, _ := last["name"].(string)
	save := Save{Record: SavedRecord{Type: e.Type, ID: id, Name: name, URL: s.url(&e, id)}, Changes: []Change{}}
	if at, ok := last["at"].(time.Time); ok {
		save.At = at.In(zone).Format(historyLayout)
	}
	if by, ok := last["by"].(string); ok {
		save.By = &by
	}
	var events []string
	var fields []Change
	for _, row := range rows {
		event, _ := row["event"].(string)
		events = append(events, event)
		var said struct {
			Source  *string         `json:"source"`
			Aura    json.RawMessage `json:"aura"`
			Changes []loggedChange  `json:"custom_field_changes"`
		}
		s.readLogged(id, row["properties"], &said)
		if save.Source == nil {
			save.Source = said.Source
		}
		if save.Aura == nil {
			save.Aura = said.Aura
		}
		for _, change := range said.Changes {
			// That it changed is history; what it held is ciphertext.
			if field, hidden := encrypted[[2]string{morph, change.Code}]; hidden {
				s.leftOut(field, errEncrypted)
				fields = append(fields, Change{Field: change.Label})
				continue
			}
			fields = append(fields, change.read())
		}
		save.Changes = append(save.Changes, s.columnChanges(id, row["attribute_changes"])...)
	}
	save.Changes = append(save.Changes, fields...)
	// A save that made or deleted the record says so, whatever else it wrote.
	save.Event = events[0]
	for _, event := range []string{"created", "deleted", "restored", "updated"} {
		if slices.Contains(events, event) {
			save.Event = event
			break
		}
	}
	return save
}
