package crm

// What the history's rows hold, turned into what a person reads.

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/text/width"
)

// loggedChange is a custom field or a link as a row of the history holds it.
type loggedChange struct {
	Code  string      `json:"code"`
	Label string      `json:"label"`
	Type  string      `json:"type"`
	Old   loggedValue `json:"old"`
	New   loggedValue `json:"new"`
}

type loggedValue struct {
	Value json.RawMessage `json:"value"`
	Label any             `json:"label"`
}

// noValue is the label of a value that is not there.
const noValue = "—"

// switchWords are how a yes or no is kept, and how people read it.
var switchWords = map[string]string{"Yes": "Sì", "No": "No"}

func (c loggedChange) read() Change {
	return Change{Field: c.Label, Old: c.said(c.Old), New: c.said(c.New)}
}

func (c loggedChange) said(v loggedValue) *string {
	text, ok := v.Label.(string)
	if !ok || text == noValue && (len(v.Value) == 0 || string(v.Value) == "null") {
		return nil
	}
	switch c.Type {
	case richType:
		text = plainText(text)
	case "toggle", "checkbox":
		if word, ok := switchWords[text]; ok {
			text = word
		}
	}
	if fieldKinds[c.Type].choice {
		text = withoutGoneIDs(text)
	}
	// A text of blanks or tags alone, or a list with nothing in it: the page says "vuoto" for no value.
	if text = shortened(strings.Join(strings.Fields(text), " ")); text == "" {
		return nil
	}
	return &text
}

// withoutGoneIDs names the choices the history holds as ids: a save that found an option already
// deleted wrote its id where the name goes, among the other names of a field of several.
func withoutGoneIDs(label string) string {
	chosen := strings.Split(label, ", ")
	for i, one := range chosen {
		if isID(one) {
			chosen[i] = goneOption
		}
	}
	return strings.Join(chosen, ", ")
}

// columnChanges are the changes to the record's own columns, by name: new in `attributes`, old in
// `old`.
func (s *Store) columnChanges(id string, raw any) []Change {
	var logged struct{ Attributes, Old map[string]any }
	s.readLogged(id, raw, &logged)
	names := maps.Clone(logged.Old)
	if names == nil {
		names = map[string]any{}
	}
	maps.Copy(names, logged.Attributes)
	var changes []Change
	for _, name := range slices.Sorted(maps.Keys(names)) {
		changes = append(changes, Change{Field: headline(name), Old: columnValue(logged.Old[name]), New: columnValue(logged.Attributes[name])})
	}
	return changes
}

// readLogged reads a JSON column of a row, which the query answers already opened. In a shape we do
// not know it says nothing: one row must not take the whole history down.
func (s *Store) readLogged(id string, opened, into any) {
	// A list with nothing in it is how PHP writes an empty object.
	if list, ok := opened.([]any); opened == nil || ok && len(list) == 0 {
		return
	}
	raw, err := json.Marshal(opened)
	if err == nil {
		err = json.Unmarshal(raw, into)
	}
	if err != nil {
		s.leftOut(id, err)
	}
}

// headline is a column's name as a title: `account_owner_id` is "Account Owner Id".
func headline(name string) string {
	words := strings.Fields(strings.ReplaceAll(name, "_", " "))
	for i, word := range words {
		letters := []rune(word)
		letters[0] = unicode.ToUpper(letters[0])
		words[i] = string(letters)
	}
	return strings.Join(words, " ")
}

func columnValue(value any) *string {
	if value == nil {
		return nil
	}
	text, ok := value.(string)
	if !ok {
		written, err := json.Marshal(value)
		if err != nil {
			return nil
		}
		text = string(written)
	}
	text = shortened(text)
	return &text
}

// inline are the elements that do not part the words around them.
var inline = map[string]bool{
	"a": true, "abbr": true, "b": true, "code": true, "del": true, "em": true, "i": true, "mark": true,
	"s": true, "small": true, "span": true, "strong": true, "sub": true, "sup": true, "u": true,
}

// plainText is formatted text as words: a space where a block ends, and each item of a task list
// with its box.
func plainText(formatted string) string {
	var text strings.Builder
	hidden := 0
	tokens := html.NewTokenizer(strings.NewReader(formatted))
	for {
		kind := tokens.Next()
		if kind == html.ErrorToken {
			return text.String()
		}
		token := tokens.Token()
		switch {
		case kind == html.TextToken:
			if hidden == 0 {
				text.WriteString(token.Data)
			}
			continue
		case token.Data == "script" || token.Data == "style":
			if kind == html.StartTagToken {
				hidden++
			} else if kind == html.EndTagToken && hidden > 0 {
				hidden--
			}
		case !inline[token.Data]:
			text.WriteByte(' ')
		}
		for _, attribute := range token.Attr {
			if attribute.Key == "data-checked" {
				box := "[ ] "
				if attribute.Val == "true" {
					box = "[x] "
				}
				text.WriteString(box)
			}
		}
	}
}

// shownWidth is how many columns of a screen a value of the history takes at most: a wide letter,
// an emoji among them, takes two.
const shownWidth = 500

func shortened(text string) string {
	taken := 0
	for i, letter := range text {
		taken++
		if kind := width.LookupRune(letter).Kind(); kind == width.EastAsianWide || kind == width.EastAsianFullwidth {
			taken++
		}
		if taken > shownWidth {
			return strings.TrimRight(text[:i], " ") + "… (shortened)"
		}
	}
	return text
}
