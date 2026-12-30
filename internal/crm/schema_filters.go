package crm

// What the schema says can be filtered, which is what ParseFilter accepts: both read this file.

type filterField struct {
	Type      string   `json:"type"`
	Name      string   `json:"name,omitempty"`
	Entity    string   `json:"entity,omitempty"`
	Operand   string   `json:"operand,omitempty"`
	Operators []string `json:"operators,omitempty"`
	Values    []string `json:"values,omitempty"`
	Options   []string `json:"options,omitempty"`
	Example   any      `json:"example,omitempty"`
}

type filterType struct {
	Operators []string              `json:"operators"`
	Matching  string                `json:"matching,omitempty"`
	Partial   string                `json:"partial_matching,omitempty"`
	SubFields map[string]filterType `json:"sub_fields,omitempty"`
	Matches   string                `json:"matches,omitempty"`
	Example   any                   `json:"example,omitempty"`
}

// exampleID stands for an id in an example.
const exampleID = "01J8Z4Y6T5Q2M9N3B7K1W0X8VD"

var (
	textOperators   = []string{"$eq", "$contains", "$starts_with", "$ends_with", "$is_empty"}
	orderOperators  = []string{"$eq", "$gt", "$gte", "$lt", "$lte", "$is_empty"}
	oneOperators    = []string{"$eq", "$in", "$not_in", "$is_empty"}
	manyOperators   = []string{"$has_any", "$has_none", "$is_empty"}
	switchOperators = []string{"$eq", "$is_empty"}
	listOperators   = []string{"$has_any", "$has_none", "$contains", "$starts_with", "$ends_with", "$is_empty"}
	idOperators     = []string{"$in", "$not_in", "$is_empty"}

	// sources are where a record can have been made.
	sources = []string{"web", "sample", "import", "api", "mcp", "chat", "mailbox", "system"}
)

func matchOne(operator string, value any) map[string]any { return map[string]any{operator: value} }

func byHost(matches string) map[string]filterType {
	return map[string]filterType{"domain": {
		Operators: []string{"$in", "$not_in"}, Matches: matches,
		Example: matchOne("domain", matchOne("$in", []string{"acme.com"})),
	}}
}

// filterTypes are the operators of each type of custom field a filter can ask.
var filterTypes = map[string]filterType{
	"text":     {Operators: textOperators, Example: matchOne("$contains", "Acme renewal")},
	"number":   {Operators: orderOperators, Example: matchOne("$gte", 42)},
	"currency": {Operators: orderOperators, Example: matchOne("$gte", 15000)},
	"date":     {Operators: orderOperators, Example: matchOne("$gte", "2026-09-10")},
	"date-time": {Operators: orderOperators, Matching: "a day such as 2026-10-01 is that whole day where the person is",
		Example: matchOne("$gte", "2025-01-15T10:30:00Z")},
	"toggle":         {Operators: switchOperators, Example: matchOne("$eq", true)},
	"checkbox":       {Operators: switchOperators, Example: matchOne("$eq", true)},
	"select":         {Operators: oneOperators},
	"radio":          {Operators: oneOperators},
	"toggle-buttons": {Operators: oneOperators},
	"multi-select":   {Operators: manyOperators},
	"checkbox-list":  {Operators: manyOperators},
	"tags-input": {Operators: manyOperators, Matching: "the whole tag, in any letter case",
		Example: matchOne("$has_any", []string{"priority", "customer"})},
	"email": {Operators: listOperators, Matching: "the whole address, in any letter case", Partial: "the address",
		SubFields: byHost("what follows the @ of any of the addresses"), Example: matchOne("$has_any", []string{"user@example.com"})},
	"phone": {Operators: listOperators, Matching: "the number however written, with or without its country code, one without it being Italian, such as +39 02 123456",
		Partial: "the number without spaces, such as +3902123456, an extension after it as ;ext=12",
		Example: matchOne("$has_any", []string{"+390212345678"})},
	"link": {Operators: listOperators, Matching: "the whole address, in any letter case, with or without https:// and a final slash",
		Partial:   "the address as it was written, with https:// only if it was typed",
		SubFields: byHost("the host of any of the addresses, with or without www"), Example: matchOne("$has_any", []string{"https://example.com"})},
	"domain": {Operators: listOperators, Matching: "the host, also taken from a web address, with or without www",
		Partial: "the host alone", Example: matchOne("$has_any", []string{"example.com"})},
}

