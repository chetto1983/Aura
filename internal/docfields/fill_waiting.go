package docfields

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// What waits for the person and what does not (spec, sections 2.10 and 2.11). Two words of df_fill keep
// a file out of "Da controllare": "skipped", for what is no paper, and "before", for what an older Aura
// had indexed. The person's word on those from before is one row of DocumentFieldsStamp: one write
// however many they are, which a second press or a restart does not change.

const (
	stampFillBefore  = "fill-before"
	stampCompanyLine = "company_line"
	fillSkipped      = "skipped"
)

// paperKinds are the file types that are papers. Notes, logs, code and pictures are not.
var paperKinds = []string{"pdf", "word", "spreadsheet", "presentation"}

// Delivered gives the object keys of the files Aura delivered to a person. Their record does not say
// whether she wrote them, so none is filled.
type Delivered func(ctx context.Context, identityID string) (keys []string, err error)

// WithDelivered gives s the files Aura delivered. Without them every file is the person's.
func (s *Store) WithDelivered(read Delivered) *Store {
	s.delivered = read
	return s
}

// FillState is what the lines over the person's documents are made of.
type FillState struct {
	// Before are the papers an older Aura had indexed, still waiting for the person's word.
	Before int
	// Waiting are the papers under "Da controllare".
	Waiting              int
	CompanyLineDismissed bool
}

// FillState reads them. What waits is counted only when countWaiting asks for it, and the line it is for
// was not dismissed.
func (s *Store) FillState(ctx context.Context, identityID string, countWaiting bool) (state FillState, err error) {
	defer func() { err = withoutDetail(err) }()
	c, err := s.client(ctx, identityID)
	if err != nil {
		return FillState{}, err
	}
	stamps, err := readStamps(ctx, c)
	if err != nil {
		return FillState{}, err
	}
	state.CompanyLineDismissed = slices.Contains(stamps, stampCompanyLine)
	indexed, err := hasIndexedDocuments(ctx, c)
	if err != nil || !indexed {
		return state, err
	}
	if _, err := s.sortOut(ctx, identityID, c, map[string]any{}); err != nil {
		return FillState{}, err
	}
	if countWaiting && !state.CompanyLineDismissed {
		waiting, err := s.List(ctx, identityID, ListQuery{Inbox: true, FileType: "all", Counts: CountOnly})
		if err != nil {
			return FillState{}, err
		}
		state.Waiting = waiting.Total
	}
	if slices.Contains(stamps, stampFillBefore) {
		return state, nil
	}
	state.Before, _, err = countOnly(ctx, c, "df_fill = '"+fillBefore+
		"' AND df_reviewed_at IS NULL AND (df_gone_at IS NULL OR df_gone_at <> indexed_at)", nil)
	if err != nil {
		return FillState{}, fmt.Errorf("count the papers from before: %w", err)
	}
	return state, nil
}

// FillBefore makes the papers from before due: the person's word to fill them.
func (s *Store) FillBefore(ctx context.Context, identityID string) (err error) {
	defer func() { err = withoutDetail(err) }()
	c, err := s.client(ctx, identityID)
	if err != nil {
		return err
	}
	// A library nothing was indexed into has none.
	indexed, err := hasIndexedDocuments(ctx, c)
	if err != nil || !indexed {
		return err
	}
	// First they are told apart from what arrives with this code.
	if err := s.markBefore(ctx, identityID); err != nil {
		return err
	}
	defer lockIdentity(identityID)()
	// n puts it among the counts the fill pass reads before every paper (readLooks).
	if _, err := c.Command(ctx, "UPDATE "+arcadedb.DocumentFieldsStampType+" SET id = :id, n = 1 UPSERT WHERE id = :id",
		map[string]any{"id": stampFillBefore}); err != nil {
		return fmt.Errorf("fill the papers from before: %w", err)
	}
	return nil
}

// DismissCompanyLine keeps the line that asks for the person's firm away for good.
func (s *Store) DismissCompanyLine(ctx context.Context, identityID string) (err error) {
	defer func() { err = withoutDetail(err) }()
	c, err := s.client(ctx, identityID)
	if err != nil {
		return err
	}
	defer lockIdentity(identityID)()
	return writeStamp(ctx, c, stampCompanyLine)
}

// sortOut marks "skipped" the files the rules pass has read that are no papers, before any of them is
// read, asked about or counted. It returns the condition that admits the papers, with its params.
func (s *Store) sortOut(ctx context.Context, identityID string, c *arcadedb.Client, params map[string]any) (paper string, err error) {
	if err := s.markBefore(ctx, identityID); err != nil {
		return "", err
	}
	delivered := []string{}
	if s.delivered != nil {
		keys, err := s.delivered(ctx, identityID)
		if err != nil {
			return "", fmt.Errorf("read the files Aura delivered: %w", err)
		}
		delivered = append(delivered, keys...)
	}
	var extensions []string
	for _, kind := range paperKinds {
		extensions = append(extensions, fileTypeExtensions(kind)...)
	}
	params["paper_names"] = `.*\.(` + strings.Join(extensions, "|") + ")"
	params["delivered"] = delivered
	paper = "(file_name.toLowerCase() MATCHES :paper_names AND source_key NOT IN :delivered)"
	// Those from before are many and do not change: they are gone through once in the life of the process,
	// not before every paper (0.7 s a time over 37,500 of them, measured 2026-12-28).
	s.mu.Lock()
	sorted := s.beforeSorted[identityID]
	s.mu.Unlock()
	unsorted := "df_fill IS NULL"
	if !sorted {
		unsorted = "(df_fill IS NULL OR df_fill = '" + fillBefore + "')"
	}
	// In batches, as markBefore, so an edit waits for one at most.
	statement := fmt.Sprintf("UPDATE %s SET df_fill = '%s' WHERE df_passed_at IS NOT NULL AND %s AND NOT %s LIMIT %d",
		arcadedb.IndexedDocumentType, fillSkipped, unsorted, paper, markBeforeBatch)
	for done := markBeforeBatch; done >= markBeforeBatch; {
		unlock := lockIdentity(identityID)
		rows, err := c.Command(ctx, statement, params)
		unlock()
		if err != nil {
			return "", fmt.Errorf("set aside what is no paper: %w", err)
		}
		done = affected(rows)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.beforeSorted[identityID] = true
	return paper, nil
}
