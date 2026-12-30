package crmdb

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	oklog "github.com/oklog/ulid/v2"

	"github.com/chetto1983/aura/internal/crm/crmdb/sqlc"
)

// WorkspaceSlug names the one workspace every person of Aura joins.
const WorkspaceSlug = "aura"

// The owner of the team workspace is an account nobody signs in to.
const (
	ownerName     = "Aura"
	ownerEmail    = "owner@aura-crm.invalid"
	workspaceName = "Aura"
)

// seedField is one field of an installation just born. Its choices are in the order people see them.
type seedField struct {
	entity, code, name, kind string
	// system is a field nobody may delete.
	system bool
	// many takes up to five values, each on one record only.
	many    bool
	choices []seedChoice
}

type seedChoice struct{ name, color string }

// What a new installation of the CRM holds, in Italian, as recorded in
// internal/crm/testdata/recorded/new.sql. The fields of one kind are in the order people see them.
var seedFields = []seedField{
	{entity: "company", code: "icp", name: "ICP", kind: "toggle"},
	{entity: "company", code: "domains", name: "Domini", kind: "domain", system: true, many: true},
	{entity: "company", code: "linkedin", name: "LinkedIn", kind: "link"},
	{entity: "opportunity", code: "amount", name: "Importo", kind: "currency", system: true},
	{entity: "opportunity", code: "close_date", name: "Data di chiusura", kind: "date", system: true},
	{entity: "opportunity", code: "stage", name: "Fase", kind: "select", system: true, choices: []seedChoice{
		{"Prospezione", "#9b69ff"}, {"Qualificazione", "#266df0"}, {"Analisi delle esigenze", "#02b9eb"},
		{"Proposta di valore", "#cfb701"}, {"Identificazione dei decisori", "#db4beb"}, {"Analisi della percezione", "#f5a300"},
		{"Proposta/Preventivo", "#fa4b94"}, {"Negoziazione/Revisione", "#f87614"}, {"Chiusa vinta", "#05d17e"}, //nolint:misspell // Italian "preventivo", a price quote.
		{"Chiusa persa", "#a2a4a7"},
	}},
	{entity: "note", code: "body", name: "Testo", kind: "rich-editor", system: true},
	{entity: "people", code: "emails", name: "Email", kind: "email", system: true, many: true},
	{entity: "people", code: "phone_number", name: "Telefono", kind: "phone"},
	{entity: "people", code: "job_title", name: "Qualifica", kind: "text"},
	{entity: "people", code: "linkedin", name: "LinkedIn", kind: "link"},
	{entity: "task", code: "status", name: "Stato", kind: "select", system: true, choices: []seedChoice{
		{"Da fare", "#9b69ff"}, {"In corso", "#266df0"}, {"Completata", "#05d17e"},
	}},
	{entity: "task", code: "priority", name: "Priorità", kind: "select", system: true, choices: []seedChoice{
		{"Bassa", "#a2a4a7"}, {"Media", "#f5a300"}, {"Alta", "#ff5454"},
	}},
	{entity: "task", code: "description", name: "Descrizione", kind: "rich-editor"},
	{entity: "task", code: "due_date", name: "Scadenza", kind: "date-time"},
}

// Seed gives a database with no workspace what an installation just born holds: the owner, the
// workspace, its fields and their choices. On any other database it writes nothing.
func Seed(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	at := pgtype.Timestamp{Time: now.UTC().Truncate(time.Second), Valid: true}
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		queries := sqlc.New(tx)
		if err := queries.LockSeed(ctx); err != nil {
			return err
		}
		there, err := queries.AnyWorkspace(ctx)
		if err != nil || there {
			return err
		}
		return seed(ctx, queries, at)
	})
	if err != nil {
		return fmt.Errorf("make what a new CRM holds: %w", err)
	}
	return nil
}

func seed(ctx context.Context, queries *sqlc.Queries, at pgtype.Timestamp) error {
	owner, workspace := NewID(), NewID()
	if err := queries.InsertUser(ctx, sqlc.InsertUserParams{
		ID: owner, Name: ownerName, Email: ownerEmail,
		CurrentWorkspaceID: pgtype.Text{String: workspace, Valid: true}, Now: at,
	}); err != nil {
		return err
	}
	if err := queries.SeedWorkspace(ctx, sqlc.SeedWorkspaceParams{
		ID: workspace, UserID: owner, Name: workspaceName, Slug: WorkspaceSlug, Now: at,
	}); err != nil {
		return err
	}
	tenant := pgtype.Text{String: workspace, Valid: true}
	places := map[string]int64{}
	for _, f := range seedFields {
		places[f.entity]++
		id := NewID()
		if err := queries.SeedField(ctx, sqlc.SeedFieldParams{
			ID: id, TenantID: tenant, Code: f.code, Name: f.name, Type: f.kind, EntityType: f.entity,
			SortOrder: pgtype.Int8{Int64: places[f.entity], Valid: true}, SystemDefined: f.system,
			Settings: f.settings(), Now: at,
		}); err != nil {
			return err
		}
		for i, choice := range f.choices {
			if err := queries.SeedOption(ctx, sqlc.SeedOptionParams{
				ID: NewID(), TenantID: tenant, CustomFieldID: id,
				Name:      pgtype.Text{String: choice.name, Valid: true},
				SortOrder: pgtype.Int8{Int64: int64(i), Valid: true},
				Settings:  []byte(`{"color":"` + choice.color + `"}`), Now: at,
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// settings is the field's settings as the rows of an installation have them, the order of the names included.
func (f seedField) settings() []byte {
	most := 1
	if f.many {
		most = 5
	}
	return fmt.Appendf(nil, `{"visible_in_list":true,"list_toggleable_hidden":false,"visible_in_view":true,`+
		`"searchable":false,"encrypted":false,"enable_option_colors":%t,"allow_multiple":%t,"max_values":%d,`+
		`"unique_per_entity_type":%t,"additional":[]}`, len(f.choices) > 0, f.many, most, f.many)
}

// NewID is an id as the tables have them. Ids made one after the other sort in that order.
func NewID() string {
	return strings.ToLower(oklog.Make().String())
}
