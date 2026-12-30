package crm

// What the settings ask to be changed, read from its JSON. What is wrong with it is kept and said when it
// is saved, after who asks has been checked.

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/text/currency"
)

const (
	fieldNameLimit   = 50
	fieldsPerEntity  = 50
	optionsPerField  = 50
	descriptionLimit = 500
	currencyDecimals = 2
	currencyDisplay  = "symbol"
)

// The types a new field may have. A record field needs the kind it links to, which no caller sends.
var creatableTypes = []string{
	"text", "textarea", richType, "number", "currency", "date", "date-time", "toggle", "checkbox", "color-picker",
	"email", "phone", "link", tagsType, "select", "radio", "toggle-buttons", "multi-select", "checkbox-list",
}

// optionColors are the colours an option may have (web/src/crm/optionColors.ts).
var optionColors = []string{
	"#ff5454", "#f87614", "#f5a300", "#aabf29", "#05d17e", "#02b9eb",
	"#266df0", "#db4beb", "#9b69ff", "#fa4b94", "#cfb701", "#a2a4a7",
}

// settableCurrencies are those the settings offer, and those some territory paid in once, which Relaticle
// took too (SUR). ParseISO alone does not know the newest ones offered (MRU) and takes XXX.
var settableCurrencies = sync.OnceValue(func() map[string]bool {
	codes := map[string]bool{}
	for line := range strings.Lines(currencyTable) {
		code, _, _ := strings.Cut(line, "\t")
		codes[code] = true
	}
	for past := currency.Query(currency.Historical); past.Next(); {
		codes[past.Unit().String()] = true
	}
	return codes
})

// NewField is a field to add.
type NewField struct {
	name, kind string
	options    []string
	wrong      refusals
}

// ParseNewField reads a field to add: its name, its type and, for a choice, its options.
func ParseNewField(raw map[string]any) NewField {
	var f NewField
	f.name = fieldName(&f.wrong, raw["name"])
	switch kind := raw["type"].(type) {
	case nil:
		f.wrong.add("type", "Tipo", "è obbligatorio.")
	case string:
		f.kind = kind
	default:
		f.kind = fmt.Sprint(kind)
	}
	switch {
	case f.kind == "" && raw["type"] != nil:
		f.wrong.add("type", "Tipo", "è obbligatorio.")
	case f.kind == "record":
		f.wrong.add("type", "Tipo", "i campi che rimandano a un altro record non si possono creare da qui.")
	case f.kind != "" && !slices.Contains(creatableTypes, f.kind):
		f.wrong.add("type", "Tipo", "%q non si può creare. Ammessi: %s.", short(f.kind), strings.Join(creatableTypes, ", "))
	}
	f.readOptions(raw["options"])
	return f
}

func fieldName(wrong *refusals, sent any) string {
	text, isText := sent.(string)
	name := strings.TrimSpace(text)
	switch {
	case sent != nil && !isText:
		wrong.add("name", "Nome", "deve essere un testo.")
	case name == "":
		wrong.add("name", "Nome", "è obbligatorio.")
	case utf8.RuneCountInString(name) > fieldNameLimit:
		wrong.add("name", "Nome", "non può superare %d caratteri.", fieldNameLimit)
	case !storable(name):
		wrong.add("name", "Nome", "%s.", errNotStorable)
	}
	return name
}

func (f *NewField) readOptions(sent any) {
	list, isList := sent.([]any)
	if sent != nil && !isList {
		f.wrong.add("options", "Opzioni", "serve un elenco di nomi.")
		return
	}
	if !fieldKinds[f.kind].choice {
		if len(list) > 0 {
			f.wrong.add("options", "Opzioni", "un campo di tipo %q non ha opzioni.", short(f.kind))
		}
		return
	}
	switch {
	case len(list) == 0:
		f.wrong.add("options", "Opzioni", "serve almeno una scelta.")
	case len(list) > optionsPerField:
		f.wrong.add("options", "Opzioni", "al massimo %d per campo.", optionsPerField)
	default:
		for _, entry := range list {
			// A number among the choices is the text of it.
			name, isText := scalarText(entry)
			if !isText {
				name = ""
			}
			f.options = append(f.options, optionName(&f.wrong, name, ""))
		}
		distinctNames(&f.wrong, f.options)
	}
}