func members() filterField {
	return filterField{
		Type: "members", Operand: "ids of colleagues, as who-ami-tool gives them",
		Operators: idOperators, Example: matchOne("$in", []string{exampleID}),
	}
}

func moments() filterField {
	return filterField{Type: "date-time", Operators: orderOperators, Example: matchOne("$gte", "2026-01-01")}
}

// nativeFilter is what a filter can name at its top beside $and, $or, $not and custom_fields.
type nativeFilter struct {
	name string
	says filterField
	// relation is what it leads to, nil for a column and for what is computed.
	relation *relation
}

// nativeFilters are the columns of e, the people and records it leads to and the two computed
// conditions.
func nativeFilters(e Entity) []nativeFilter {
	natives := []nativeFilter{
		{name: e.name, says: filterField{Type: "text", Operators: textOperators, Example: matchOne("$contains", "Acme")}},
		{name: "created_at", says: moments()},
		{name: "updated_at", says: moments()},
		{name: "creation_source", says: filterField{Type: "enum", Operators: oneOperators, Values: sources, Example: matchOne("$in", []string{"web"})}},
	}
	for _, r := range e.relations {
		switch {
		case r.ofActivity():
		case r.table == usersTable:
			natives = append(natives, nativeFilter{name: r.include, says: members(), relation: &r})
		default:
			natives = append(natives, nativeFilter{name: r.include, relation: &r, says: filterField{
				Type: "relation", Entity: entityOfTable(r.table).Type, Operand: "ids of records, not conditions on their fields",
				Operators: idOperators, Example: matchOne("$in", []string{exampleID}),
			}})
		}
	}
	switch e.Type {
	case "opportunity":
		natives = append(natives, nativeFilter{name: "stale_days", says: filterField{
			Type: computedType, Operand: "whole days since anything was saved on the deal, from 1 to 3650",
			Operators: []string{"$gte"}, Example: matchOne("$gte", 30),
		}})
	case "task":
		natives = append(natives, nativeFilter{name: assignedToMe, says: filterField{
			Type: computedType, Operand: "only true: the tasks the person asking has to do",
			Operators: []string{"$eq"}, Example: matchOne("$eq", true),
		}})
	}
	return natives
}

// filterType are the operators a filter can ask of the field, if any.
func (f field) filterType() (filterType, bool) {
	of, ok := filterTypes[f.Type]
	return of, ok && !f.Encrypted
}

// filterable lists what a filter on e can name, then the custom fields with the operators of their
// types.
func filterable(e Entity, fields []field) Object {
	all := Object{}
	for _, native := range nativeFilters(e) {
		all = append(all, Pair{native.name, native.says})
	}
	custom, types := Object{}, map[string]filterType{}
	for _, f := range fields {
		of, ok := f.filterType()
		if !ok {
			continue
		}
		types[f.Type] = of
		custom = append(custom, Pair{f.Code, filterableCustom(f)})
	}
	return append(all, Pair{"types", types}, Pair{"custom_fields", custom})
}

// filterableCustom names a custom field in filterable_fields: a choice with its options.
func filterableCustom(f field) filterField {
	said := filterField{Type: f.Type, Name: f.Name}
	kind := fieldKinds[f.Type]
	if !kind.choice || len(f.Options) == 0 {
		return said
	}
	for _, o := range f.Options {
		said.Options = append(said.Options, o.Name)
	}
	operator := "$in"
	if kind.column == jsonColumn {
		operator = "$has_any"
	}
	said.Example = matchOne(operator, []string{said.Options[0]})
	return said
}
