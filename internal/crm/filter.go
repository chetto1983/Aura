package crm

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The size of a filter. They bound what one call can ask of the database, with the time a query may
// take (crmdb.Open).
const (
	maxConditions = 20
	maxLevels     = 3
	maxListValues = 100
	maxTextLength = 1000
	// maxPartLength is for the text looked for inside another, whose cost is the product of the two.
	maxPartLength = 255
)

// FieldSet is what a filter is read against: the fields of one kind of record, and who asks, where
// and when.
type FieldSet struct {
	entity *Entity
	custom []field
	caller Caller
	// zone is where the caller's days begin.
	zone *time.Location
	now  time.Time
}

func (s *Store) fieldSet(c Caller, e *Entity, fields customFields) (FieldSet, error) {
	zone, err := s.zone(c)
	return FieldSet{entity: e, custom: fields[e.Type], caller: c, zone: zone, now: s.options.Now()}, err
}

// Filter is what a list is narrowed by. The zero Filter keeps every record.
type Filter struct{ conditions all }

// ParseFilter reads conditions as JSON gives them, the numbers as json.Number. What it does not
// understand it refuses, saying where it is and what is accepted there: a condition left out would
// answer records nobody asked for. Only at its top may a filter hold no condition.
func ParseFilter(raw map[string]any, fields FieldSet) (Filter, error) {
	reader := filterReader{FieldSet: fields}
	conditions, err := reader.object("filter", raw, 0)
	return Filter{conditions}, err
}

// SQL is the filter as a condition on the record `r`. Its values are added to args, and the text
// holds fixed words only.
func (f Filter) SQL(args *[]any) string {
	q := &statement{args: *args}
	text := f.conditions.sql(q)
	*args = q.args
	return text
}

// filterReader turns one filter into conditions, counting them.
type filterReader struct {
	FieldSet
	read int
}

// wrong refuses the part of the filter at a path.
func wrong(at, format string, values ...any) error {
	return &InputError{at + ": " + fmt.Sprintf(format, values...)}
}

// short is what a refusal repeats of a text it was sent.
func short(text string) string {
	const most = 60
	if letters := []rune(text); len(letters) > most {
		return string(letters[:most]) + "…"
	}
	return text
}

func under(at, name string) string { return at + "." + short(name) }

// object reads an object whose conditions must all hold, at a level of $and, $or and $not.
func (p *filterReader) object(at string, raw map[string]any, level int) (all, error) {
	var conditions all
	for _, name := range slices.Sorted(maps.Keys(raw)) {
		read, err := p.named(under(at, name), name, raw[name], level)
		if err != nil {
			return nil, err
		}
		conditions = append(conditions, read)
	}
	return conditions, nil
}

func (p *filterReader) named(at, name string, raw any, level int) (condition, error) {
	switch name {
	case "$and", "$or", "$not":
		if level == maxLevels {
			return nil, wrong(at, "$and, $or e $not stanno uno dentro l'altro per %d livelli al massimo.", maxLevels)
		}
		return p.logic(at, name, raw, level+1)
	case "custom_fields":
		return p.customFields(at, raw)
	}
	natives := nativeFilters(*p.entity)
	i := slices.IndexFunc(natives, func(n nativeFilter) bool { return n.name == name })
	if i < 0 {
		why := "non è un campo che si può filtrare qui."
		if slices.ContainsFunc(p.custom, func(f field) bool { return f.Code == name }) {
			why = "è un campo personalizzato, va dentro custom_fields."
		}
		return nil, wrong(at, "%s Ammessi: %s.", why, strings.Join(p.entity.FilterNames(), ", "))
	}
	return p.native(at, natives[i], raw)
}

func (p *filterReader) logic(at, name string, raw any, level int) (condition, error) {
	if name == "$not" {
		inside, err := p.nested(at, raw, level)
		return not{inside}, err
	}
	list, ok := raw.([]any)
	if !ok || len(list) == 0 {
		return nil, wrong(at, "deve essere un elenco non vuoto di oggetti, ognuno con le sue condizioni.")
	}
	var read []condition
	for i, entry := range list {
		one, err := p.nested(at+"."+strconv.Itoa(i), entry, level)
		if err != nil {
			return nil, err
		}
		read = append(read, one)
	}
	if name == "$or" {
		return either(read), nil
	}
	return all(read), nil
}

// nested reads the object inside $and, $or or $not. One that asks nothing is refused: as part of
// an $or it would keep every record.
func (p *filterReader) nested(at string, raw any, level int) (condition, error) {
	object, ok := raw.(map[string]any)
	if !ok {
		return nil, wrong(at, "deve essere un oggetto con almeno una condizione.")
	}
	before := p.read
	read, err := p.object(at, object, level)
	if err == nil && p.read == before {
		err = wrong(at, "deve contenere almeno una condizione.")
	}
	return read, err
}

func (p *filterReader) customFields(at string, raw any) (condition, error) {
	object, ok := raw.(map[string]any)
	if !ok {
		return nil, wrong(at, "deve essere un oggetto, con il codice di ogni campo e i suoi operatori.")
	}
	var conditions all
	for _, code := range slices.Sorted(maps.Keys(object)) {
		read, err := p.customField(under(at, code), code, object[code])
		if err != nil {
			return nil, err
		}
		conditions = append(conditions, read)
	}
	return conditions, nil
}