// optionCalled is how a refusal speaks of an option: by the name it was read with, or the one it is given.
func optionCalled(was, name string) string {
	if called := cmp.Or(strings.TrimSpace(was), strings.TrimSpace(name)); called != "" {
		return fmt.Sprintf("%q", short(called))
	}
	return "un'opzione"
}

// optionName is an option's name as it is kept; was is the one it has, empty for a new one.
func optionName(wrong *refusals, name, was string) string {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		wrong.add("options.name", "Opzioni", "il nome di %s non può essere vuoto.", optionCalled(was, name))
	case utf8.RuneCountInString(name) > nameLimit:
		wrong.add("options.name", "Opzioni", "il nome di %s non può superare %d caratteri.", optionCalled(was, name), nameLimit)
	case !storable(name):
		wrong.add("options.name", "Opzioni", "il nome di %s %s.", optionCalled(was, name), errNotStorable)
	}
	return name
}

func distinctNames(wrong *refusals, names []string) {
	seen := map[string]bool{}
	for _, name := range names {
		if seen[folded(name)] && name != "" {
			wrong.add("options.twice", "Opzioni", "due opzioni si chiamano %q.", short(name))
		}
		seen[folded(name)] = true
	}
}

// FieldChange is what to change of a field; a nil one stays as it is.
type FieldChange struct {
	name     *string
	active   *bool
	currency *string
	wrong    refusals
}

// ParseFieldChange reads a change of a field's name, visibility or currency. Anything else is not read.
func ParseFieldChange(raw map[string]any) FieldChange {
	var f FieldChange
	name, renames := raw["name"]
	active, hides := raw["active"]
	code, recurrencies := raw["currency"]
	if !renames && !hides && !recurrencies {
		f.wrong.add("name", "Modifica", "indica almeno uno tra nome, visibilità e valuta.")
	}
	if renames {
		value := fieldName(&f.wrong, name)
		f.name = &value
	}
	if hides {
		shown, isSwitch := active.(bool)
		if !isSwitch {
			f.wrong.add("active", "Visibile", "%s.", errNotSwitch)
		}
		f.active = &shown
	}
	if recurrencies {
		value, _ := code.(string)
		if !settableCurrencies()[value] {
			f.wrong.add("currency", "Valuta", "serve il codice di una valuta, come EUR o USD.")
		}
		f.currency = &value
	}
	return f
}

// OptionsChange is a choice field's whole new list of options.
type OptionsChange struct {
	options []optionWanted
	// removed are the ids left out, as whoever asks read them; replacements where the records of one go,
	// an empty text for nowhere.
	removed      []string
	replacements map[string]string
	wrong        refusals
}

// optionWanted is one option of the new list. A new one has no id; a nil colour or description stays.
type optionWanted struct {
	id, name, was string
	color         *string
	description   *string
}

// ParseOptionsChange reads {options, removed, replacements}.
func ParseOptionsChange(raw map[string]any) OptionsChange {
	s := OptionsChange{replacements: map[string]string{}}
	list, isList := raw["options"].([]any)
	switch {
	case !isList || len(list) == 0:
		s.wrong.add("options", "Opzioni", "indica almeno un'opzione.")
	case len(list) > optionsPerField:
		s.wrong.add("options", "Opzioni", "al massimo %d per campo.", optionsPerField)
	default:
		var names, ids []string
		for _, entry := range list {
			one := s.readOption(entry)
			if one.id != "" && slices.Contains(ids, one.id) {
				s.wrong.add("options.id", "Opzioni", "un'opzione compare due volte.")
			}
			s.options, names, ids = append(s.options, one), append(names, one.name), append(ids, one.id)
		}
		distinctNames(&s.wrong, names)
	}
	s.readRemoved(raw)
	return s
}

