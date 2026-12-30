package crm

import (
	"encoding/json"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	isEmpty      = "$is_empty"
	assignedToMe = "assigned_to_me"
	computedType = "computed"
	maxStaleDays = 3650
	// hostOf before a type is the `domain` asked of its values.
	hostOf = "host of "
)

// negative operators keep the records their positive twin leaves out, the empty ones among them.
var negative = map[string]bool{"$not_in": true, "$has_none": true}

func unless(negated bool, c condition) condition {
	if negated {
		return not{c}
	}
	return c
}

// comparisons are the operators of what has an order, in SQL.
var comparisons = map[string]string{"$eq": "=", "$gt": ">", "$gte": ">=", "$lt": "<", "$lte": "<="}

// test reads the operand of any operator but $is_empty.
func (p *filterReader) test(at string, of asked, operator string, operand any) (test, error) {
	if before, after, partial := wildcards(operator); partial {
		text, err := text(at, operand, maxPartLength)
		if err != nil {
			return nil, err
		}
		pattern := like{before + escapeLike(text) + after}
		if of.on.column == jsonColumn {
			return anyValue{pattern}, nil
		}
		return pattern, nil
	}
	switch of.kind {
	case "number":
		number, ok := whole(operand)
		if !ok {
			return nil, wrong(at, "deve essere un numero intero.")
		}
		return compare{comparisons[operator], number, "bigint"}, nil
	case "currency":
		number, ok := decimal(operand)
		if !ok {
			return nil, wrong(at, "deve essere un numero, con il punto per i decimali.")
		}
		return compare{comparisons[operator], number, "double precision"}, nil
	case "date", "date-time":
		return p.moment(at, of.kind, operator, operand)
	case "toggle", "checkbox":
		switch operand {
		case true, "true":
			return compare{"=", true, "boolean"}, nil
		case false, "false":
			return compare{"=", false, "boolean"}, nil
		}
		return nil, wrong(at, "deve essere true o false.")
	case "enum", "select", "radio", "toggle-buttons":
		chosen, err := choices(at, of, operator, operand)
		return among{chosen}, err
	case "multi-select", "checkbox-list":
		chosen, err := choices(at, of, operator, operand)
		return anyValue{among{chosen}}, err
	case tagsType, "email", "phone", "link", "domain", hostOf + "email", hostOf + "link":
		values, err := wrote(at, of.kind, operand)
		return anyValue{alike{spelled[of.kind], values}}, err
	}
	written, err := text(at, operand, maxTextLength)
	return compare{"=", written, "text"}, err
}

// wildcards are what a partial operator puts before and after the text it looks for.
func wildcards(operator string) (before, after string, partial bool) {
	switch operator {
	case "$contains":
		return "%", "%", true
	case "$starts_with":
		return "", "%", true
	case "$ends_with":
		return "%", "", true
	}
	return "", "", false
}

var likeEscapes = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// escapeLike makes a text stand for itself in a pattern.
func escapeLike(text string) string { return likeEscapes.Replace(text) }

func yesOrNo(at string, operand any) (bool, error) {
	yes, ok := operand.(bool)
	if !ok {
		return false, wrong(at, "deve essere true o false.")
	}
	return yes, nil
}

// storable says whether Postgres can hold the text: it refuses NUL.
func storable(text string) bool { return !strings.ContainsRune(text, 0) }

// text reads a text, blanks around it aside.
func text(at string, operand any, most int) (string, error) {
	given, ok := operand.(string)
	written := strings.TrimSpace(given)
	if !ok || written == "" || !storable(written) || utf8.RuneCountInString(written) > most {
		return "", wrong(at, "deve essere un testo non vuoto, di %d caratteri al massimo. Per i record senza valore usa $is_empty.", most)
	}
	return written, nil
}

// list reads a list of texts; of is what they are.
func list(at string, operand any, of string) ([]string, error) {
	entries, ok := operand.([]any)
	if !ok || len(entries) == 0 || len(entries) > maxListValues {
		return nil, wrong(at, "deve essere un elenco di %s, da 1 a %d.", of, maxListValues)
	}
	values := make([]string, len(entries))
	for i, entry := range entries {
		here := at + "." + strconv.Itoa(i)
		value, err := text(here, entry, maxTextLength)
		if err != nil {
			return nil, wrong(here, "deve essere un testo non vuoto, di %d caratteri al massimo: l'elenco è di %s.", maxTextLength, of)
		}
		values[i] = value
	}
	return values, nil
}

// ids reads the ids of records, or of colleagues. They are kept in lower case and taken in capitals.
func ids(at string, operand any, ofPeople bool) ([]string, error) {
	of := "id di record, 26 lettere e cifre"
	if ofPeople {
		of = "id di colleghi, come li dà who-ami-tool"
	}
	values, err := list(at, operand, of)
	if err != nil {
		return nil, err
	}
	for i, value := range values {
		if values[i] = strings.ToLower(value); !isID(values[i]) {
			// The value is not said back: what was taken for an id may be another system's.
			return nil, wrong(at, "Un valore non è valido: servono %s.", of)
		}
	}
	return values, nil
}

