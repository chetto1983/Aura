package crm

// What a value sent for a custom field is kept as. The recorded scenarios are the measure
// (testdata/relaticle/scenarios), but for what the rulings changed.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"net/mail"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chetto1983/aura/internal/crm/crmdb/sqlc"
)

const (
	emailLimit   = 254
	addressLimit = 2048
	// amountLimit is the largest amount taken. Below it too a floating-point number does not keep the
	// cents of every amount, and one it would change is refused.
	amountLimit = 1e15
	// mostEntries is how many values a call may list in one place: each is compared with the others.
	mostEntries = 1000
	// mostNumbers is how many phones or links a field holds: a person at work has an office number and a mobile.
	mostNumbers = 5
)

// Each is said after the field's label, as the end of a sentence.
var (
	errNotStorable = errors.New("contiene un carattere che non si può salvare")
	errNotText     = errors.New("deve essere un testo")
	errNotColour   = errors.New("deve essere un colore, come #0A80EA")
	errNotWhole    = errors.New("deve essere un numero intero, senza separatori, come 1500")
	errNotAmount   = errors.New("deve essere un importo con il punto e due decimali al massimo, come 1234.50")
	errNotDay      = errors.New("deve essere un giorno che esiste, come 2026-12-31")
	errNotMoment   = errors.New("deve essere un giorno, come 2026-12-31, o un momento, come 2026-12-31T10:30:00+01:00") //nolint:misspell // Italian.
	errAmountLost  = errors.New("è un importo troppo grande per essere salvato al centesimo")
	errNotSwitch   = errors.New("deve essere true o false")
	errNotOne      = errors.New("prende una scelta sola: il suo nome o il suo id")
	errNotList     = errors.New("deve essere un elenco, come [\"uno\", \"due\"]")
	errTooMany     = fmt.Errorf("sono troppi valori in una volta: al massimo %d", mostEntries)
	errNotTexts    = errors.New("deve essere un elenco di soli testi")
	errEncryptedIn = errors.New("è cifrato e da qui non si può scrivere")
	errUnknownKind = errors.New("è di un tipo che da qui non si può scrivere")
)

// value is what one custom field of a record is to hold: the column of its type, or none.
type value struct {
	field field
	kept  sqlc.RecordValuesRow
}

