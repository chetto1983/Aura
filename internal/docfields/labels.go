package docfields

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/docfields/rules"
)

// Kind is the list a label belongs to.
type Kind string

// The three lists.
const (
	KindType         Kind = "type"
	KindCounterparty Kind = "counterparty"
	KindTag          Kind = "tag"
)

// MaxNameRunes bounds a label name, so a list stays a list of names.
const MaxNameRunes = 200

// Label is one entry of the operator's lists, with the rule that suggests it.
type Label struct {
	ID              string          `json:"id"`
	Kind            Kind            `json:"kind"`
	Name            string          `json:"name"`
	Algorithm       rules.Algorithm `json:"match_algorithm"`
	Pattern         string          `json:"match_pattern"`
	CaseInsensitive bool            `json:"case_insensitive"`
	// AddedByAura is a name found on a paper that the person has not confirmed (fill_names.go).
	AddedByAura bool `json:"-"`
}

func validKind(k Kind) bool { return k == KindType || k == KindCounterparty || k == KindTag }

// NameKey is the form names are compared in: trimmed and lowered, so "gialli import " and
// "GIALLI IMPORT" are the stored "Gialli Import".
func NameKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// Labels lists one kind of the identity's labels, by name.
func (s *Store) Labels(ctx context.Context, identityID string, kind Kind) ([]Label, error) {
	if !validKind(kind) {
		return nil, invalid("unknown label kind %q", kind)
	}
	c, err := s.client(ctx, identityID)
	if err != nil {
		return nil, err
	}
	rows, err := c.Query(ctx, "SELECT FROM DocumentLabel WHERE kind = :kind ORDER BY name_key", map[string]any{"kind": string(kind)})
	if err != nil {
		return nil, fmt.Errorf("list labels: %w", err)
	}
	out := make([]Label, 0, len(rows))
	for _, row := range rows {
		out = append(out, decodeLabel(row))
	}
	return out, nil
}

// SaveLabel creates a label, or updates the one in.ID names, which is the person's from then on. So is
// the label Aura had added under the name of a new one. A rule is compiled before anything is written, so
// a regex that does not parse is refused with its parser's message.
func (s *Store) SaveLabel(ctx context.Context, identityID string, in Label) (Label, error) {
	in.Name = strings.TrimSpace(in.Name)
	if !validKind(in.Kind) {
		return Label{}, invalid("unknown label kind %q", in.Kind)
	}
	if in.Name == "" || utf8.RuneCountInString(in.Name) > MaxNameRunes {
		return Label{}, invalid("a label name has 1 to %d characters", MaxNameRunes)
	}
	if in.Algorithm == "" {
		in.Algorithm = rules.None
	}
	if _, err := rules.Compile(in.Algorithm, in.Pattern, in.CaseInsensitive); err != nil {
		return Label{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	c, err := s.client(ctx, identityID)
	if err != nil {
		return Label{}, err
	}
	defer lockIdentity(identityID)()
	if in.ID == "" {
		added, err := c.Query(ctx, "SELECT id FROM DocumentLabel WHERE kind = :kind AND name_key = :key AND made_by_aura = true",
			map[string]any{"kind": string(in.Kind), "key": NameKey(in.Name)})
		if err != nil {
			return Label{}, fmt.Errorf("read label: %w", err)
		}
		if len(added) > 0 {
			in.ID = str(added[0]["id"])
		}
	}
	if in.ID != "" {
		if err := typeLeaves(ctx, c, in.ID, in.Name); err != nil {
			return Label{}, err
		}
	}
	in.ID, err = saveNamed(ctx, c, "DocumentLabel", in.ID, "kind = :kind, name = :name, name_key = :name_key, "+
		"match_algorithm = :algorithm, match_pattern = :pattern, case_insensitive = :ci, made_by_aura = false",
		map[string]any{"kind": string(in.Kind), "name": in.Name, "name_key": NameKey(in.Name),
			"algorithm": string(in.Algorithm), "pattern": in.Pattern, "ci": in.CaseInsensitive},
		s.now().Format(timeLayout), fmt.Sprintf("a %s named %q already exists", in.Kind, in.Name))
	if err != nil {
		return Label{}, err
	}
	return in, nil
}

// DeleteLabel removes a label at the person's word, and takes it off the documents that hold it as
// removing it from each would: it is refused there, and a new paper may bring the name back.
func (s *Store) DeleteLabel(ctx context.Context, identityID, id string) error {
	c, err := s.client(ctx, identityID)
	if err != nil {
		return err
	}
	defer lockIdentity(identityID)()
	rows, err := c.Query(ctx, "SELECT FROM DocumentLabel WHERE id = :id", map[string]any{"id": id})
	if err != nil {
		return fmt.Errorf("read label: %w", err)
	}
	if len(rows) == 0 {
		return fmt.Errorf("%w: label %s", ErrNotFound, id)
	}
	if err := typeLeaves(ctx, c, id, ""); err != nil {
		return err
	}
	sc := newScript()
	if err := sc.endLabels(ctx, c, []Label{decodeLabel(rows[0])}, true, nil, nil, s.now()); err != nil {
		return err
	}
	if _, err := c.Script(ctx, sc.text(), sc.params); err != nil {
		return fmt.Errorf("delete label: %w", err)
	}
	return nil
}

func decodeLabel(row map[string]any) Label {
	return Label{
		ID: str(row["id"]), Kind: Kind(str(row["kind"])), Name: str(row["name"]),
		Algorithm: rules.Algorithm(str(row["match_algorithm"])), Pattern: str(row["match_pattern"]),
		CaseInsensitive: row["case_insensitive"] == true, AddedByAura: row["made_by_aura"] == true,
	}
}