// choices reads the options named by id, or by name in any letter case, and answers their ids.
func choices(at string, of asked, operator string, operand any) ([]string, error) {
	options := of.options
	if of.kind == "enum" {
		options = nil
		for _, source := range sources {
			options = append(options, option{ID: source})
		}
	}
	var values []string
	one, single := operand.(string)
	switch {
	// Relaticle takes one source without its list, and no other choice.
	case single && (operator == "$eq" || of.kind == "enum"):
		values = []string{strings.TrimSpace(one)}
	case operator == "$eq":
		return nil, wrong(at, "deve essere una sola di queste scelte: %s.", names(options))
	default:
		var err error
		if values, err = list(at, operand, "scelte"); err != nil {
			return nil, err
		}
	}
	var chosen []string
	for _, value := range values {
		before := len(chosen)
		for _, o := range options {
			if o.ID == value || of.kind != "enum" && strings.EqualFold(strings.TrimSpace(o.Name), value) {
				chosen = append(chosen, o.ID)
			}
		}
		if len(chosen) == before {
			if isID(strings.ToLower(value)) {
				return nil, wrong(at, "Una scelta indicata non esiste. Ammesse: %s.", names(options))
			}
			return nil, wrong(at, "%q non è tra le scelte: %s.", short(value), names(options))
		}
	}
	return chosen, nil
}

// names lists the options as a person calls them. A source is its own name; an option of a field
// that has none is left out, its id being for no person to read.
func names(options []option) string {
	var called []string
	for _, o := range options {
		switch {
		case o.Name != "":
			called = append(called, o.Name)
		case !isID(o.ID):
			called = append(called, o.ID)
		}
	}
	if len(called) == 0 {
		return "nessuna"
	}
	return strings.Join(called, ", ")
}

// wrote reads the values looked for in a field of several, each as the field's type wants it.
func wrote(at, kind string, operand any) ([]string, error) {
	values, err := list(at, operand, "testi")
	if err != nil {
		return nil, err
	}
	for i, value := range values {
		here := at + "." + strconv.Itoa(i)
		switch kind {
		case "phone":
			number, err := phone(value)
			if err != nil {
				return nil, wrong(here, "%q %s.", short(value), err)
			}
			values[i] = number
		case "domain", "link":
			host := hostIn(value)
			if host == "" {
				return nil, wrong(here, "%q non è un indirizzo web né un dominio, come acme.com.", short(value))
			}
			if kind == "domain" {
				values[i] = host
			}
		case hostOf + "email", hostOf + "link":
			if hostIn(value) != value {
				return nil, wrong(here, "%q non è un dominio da solo, come acme.com.", short(value))
			}
		}
	}
	return values, nil
}

// hostIn cuts a web address to its host, as it is written: without the scheme, whoever signs in, the
// port and the path. What is no address leaves nothing.
func hostIn(address string) string {
	if _, after, ok := strings.Cut(address, "://"); ok {
		address = after
	}
	if end := strings.IndexAny(address, "/?#"); end >= 0 {
		address = address[:end]
	}
	address = address[strings.LastIndex(address, "@")+1:]
	address, _, _ = strings.Cut(address, ":")
	address = strings.TrimSuffix(address, ".")
	if strings.ContainsAny(address, " ,;") {
		return ""
	}
	return address
}

// writtenNumber is how JSON writes a number; a text may hold one too.
var writtenNumber = regexp.MustCompile(`^-?\d+(\.\d+)?([eE][+-]?\d+)?$`)

func decimal(operand any) (float64, bool) {
	var written string
	switch value := operand.(type) {
	case json.Number:
		written = value.String()
	case string:
		written = value
	}
	if !writtenNumber.MatchString(written) {
		return 0, false
	}
	number, err := strconv.ParseFloat(written, 64)
	return number, err == nil
}

// whole reads a number without a fraction, however it is written: 15, 15.0, "15".
func whole(operand any) (int64, bool) {
	if _, ok := decimal(operand); !ok {
		return 0, false
	}
	written, isText := operand.(string)
	if !isText {
		written = operand.(json.Number).String()
	}
	if exact, err := strconv.ParseInt(written, 10, 64); err == nil {
		return exact, true
	}
	// Written with a dot or an exponent: read as it stands, since a float64 does not hold every whole number.
	exact, ok := new(big.Rat).SetString(written)
	if !ok || !exact.IsInt() || !exact.Num().IsInt64() {
		return 0, false
	}
	return exact.Num().Int64(), true
}

// moment reads a day, which is the person's own, or a moment, which is UTC without an offset. A
// field that holds days compares days alone.
func (p *filterReader) moment(at, kind, operator string, operand any) (test, error) {
	written, _ := operand.(string)
	layouts := []string{time.DateOnly, time.RFC3339, "2006-01-02T15:04:05"}
	var read time.Time
	layout := slices.IndexFunc(layouts, func(layout string) (ok bool) {
		var err error
		read, err = time.Parse(layout, written)
		return err == nil
	})
	if layout < 0 {
		return nil, wrong(at, "deve essere una data, YYYY-MM-DD, oppure data e ora ISO 8601, come 2026-01-15T10:30:00Z.")
	}
	if kind == "date" {
		return compare{comparisons[operator], read, "date"}, nil
	}
	if layout > 0 {
		return compare{comparisons[operator], read.UTC(), "timestamp"}, nil
	}
	begins, ends := dayIn(p.zone, read)
	switch operator {
	case "$gt":
		return compare{">=", ends, "timestamp"}, nil
	case "$gte":
		return compare{">=", begins, "timestamp"}, nil
	case "$lt":
		return compare{"<", begins, "timestamp"}, nil
	case "$lte":
		return compare{"<", ends, "timestamp"}, nil
	}
	return during{begins, ends}, nil
}