// values reads the custom fields of a write, one value for each field in use, and refuses each that
// cannot be kept. Without custom_fields there are none. held is the record being changed.
func (w Write) values(e Entity, fields []field, held holding, wrong *refusals) []value {
	if w.Custom == nil {
		return nil
	}
	unknown := []string{}
	for code := range w.Custom {
		if !slices.ContainsFunc(fields, func(f field) bool { return f.Code == code }) {
			unknown = append(unknown, short(code))
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		codes := make([]string, len(fields))
		for i, f := range fields {
			codes[i] = f.Code
		}
		wrong.add(customFieldsArgument, customFieldsArgument, "%s non esiste qui. Campi: %s.", strings.Join(unknown, ", "), strings.Join(codes, ", "))
	}
	values := make([]value, len(fields))
	for i, f := range fields {
		values[i].field = f
		raw, named := w.Custom[f.Code]
		if !named {
			if w.isMatchedOn(f) {
				values[i] = w.joined(values[i], held.value(f))
			}
			continue
		}
		var kept sqlc.RecordValuesRow
		var err error
		if text, converted := w.formatted[f.Code]; converted {
			kept.TextValue.String, err = text.toKeep(held.value(f).kept.TextValue.String)
			kept.TextValue.Valid = err == nil
		} else {
			kept, err = f.keep(raw, e.Type == "task", len(held.value(f).list()))
		}
		if err != nil {
			wrong.add(customFieldsArgument+"."+f.Code, f.Name, "%s.", err)
			continue
		}
		values[i].kept = kept
		values[i] = w.joined(values[i], held.value(f))
	}
	return values
}

func (w Write) isMatchedOn(f field) bool { return f.ID == w.matched.field.ID }

// joined is what a list becomes in an upsert: what the record had and then what is sent, when the write
// merges, and always the value the record was matched on. Nobody loses an address to a file that lacks it.
func (w Write) joined(sent, had value) value {
	if fieldKinds[sent.field.Type].column != jsonColumn {
		return sent
	}
	list := sent.list()
	if w.merges {
		list = united(had.list(), list)
	}
	if w.isMatchedOn(sent.field) {
		list = united(list, []string{w.matched.value})
	}
	if slices.Equal(list, sent.list()) {
		return sent
	}
	sent.kept.JsonValue, _ = json.Marshal(list) // a list of texts has a JSON
	return sent
}

// united is a list with those of the others that it lacks, letters aside.
func united(list, others []string) []string {
	list = slices.Clone(list)
	for _, other := range others {
		if !slices.ContainsFunc(list, func(one string) bool { return folded(one) == folded(other) }) {
			list = append(list, other)
		}
	}
	return list
}

// keep turns what was sent into the column of the field's type. Nothing sent is nothing kept, and so is
// an empty text but where a text is kept. had is how many values the record holds in the field.
func (f field) keep(raw json.RawMessage, checklists bool, had int) (kept sqlc.RecordValuesRow, err error) {
	sent := opened(raw)
	column := fieldKinds[f.Type].column
	switch {
	case column == "":
		return kept, errUnknownKind
	case f.Encrypted:
		return kept, errEncryptedIn
	case sent == nil, sent == "" && column != textColumn:
		return kept, nil
	}
	switch column {
	case textColumn:
		kept.TextValue.String, err = f.text(sent, checklists)
		kept.TextValue.Valid = err == nil
	case stringColumn:
		kept.StringValue.String, err = f.choose(sent)
		kept.StringValue.Valid = err == nil
	case booleanColumn:
		kept.BooleanValue.Bool, err = yes(sent)
		kept.BooleanValue.Valid = err == nil
	case integerColumn:
		kept.IntegerValue.Int64, err = wholeNumber(sent)
		kept.IntegerValue.Valid = err == nil
	case floatColumn:
		kept.FloatValue.Float64, err = amount(sent)
		kept.FloatValue.Valid = err == nil
	case dateColumn:
		day, _, ok := writtenMoment(sent)
		if !ok {
			return kept, errNotDay
		}
		kept.DateValue = pgtype.Date{Time: day, Valid: true}
	case datetimeColumn:
		_, at, ok := writtenMoment(sent)
		if !ok {
			return kept, errNotMoment
		}
		kept.DatetimeValue = pgtype.Timestamp{Time: at, Valid: true}
	case jsonColumn:
		var list []string
		if list, err = f.several(sent, had); err == nil {
			kept.JsonValue, err = json.Marshal(list)
		}
	}
	return kept, err
}

var colour = regexp.MustCompile(`^#(?:[0-9A-Fa-f]{3}|[0-9A-Fa-f]{6})$`)

// scalarText is a value as a text: a number or a yes is the text of it.
func scalarText(sent any) (string, bool) {
	switch sent := sent.(type) {
	case string:
		return sent, true
	case json.Number:
		return sent.String(), true
	case bool:
		return map[bool]string{true: "1", false: "0"}[sent], true
	}
	return "", false
}

// text keeps a text as it was written.
func (f field) text(sent any, checklists bool) (string, error) {
	text, isText := scalarText(sent)
	switch {
	case !isText:
		return "", errNotText
	case !storable(text):
		return "", errNotStorable
	case f.Type == "color-picker" && text != "" && !colour.MatchString(text):
		return "", errNotColour
	case f.Type == richType:
		return storedRichText(text, checklists)
	}
	return text, nil
}

func yes(sent any) (bool, error) {
	switch sent {
	case true, "1", json.Number("1"):
		return true, nil
	case false, "0", json.Number("0"):
		return false, nil
	}
	return false, errNotSwitch
}

func wholeNumber(sent any) (int64, error) {
	if text, isText := sent.(string); isText {
		number, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
		if err != nil {
			return 0, errNotWhole
		}
		return number, nil
	}
	number, ok := whole(sent)
	if !ok {
		return 0, errNotWhole
	}
	return number, nil
}

var writtenAmount = regexp.MustCompile(`^[+-]?\d+(?:\.\d{1,2})?$`)

// amount reads a number of two decimals at most. More are refused and not rounded: "1.500" is meant as
// fifteen hundred. What is kept, written with its two decimals, is what was asked, or nothing is.
func amount(sent any) (float64, error) {
	written, isText := sent.(string)
	written = strings.TrimSpace(written)
	if number, isNumber := sent.(json.Number); isNumber {
		written = number.String()
	} else if !isText || !writtenAmount.MatchString(written) {
		return 0, errNotAmount
	}
	read, err := strconv.ParseFloat(written, 64)
	asked, exact := new(big.Rat).SetString(written)
	if err != nil || !exact || !new(big.Rat).Mul(asked, big.NewRat(100, 1)).IsInt() {
		return 0, errNotAmount
	}
	if math.Abs(read) > amountLimit {
		return 0, errNotAmount
	}
	kept, _ := new(big.Rat).SetString(strconv.FormatFloat(read, 'f', 2, 64))
	if asked.Cmp(kept) != 0 {
		return 0, errAmountLost
	}
	return read + 0, nil // minus zero becomes zero
}

// plainNumber writes a number whole, without an exponent.
func plainNumber(number float64) string { return strconv.FormatFloat(number, 'f', -1, 64) }

var momentParts = regexp.MustCompile(`^(\d{4}-\d\d-\d\d)(?:[T ](\d\d):(\d\d)(?::(\d\d)(?:\.\d+)?)?(?:Z|([+-])(\d\d):(\d\d))?)?$`)

// writtenMoment reads a day, or a day and a time, and answers the day as it is written and the moment in
// UTC. A day alone begins at midnight UTC for everybody: it is how the cockpit writes a due date, and
// reads it back. A time without an offset is UTC. Parts of a second are dropped.
func writtenMoment(sent any) (day, at time.Time, ok bool) {
	text, _ := sent.(string)
	parts := momentParts.FindStringSubmatch(text)
	if parts == nil {
		return day, at, false
	}
	day, err := time.Parse(time.DateOnly, parts[1])
	if err != nil {
		return day, at, false
	}
	number := func(i int) int {
		n, _ := strconv.Atoi(parts[i]) // two digits, or none
		return n
	}
	hour, minute, second := number(2), number(3), number(4)
	// 24:00 is the midnight the day ends with.
	if minute > 59 || second > 59 || number(6) > 23 || number(7) > 59 || hour > 23 && (hour > 24 || minute+second > 0) {
		return day, at, false
	}
	offset := time.Duration(number(6))*time.Hour + time.Duration(number(7))*time.Minute
	if parts[5] == "-" {
		offset = -offset
	}
	at = time.Date(day.Year(), day.Month(), day.Day(), hour, minute, second, 0, time.UTC).Add(-offset)
	return day, at, day.Year() > 0 && at.Year() > 0 && at.Year() <= 9999
}

// choose finds the option named by its id, or by its name in any letters.
func (f field) choose(sent any) (string, error) {
	var named string
	switch sent := sent.(type) {
	case string:
		named = strings.TrimSpace(sent)
	case json.Number:
		named = sent.String()
	default:
		return "", errNotOne
	}
	if found := f.called(named); named != "" && found.ID != "" {
		return found.ID, nil
	}
	if isID(strings.ToLower(named)) {
		// An id is for no person to read.
		return "", fmt.Errorf("la scelta indicata non esiste. Ammesse: %s", names(f.Options))
	}
	return "", fmt.Errorf("%q non è tra le scelte: %s", short(named), names(f.Options))
}

// called is the option of that id or name, one written the same way before one in other letters; the
// zero option is none.
func (f field) called(named string) option {
	var alike option
	for _, o := range f.Options {
		switch {
		case o.ID == named || o.Name == named:
			return o
		case alike.ID == "" && folded(o.Name) == folded(named):
			alike = o
		}
	}
	return alike
}

// folded is a text as it is compared with another written in other letters.
func folded(text string) string { return strings.ToLower(strings.TrimSpace(text)) }

// several reads a list, each entry as the field's type keeps it and once. The empty ones are dropped. A
// list that is longer than the limit already, as a merge leaves one, may be saved again if it does not grow.
func (f field) several(sent any, had int) ([]string, error) {
	entries, isList := entriesOf(sent)
	if !isList {
		return nil, errNotList
	}
	if len(entries) > mostEntries {
		return nil, errTooMany
	}
	list := []string{}
	for _, entry := range entries {
		kept, err := f.entry(entry)
		if err != nil {
			return nil, err
		}
		anyLetters := f.Type == tagsType || f.Type == "email"
		again := func(one string) bool { return one == kept || anyLetters && folded(one) == folded(kept) }
		if kept != "" && !slices.ContainsFunc(list, again) {
			list = append(list, kept)
		}
	}
	if most := f.limit(); most > 0 && len(list) > max(most, had) {
		most, word := max(most, had), "valori"
		if most == 1 {
			word = "valore"
		}
		return nil, fmt.Errorf("prende al massimo %d %s, non %d", most, word, len(list))
	}
	return list, nil
}

// limit is how many values the field holds, zero for as many as one likes. The settings of a choice and
// of tags say one, and mean nothing; a phone and a link take more than theirs say.
func (f field) limit() int {
	switch {
	case f.Type == tagsType || fieldKinds[f.Type].choice:
		return 0
	case f.Type == "phone" || f.Type == "link":
		return mostNumbers
	case f.Several:
		return max(f.Most, 1)
	}
	return 1
}

func (f field) entry(sent any) (string, error) {
	_, isNumber := sent.(json.Number)
	text, isText := sent.(string)
	if fieldKinds[f.Type].choice && (isText || isNumber) {
		return f.choose(sent)
	}
	switch {
	case !isText:
		return "", errNotTexts
	case !storable(text):
		return "", errNotStorable
	case text == "":
		return "", nil
	}
	switch f.Type {
	case tagsType:
		tag := strings.TrimSpace(text)
		if utf8.RuneCountInString(tag) > nameLimit {
			return "", fmt.Errorf("un'etichetta non può superare %d caratteri", nameLimit)
		}
		if known := f.called(tag); known.Name != "" {
			return known.Name, nil
		}
		return tag, nil
	case "email":
		// A mark nobody sees, as a copied address may carry, would make two addresses of one.
		text = strings.Map(seen, text)
		// ParseAddress also takes a name before the address, and answers the address alone.
		read, err := mail.ParseAddress(text)
		if err != nil || read.Address != text || utf8.RuneCountInString(text) > emailLimit {
			return "", fmt.Errorf("%q non è un indirizzo email, come anna@acme.com", short(text))
		}
		return text, nil
	case "phone":
		number, err := storedPhone(text)
		if err != nil {
			return "", fmt.Errorf("%q %w", short(text), err)
		}
		return number, nil
	case "link":
		if link := storedLink(text); link != "" {
			return link, nil
		}
		return "", fmt.Errorf("%q non è un indirizzo web, come https://acme.com/chi-siamo", short(text))
	case "domain":
		if domain := storedDomain(text); domain != "" {
			return domain, nil
		}
		return "", fmt.Errorf("%q non è un dominio, come acme.com", short(text))
	}
	return "", errUnknownKind
}

// webAddress is a link with or without http(s), its host and what follows it: no port and nobody signing
// in, and a host of plain letters whose last part is no number.
var webAddress = regexp.MustCompile(`(?i)^(https?://)?((?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9])((?:[/?#]\S*)?)$`)

func webParts(text string) (scheme, host, rest string) {
	parts := webAddress.FindStringSubmatch(text)
	if parts == nil || utf8.RuneCountInString(text) > addressLimit {
		return "", "", ""
	}
	return strings.ToLower(parts[1]), strings.ToLower(parts[2]), parts[3]
}

// storedLink is a link as it is kept, empty when it is none: the host in small letters, no slash at the
// end.
func storedLink(text string) string {
	scheme, host, rest := webParts(text)
	return scheme + host + strings.TrimRight(rest, "/")
}

// storedDomain is the host of a domain or of a web address, without www.
func storedDomain(text string) string {
	_, host, _ := webParts(text)
	if bare, ok := strings.CutPrefix(host, "www."); ok && strings.Contains(bare, ".") {
		return bare
	}
	return host
}

// empty tells a value that says nothing, which the history of a new record leaves out.
func (v value) empty() bool {
	k := v.kept
	return k.StringValue.String == "" && k.TextValue.String == "" && !k.BooleanValue.Valid && !k.IntegerValue.Valid &&
		!k.FloatValue.Valid && !k.DateValue.Valid && !k.DatetimeValue.Valid && len(v.list()) == 0
}

// list are the values of a field that holds several, as they are read.
func (v value) list() []string {
	list, _ := listed(v.kept.JsonValue) // what cannot be read is no value to compare or to write again
	return list
}