func (p *filterReader) customField(at, code string, raw any) (condition, error) {
	why := "non è un campo personalizzato che si può filtrare."
	var known []string
	for _, f := range p.custom {
		takes, filterable := f.filterType()
		if filterable {
			known = append(known, f.Code)
		}
		if f.Code != code {
			continue
		}
		if filterable {
			on := place{column: fieldKinds[f.Type].column, field: f.ID, entity: p.entity.Type, workspace: p.caller.WorkspaceID}
			return p.value(at, asked{on: on, kind: f.Type, takes: takes, options: f.Options}, raw)
		}
		why = "non si può filtrare: il suo testo si cerca con search."
		if f.Encrypted {
			why = "è cifrato, non si può filtrare."
		}
	}
	if len(known) == 0 {
		known = []string{"nessuno"}
	}
	return nil, wrong(at, "%s Ammessi: %s.", why, strings.Join(known, ", "))
}

// operators reads the object of operators given to a field, and counts each as a condition. Inside
// it a name of also is left to the caller, uncounted.
func (p *filterReader) operators(at string, raw any, takes []string, also ...string) (map[string]any, []string, error) {
	accepted := strings.Join(append(slices.Clone(takes), also...), ", ")
	object, ok := raw.(map[string]any)
	if !ok || len(object) == 0 {
		return nil, nil, wrong(at, "deve essere un oggetto con un operatore, come {\"%s\": …}. Ammessi: %s.", takes[0], accepted)
	}
	names := slices.Sorted(maps.Keys(object))
	for _, name := range names {
		if slices.Contains(also, name) {
			continue
		}
		if !slices.Contains(takes, name) {
			return nil, nil, wrong(under(at, name), "non è un operatore di questo campo. Ammessi: %s.", accepted)
		}
		if p.read++; p.read > maxConditions {
			return nil, nil, &InputError{fmt.Sprintf("filter: può contenere al massimo %d condizioni, e ogni operatore ne conta una.", maxConditions)}
		}
	}
	return object, names, nil
}

func (p *filterReader) native(at string, native nativeFilter, raw any) (condition, error) {
	switch {
	case native.relation != nil:
		return p.related(at, native, raw)
	case native.says.Type == computedType:
		return p.computed(at, native, raw)
	}
	return p.value(at, asked{on: place{column: native.name}, kind: native.says.Type, takes: filterType{Operators: native.says.Operators}}, raw)
}

// related reads the ids a relation leads to. The fields of the related record are not asked here
// (the spec's section 4).
func (p *filterReader) related(at string, native nativeFilter, raw any) (condition, error) {
	if object, ok := raw.(map[string]any); ok {
		for _, name := range slices.Sorted(maps.Keys(object)) {
			if !strings.HasPrefix(name, "$") {
				return nil, wrong(under(at, name), "non si filtra sui campi di un record collegato: cerca prima quei record, poi indica qui i loro id. Ammessi: %s.",
					strings.Join(native.says.Operators, ", "))
			}
		}
	}
	object, names, err := p.operators(at, raw, native.says.Operators)
	if err != nil {
		return nil, err
	}
	var conditions all
	for _, operator := range names {
		here := under(at, operator)
		linked := linkedTo{relation: *native.relation, workspace: p.caller.WorkspaceID}
		if operator == isEmpty {
			empty, err := yesOrNo(here, object[operator])
			if err != nil {
				return nil, err
			}
			conditions = append(conditions, unless(empty, linked))
			continue
		}
		if linked.ids, err = ids(here, object[operator], native.relation.table == usersTable); err != nil {
			return nil, err
		}
		conditions = append(conditions, unless(negative[operator], linked))
	}
	return conditions, nil
}

// computed reads stale_days and assigned_to_me, which are no column.
func (p *filterReader) computed(at string, native nativeFilter, raw any) (condition, error) {
	object, names, err := p.operators(at, raw, native.says.Operators)
	if err != nil {
		return nil, err
	}
	operand := object[names[0]]
	if native.name == assignedToMe {
		if operand != true {
			return nil, wrong(under(at, names[0]), "deve essere true: le attività di altri si filtrano con assignees.")
		}
		i := slices.IndexFunc(p.entity.relations, func(r relation) bool { return r.include == "assignees" })
		return linkedTo{relation: p.entity.relations[i], workspace: p.caller.WorkspaceID, ids: []string{p.caller.UserID}}, nil
	}
	days, ok := int64(0), false
	if _, written := operand.(string); !written {
		days, ok = whole(operand)
	}
	if !ok || days < 1 || days > maxStaleDays {
		return nil, wrong(under(at, names[0]), "deve essere un numero intero di giorni, da 1 a %d.", maxStaleDays)
	}
	return stale{since: p.now.UTC().Add(-time.Duration(days) * 24 * time.Hour), workspace: p.caller.WorkspaceID}, nil
}

// asked is a value a filter tests: where it is, its type, the operators it takes and, for a choice,
// its options.
type asked struct {
	on      place
	kind    string
	takes   filterType
	options []option
}

// value reads the operators on a column or a custom field.
func (p *filterReader) value(at string, of asked, raw any) (condition, error) {
	object, names, err := p.operators(at, raw, of.takes.Operators, slices.Sorted(maps.Keys(of.takes.SubFields))...)
	if err != nil {
		return nil, err
	}
	var conditions all
	for _, operator := range names {
		here, operand := under(at, operator), object[operator]
		if inside, ok := of.takes.SubFields[operator]; ok {
			read, err := p.value(here, asked{on: of.on, kind: hostOf + of.kind, takes: inside}, operand)
			if err != nil {
				return nil, err
			}
			conditions = append(conditions, read)
			continue
		}
		if operator == isEmpty {
			empty, err := yesOrNo(here, operand)
			if err != nil {
				return nil, err
			}
			conditions = append(conditions, unless(empty, holds{of.on, filled{of.on.column}}))
			continue
		}
		read, err := p.test(here, of, operator, operand)
		if err != nil {
			return nil, err
		}
		conditions = append(conditions, unless(negative[operator], holds{of.on, read}))
	}
	return conditions, nil
}