func (s *OptionsChange) readOption(entry any) optionWanted {
	var one optionWanted
	sent, isObject := entry.(map[string]any)
	if !isObject || only(sent, "id", "name", "was", "color", "description") != "" {
		s.wrong.add("options.shape", "Opzioni", "ognuna è un oggetto con id, name, was, color e description.")
		return one
	}
	name, isText := sent["name"].(string)
	was, told := sent["was"].(string)
	if !isText && sent["name"] != nil {
		s.wrong.add("options.name", "Opzioni", "il nome di %s deve essere un testo.", optionCalled(was, ""))
	}
	one.name = optionName(&s.wrong, name, was)
	called := optionCalled(was, name)
	if id, there := sent["id"]; there {
		one.id, _ = id.(string)
		if one.id == "" || !told {
			s.wrong.add("options.was", "Opzioni", "%s c'è già: va indicata con il suo id e il nome letto.", called)
		}
		one.was = was
	}
	if color, there := sent["color"]; there && color != nil && color != "" {
		value, _ := color.(string)
		if !slices.Contains(optionColors, value) {
			s.wrong.add("options.color", "Opzioni", "il colore di %s è uno di quelli della tavolozza.", called)
		}
		one.color = &value
	}
	if description, there := sent["description"]; there {
		value, isText := description.(string)
		value = strings.TrimSpace(value)
		switch {
		case !isText && description != nil:
			s.wrong.add("options.description", "Opzioni", "la descrizione di %s deve essere un testo.", called)
		case utf8.RuneCountInString(value) > descriptionLimit:
			s.wrong.add("options.description", "Opzioni", "la descrizione di %s può avere al massimo %d caratteri.", called, descriptionLimit)
		case !storable(value):
			s.wrong.add("options.description", "Opzioni", "la descrizione di %s %s.", called, errNotStorable)
		}
		one.description = &value
	}
	return one
}

// only says a name of the object that is not among the accepted ones, empty when there is none.
func only(object map[string]any, accepted ...string) string {
	for name := range object {
		if !slices.Contains(accepted, name) {
			return name
		}
	}
	return ""
}

func (s *OptionsChange) readRemoved(raw map[string]any) {
	removed, isList := raw["removed"].([]any)
	if !isList {
		s.wrong.add("removed", "Opzioni", "serve l'elenco delle opzioni tolte, anche vuoto.")
		return
	}
	for _, entry := range removed {
		id, isText := entry.(string)
		if !isText {
			s.wrong.add("removed", "Opzioni", "serve l'elenco delle opzioni tolte, anche vuoto.")
			return
		}
		if !slices.Contains(s.removed, id) {
			s.removed = append(s.removed, id)
		}
	}
	// PHP writes an object with nothing in it as [].
	if list, isList := raw["replacements"].([]any); raw["replacements"] == nil || isList && len(list) == 0 {
		return
	}
	replacements, isObject := raw["replacements"].(map[string]any)
	if !isObject {
		s.wrong.add("replacements", "Sostituzioni", "serve un oggetto, per ogni opzione tolta quella che ne prende i record.")
		return
	}
	for from, to := range replacements {
		id, isText := to.(string)
		if !isText && to != nil {
			s.wrong.add("replacements", "Sostituzioni", "serve un oggetto, per ogni opzione tolta quella che ne prende i record.")
		}
		s.replacements[from] = id
	}
}

// currencySettings is what a currency field keeps of its currency.
func currencySettings(code string, kept json.RawMessage) map[string]any {
	additional := map[string]any{}
	// What holds nothing is a list, which is left behind.
	_ = json.Unmarshal(kept, &additional)
	if additional["decimal_places"] == nil {
		additional["decimal_places"], additional["display_type"] = currencyDecimals, currencyDisplay
	}
	additional["currency_code"] = code
	return additional
}
