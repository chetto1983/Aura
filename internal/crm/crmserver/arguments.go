package crmserver

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/chetto1983/aura/internal/crm"
)

// arguments are a call's arguments as sent. A null is as if left out.
type arguments map[string]any

func inputError(format string, values ...any) error {
	return &crm.InputError{Text: fmt.Sprintf(format, values...)}
}

// declaredOnly refuses an argument the tool does not declare: an ignored condition answers every
// record, and the agent believes it.
func (a arguments) declaredOnly(declared []string) error {
	where := "qui"
	if slices.Contains(declared, "filter") {
		where = "qui. Inserisci le condizioni dentro filter"
	}
	return only(a, where, declared)
}

// only refuses a name that is not among the accepted ones.
func only(values map[string]any, where string, accepted []string) error {
	for _, name := range slices.Sorted(maps.Keys(values)) {
		switch {
		case slices.Contains(accepted, name):
		case len(accepted) == 0:
			return inputError("%s non è accettato %s: questo strumento non accetta argomenti.", name, where)
		default:
			return inputError("%s non è accettato %s. Accettati: %s.", name, where, strings.Join(accepted, ", "))
		}
	}
	return nil
}

// text reads a string that must be there.
func (a arguments) text(name string) (string, error) {
	switch value := a[name].(type) {
	case nil:
		return "", inputError("Il campo %s è obbligatorio.", name)
	case string:
		if value == "" {
			return "", inputError("Il campo %s è obbligatorio.", name)
		}
		return value, nil
	default:
		return "", inputError("Il campo %s deve essere una stringa.", name)
	}
}

// optional reads a string that may be left out, and is then empty.
func (a arguments) optional(name string) (string, error) {
	text, isText := a[name].(string)
	if a[name] != nil && !isText {
		return "", inputError("Il campo %s deve essere una stringa.", name)
	}
	return text, nil
}

// number reads a whole number from 1 to most, sent as a number or as text; zero means left out.
func (a arguments) number(name string, most int) (int, error) {
	var written string
	switch value := a[name].(type) {
	case nil:
		return 0, nil
	case json.Number:
		written = value.String()
	case string:
		written = value
	}
	number, err := strconv.Atoi(written)
	switch {
	case err != nil:
		return 0, inputError("Il campo %s deve essere un numero intero.", name)
	case number < 1:
		return 0, inputError("Il campo %s deve essere almeno 1.", name)
	case number > most:
		return 0, inputError("Il campo %s non può essere maggiore di %d.", name, most)
	}
	return number, nil
}

// names reads a list of strings.
func (a arguments) names(name string) ([]string, error) {
	if a[name] == nil {
		return nil, nil
	}
	list, ok := a[name].([]any)
	if !ok {
		return nil, inputError("Il campo %s deve essere un elenco di nomi.", name)
	}
	names := make([]string, len(list))
	for i, entry := range list {
		if names[i], ok = entry.(string); !ok {
			return nil, inputError("Il campo %s deve essere un elenco di nomi.", name)
		}
	}
	return names, nil
}

// filter reads the conditions; no condition, however written, is nil.
func (a arguments) filter() (map[string]any, error) {
	switch value := a["filter"].(type) {
	case nil:
		return nil, nil
	case map[string]any:
		return value, nil
	case []any:
		if len(value) == 0 {
			return nil, nil
		}
	}
	return nil, inputError("Il campo filter deve essere un oggetto di condizioni.")
}

// sort reads {field, direction}; left out, it is the zero Sort.
func (a arguments) sort() (crm.Sort, error) {
	if a["sort"] == nil {
		return crm.Sort{}, nil
	}
	asked, ok := a["sort"].(map[string]any)
	if !ok {
		return crm.Sort{}, inputError("Il campo sort deve essere un oggetto con field e direction.")
	}
	if err := only(asked, "in sort", []string{"direction", "field"}); err != nil {
		return crm.Sort{}, err
	}
	field, ok := asked["field"].(string)
	if !ok || field == "" {
		return crm.Sort{}, inputError("In sort manca field, il nome del campo per cui ordinare.")
	}
	switch asked["direction"] {
	case nil, "asc":
		return crm.Sort{Field: field}, nil
	case "desc":
		return crm.Sort{Field: field, Desc: true}, nil
	}
	return crm.Sort{}, inputError("sort.direction deve essere asc o desc.")
}

// listQuery reads the arguments of a list tool.
func (a arguments) listQuery() (query crm.ListQuery, err error) {
	if query.Filter, err = a.filter(); err != nil {
		return query, err
	}
	if query.Sort, err = a.sort(); err != nil {
		return query, err
	}
	if query.Include, err = a.names("include"); err != nil {
		return query, err
	}
	if query.PerPage, err = a.number("per_page", crm.MaxPerPage); err != nil {
		return query, err
	}
	query.Page, err = a.number("page", crm.MaxPage)
	return query, err
}
