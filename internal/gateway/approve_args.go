package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/utf8cut"
)

// hiddenValue is what the card shows for a value its tool's schema marks writeOnly.
const hiddenValue = "••••"

var errArgsNotJSON = errors.New("gateway: the call's arguments are not JSON")

// cardArgs is what the card shows of a call's arguments: one "name: value" line per argument,
// and the count of characters the card's limit left out.
type cardArgs struct {
	text    string
	omitted int
}

type cardLine struct{ name, value string }

type member struct {
	key   string
	value json.RawMessage
}

// renderCardArgs is the arguments as the operator reads them on the card, the question and
// Telegram alike (spec 2026-12-16): every value, in the call's order, a writeOnly one masked
// before anything is cut. A name is the model's text, cut to one line by approvalLine; a value
// keeps its line breaks. Arguments that are JSON but not an object show as one value: the
// agent refuses to park them with its own reason (unparkableReason). Arguments that are not
// JSON have nothing the card can show.
func renderCardArgs(schema, raw json.RawMessage) (cardArgs, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return cardArgs{text: "(none)"}, nil
	}
	if !json.Valid(raw) {
		return cardArgs{}, errArgsNotJSON
	}
	root := parseSecretSchema(schema)
	if raw[0] != '{' {
		value, err := cardValue(raw, root)
		return cutEnd(visibleText(value), approvaltext.MaxGatewayArgsBytes), err
	}
	members, err := objectMembers(raw)
	if err != nil {
		return cardArgs{}, err
	}
	if len(members) == 0 {
		return cardArgs{text: "(none)"}, nil
	}
	lines := make([]cardLine, 0, len(members))
	for _, m := range members {
		value, err := cardValue(m.value, root.property(m.key))
		if err != nil {
			return cardArgs{}, err
		}
		lines = append(lines, cardLine{name: approvalLine(m.key), value: visibleText(value)})
	}
	return fitCard(lines, approvaltext.MaxGatewayArgsBytes), nil
}

// cardValue prints one value: a string as it is, an array of strings joined with ", ", any other
// value as compact JSON with its writeOnly members masked.
func cardValue(raw json.RawMessage, s secretSchema) (string, error) {
	if s.secret {
		return hiddenValue, nil
	}
	switch raw[0] {
	case '"':
		var text string
		err := json.Unmarshal(raw, &text)
		return text, err
	case '[':
		if joined, ok := joinedStrings(raw, s); ok {
			return joined, nil
		}
	}
	var b bytes.Buffer
	err := writeMasked(&b, raw, s)
	return b.String(), err
}

// joinedStrings is a non-empty array of strings, none of them a secret, joined with ", ".
func joinedStrings(raw json.RawMessage, s secretSchema) (string, bool) {
	items, err := arrayItems(raw)
	if err != nil || len(items) == 0 {
		return "", false
	}
	texts := make([]string, len(items))
	for i, item := range items {
		if item[0] != '"' || s.item(i).secret || json.Unmarshal(item, &texts[i]) != nil {
			return "", false
		}
	}
	return strings.Join(texts, ", "), true
}

// writeMasked writes raw as compact JSON in its own key order, numbers as written, with every
// member the schema marks writeOnly replaced by the mask.
func writeMasked(b *bytes.Buffer, raw json.RawMessage, s secretSchema) error {
	if s.secret {
		b.WriteString(`"` + hiddenValue + `"`)
		return nil
	}
	switch raw[0] {
	case '{':
		members, err := objectMembers(raw)
		if err != nil {
			return err
		}
		b.WriteByte('{')
		for i, m := range members {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSONString(b, m.key)
			b.WriteByte(':')
			if err := writeMasked(b, m.value, s.property(m.key)); err != nil {
				return err
			}
		}
		b.WriteByte('}')
		return nil
	case '[':
		items, err := arrayItems(raw)
		if err != nil {
			return err
		}
		b.WriteByte('[')
		for i, item := range items {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := writeMasked(b, item, s.item(i)); err != nil {
				return err
			}
		}
		b.WriteByte(']')
		return nil
	default:
		return json.Compact(b, raw)
	}
}

// writeJSONString quotes a key without escaping <, > and &, which the card shows as text.
func writeJSONString(b *bytes.Buffer, s string) {
	enc := json.NewEncoder(b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	b.Truncate(b.Len() - 1)
}

// objectMembers reads a JSON object's members in the order the call wrote them.
func objectMembers(raw []byte) ([]member, error) {
	var members []member
	err := walkJSON(raw, '{', func(dec *json.Decoder) error {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		var m member
		m.key, _ = tok.(string)
		if err := dec.Decode(&m.value); err != nil {
			return err
		}
		members = append(members, m)
		return nil
	})
	return members, err
}

func arrayItems(raw []byte) ([]json.RawMessage, error) {
	var items []json.RawMessage
	err := walkJSON(raw, '[', func(dec *json.Decoder) error {
		var item json.RawMessage
		if err := dec.Decode(&item); err != nil {
			return err
		}
		items = append(items, item)
		return nil
	})
	return items, err
}

// walkJSON reads one object or array that is the whole of raw, calling each for its members.
func walkJSON(raw []byte, open json.Delim, each func(*json.Decoder) error) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != open {
		return errArgsNotJSON
	}
	for dec.More() {
		if err := each(dec); err != nil {
			return err
		}
	}
	if _, err := dec.Token(); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errArgsNotJSON
	}
	return nil
}

// visibleText drops what no surface can show and a card may not carry: control characters, NUL
// included, other than line breaks and tabs, and the bidi controls that reorder what is read.
func visibleText(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "�"))
}

// fitCard joins the lines within budget bytes. When they do not fit, the longest values are cut
// to a common length, so a long body gives way and the arguments after it still show; each cut
// value ends in "…". Only names that alone exceed the budget cut the card's end.
func fitCard(lines []cardLine, budget int) cardArgs {
	full := joinCardLines(lines, -1)
	if len(full) <= budget {
		return cardArgs{text: full}
	}
	longest := 0
	for _, l := range lines {
		longest = max(longest, len(l.value))
	}
	// The card's length grows with the limit, so the search finds the largest limit that fits.
	limit := sort.Search(longest+1, func(limit int) bool { return len(joinCardLines(lines, limit)) > budget }) - 1
	if limit < 0 {
		return cutEnd(full, budget)
	}
	omitted := 0
	for _, l := range lines {
		if shown := capValue(l.value, limit); shown != l.value {
			omitted += utf8.RuneCountInString(l.value) - utf8.RuneCountInString(shown[:len(shown)-len("…")])
		}
	}
	return cardArgs{text: joinCardLines(lines, limit), omitted: omitted}
}

// cutEnd fits text in budget bytes by cutting its end.
func cutEnd(text string, budget int) cardArgs {
	if len(text) <= budget {
		return cardArgs{text: text}
	}
	shown := utf8cut.Prefix(text, budget-len("…"))
	return cardArgs{text: shown + "…", omitted: utf8.RuneCountInString(text) - utf8.RuneCountInString(shown)}
}

// joinCardLines prints the lines, each value cut to limit bytes when limit is not negative.
func joinCardLines(lines []cardLine, limit int) string {
	var b strings.Builder
	for i, l := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		value := l.value
		if limit >= 0 {
			value = capValue(value, limit)
		}
		b.WriteString(l.name + ": " + value)
	}
	return b.String()
}

// capValue cuts a value longer than limit bytes to fit them with its "…".
func capValue(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return utf8cut.Prefix(value, limit-len("…")) + "…"
}
