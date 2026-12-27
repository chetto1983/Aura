package crm

// What the schema says can be filtered. The list tools apply it from the plan's next task on.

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

func byHost() map[string]filterType {
	return map[string]filterType{"domain": {
		Operators: []string{"$in", "$not_in"}, Matches: "the host of each value",
		Example: matchOne("domain", matchOne("$in", []string{"acme.com"})),
	}}
}

// filterTypes are the operators of each type of custom field a filter can ask.
var filterTypes = map[string]filterType{
	"text":     {Operators: textOperators, Example: matchOne("$contains", "Acme renewal")},
	"number":   {Operators: orderOperators, Example: matchOne("$gte", 42)},
	"currency": {Operators: orderOperators, Example: matchOne("$gte", 15000)},
	"date":     {Operators: orderOperators, Example: matchOne("$gte", "2026-09-10")},
	"date-time": {Operators: orderOperators, Matching: "a date without a time, such as 2026-10-01, as that whole day",
		Example: matchOne("$gte", "2025-01-15T10:30:00Z")},
	"toggle":         {Operators: switchOperators, Example: matchOne("$eq", true)},
	"checkbox":       {Operators: switchOperators, Example: matchOne("$eq", true)},
	"select":         {Operators: oneOperators},
	"radio":          {Operators: oneOperators},
	"toggle-buttons": {Operators: oneOperators},
	"multi-select":   {Operators: manyOperators},
	"checkbox-list":  {Operators: manyOperators},
	"tags-input": {Operators: manyOperators, Matching: "the exact stored value",
		Example: matchOne("$has_any", []string{"priority", "customer"})},
	"email": {Operators: listOperators, Matching: "in any letter case", Partial: "the address as stored",
		SubFields: byHost(), Example: matchOne("$has_any", []string{"user@example.com"})},
	"phone": {Operators: listOperators, Matching: "in any format, and the operand needs a country code such as +1 415 555 0100",
		Partial: "the stored number, such as +14155550100, with an extension as ;ext=12 and no spaces",
		Example: matchOne("$has_any", []string{"+1234567890"})},
	"link": {Operators: listOperators, Matching: "in any letter case, with or without the scheme",
		Partial:   "the link as it was saved, which keeps a scheme only when one was typed",
		SubFields: byHost(), Example: matchOne("$has_any", []string{"https://example.com"})},
	"domain": {Operators: listOperators, Matching: "as a bare host or a full URL, with or without www",
		Partial: "the bare host, without a scheme or www", Example: matchOne("$has_any", []string{"example.com"})},
}

func members() filterField {
	return filterField{
		Type: "members", Operand: "$in, $not_in or $is_empty on workspace member ids only, with no nested conditions",
		Operators: idOperators, Example: matchOne("$in", []string{exampleID}),
	}
}

func moments() filterField {
	return filterField{Type: "date-time", Operators: orderOperators, Example: matchOne("$gte", "2026-01-01")}
}

// filterable lists what a filter on e can name: its own columns, the people and records it leads to,
// the two computed conditions, then the custom fields with the operators of their types.
func filterable(e Entity, fields []field) Object {
	all := Object{
		{e.name, filterField{Type: "text", Operators: textOperators, Example: matchOne("$contains", "Acme")}},
		{"created_at", moments()},
		{"updated_at", moments()},
		{"creation_source", filterField{Type: "enum", Operators: oneOperators, Values: sources, Example: matchOne("$in", []string{"web"})}},
	}
	for _, r := range e.relations {
		switch {
		case r.ofActivity():
		case r.table == usersTable:
			all = append(all, Pair{r.include, members()})
		default:
			all = append(all, Pair{r.include, filterField{
				Type: "relation", Entity: entityOfTable(r.table).Type, Operand: "$in, $not_in or $is_empty on record ids",
				Operators: idOperators, Example: matchOne("$in", []string{exampleID}),
			}})
		}
	}
	switch e.Type {
	case "opportunity":
		all = append(all, Pair{"stale_days", filterField{
			Type: "computed", Operand: "$gte with whole days without activity, from 1 to 3650",
			Operators: []string{"$gte"}, Example: matchOne("$gte", 30),
		}})
	case "task":
		all = append(all, Pair{"assigned_to_me", filterField{
			Type: "computed", Operand: "$eq with true, to list the tasks assigned to you",
			Operators: []string{"$eq"}, Example: matchOne("$eq", true),
		}})
	}
	custom, types := Object{}, map[string]filterType{}
	for _, f := range fields {
		of, ok := filterTypes[f.Type]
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
