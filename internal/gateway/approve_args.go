package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/utf8cut"
)

// hiddenValue is what the card shows for a value its tool's schema marks writeOnly.
const hiddenValue = "••••"

var errArgsNotJSON = errors.New("gateway: the call's arguments are not JSON")

type member struct {
	key   string
	value json.RawMessage
}

// renderCardArgs is the arguments as the operator reads them on the card, the question and
// Telegram alike (spec 2026-12-16): every value, in the call's order, a writeOnly one masked
// before anything is cut (approvaltext.FitGatewayArgs). A name is the model's text, cut to one
// line by cardName; a value keeps its line breaks. Arguments that are JSON but not an object
// show as one value: the agent refuses to park them with its own reason (unparkableReason).
// Arguments that are not JSON have nothing the card can show. named says the card names the call's
// target, which then stands for its id (withoutNamedID); when that was the only argument the text is
// empty, not "(none)", since the call has one.
func renderCardArgs(schema, raw json.RawMessage, named bool) (approvaltext.FittedArgs, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return approvaltext.FittedArgs{Text: "(none)"}, nil
	}
	if !json.Valid(raw) {
		return approvaltext.FittedArgs{}, errArgsNotJSON
	}
	root := parseSecretSchema(schema)
	if raw[0] != '{' {
		value, err := cardValue(raw, root)
		return fitCardArgs([]approvaltext.GatewayArg{{Value: approvaltext.VisibleText(value)}}), err
	}
	members, err := objectMembers(raw)
	if err != nil {
		return approvaltext.FittedArgs{}, err
	}
	if len(members) == 0 {
		return approvaltext.FittedArgs{Text: "(none)"}, nil
	}
	if named {
		members = withoutNamedID(members)
	}
	args := make([]approvaltext.GatewayArg, 0, len(members))
	for _, m := range members {
		value, err := cardValue(m.value, root.property(m.key))
		if err != nil {
			return approvaltext.FittedArgs{}, err
		}
		args = append(args, approvaltext.GatewayArg{Name: cardName(m.key), Value: approvaltext.VisibleText(value)})
	}
	return fitCardArgs(args), nil
}

// withoutNamedID drops the call's "id": a person reads what the call acts on by its name, never by
// an internal id (operator, 2026-12-27). It drops nothing it cannot tell the name stands for: when
// another key reads as "id" on the card or to a server that matches keys in any case, only one of
// them runs, and a value that is not a string can say more than which record.
func withoutNamedID(members []member) []member {
	at := -1
	for i, m := range members {
		if !strings.EqualFold(cardName(m.key), "id") {
			continue
		}
		if at >= 0 || m.key != "id" || m.value[0] != '"' {
			return members
		}
		at = i
	}
	if at < 0 {
		return members
	}
	return slices.Delete(members, at, at+1)
}

func fitCardArgs(args []approvaltext.GatewayArg) approvaltext.FittedArgs {
	return approvaltext.FitGatewayArgs(args, approvaltext.MaxGatewayArgsBytes, utf8.RuneLen)
}

// cardName is an argument's name on one line, holding no ": " so the name ends at the first one
// on every surface: Telegram reads the names back to cut the values, never a name. An empty name
// shows as "".
func cardName(key string) string {
	name := strings.ReplaceAll(approvalLine(key), ": ", ":")
	if name == "" {
		return `""`
	}
	return name
}

// cardValue prints one value: a string as it is, an array of strings as joinedStrings does, one of
// objects as listedObjects does, any other value as compact JSON with its writeOnly members masked.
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
		if listed, ok, err := listedObjects(raw, s); ok || err != nil {
			return listed, err
		}
	}
	var b bytes.Buffer
	err := writeMasked(&b, raw, s)
	return b.String(), err
}

// joinedStrings is a non-empty array of strings, none of them a secret. One item prints as a plain
// string does. Several are joined with ", ", or print one to a line when any holds a comma or a
// space, since joined they could read as more items than there are. Each of several is folded to one
// line, so no line is a part of one, and one that shows nothing prints as "" there, so that it still
// has its line.
func joinedStrings(raw json.RawMessage, s secretSchema) (string, bool) {
	items, err := arrayItems(raw)
	if err != nil || len(items) == 0 || s.item().secret {
		return "", false
	}
	texts, ambiguous := make([]string, len(items)), false
	for i, item := range items {
		if item[0] != '"' || json.Unmarshal(item, &texts[i]) != nil {
			return "", false
		}
	}
	if len(texts) == 1 {
		return texts[0], true
	}
	for i, text := range texts {
		texts[i] = utf8cut.OneLine(text)
		ambiguous = ambiguous || strings.ContainsAny(texts[i], ", ")
	}
	if !ambiguous {
		return strings.Join(texts, ", "), true
	}
	for i, text := range texts {
		if text == "" {
			texts[i] = `""`
		}
	}
	return strings.Join(texts, "\n"), true
}

// listedObjects is a non-empty array of non-empty objects, one member to a line under the number of
// its item, which the only item of a list goes without. Each value is one line, so no text in it
// reads as another member or another item.
func listedObjects(raw json.RawMessage, s secretSchema) (string, bool, error) {
	items, err := arrayItems(raw)
	if err != nil || len(items) == 0 {
		return "", false, err
	}
	var lines []string
	for i, item := range items {
		if item[0] != '{' {
			return "", false, nil
		}
		members, err := objectMembers(item)
		if err != nil || len(members) == 0 {
			return "", false, err
		}
		lead := ""
		if len(items) > 1 {
			lead = strconv.Itoa(i+1) + ". "
		}
		for _, m := range members {
			value, err := memberValue(m.value, s.item().property(m.key))
			if err != nil {
				return "", false, err
			}
			lines = append(lines, lead+cardName(m.key)+": "+value)
			lead = strings.Repeat(" ", len(lead))
		}
	}
	return strings.Join(lines, "\n"), true, nil
}

// memberValue prints a member of a listed object on one line, "" for a text that shows nothing.
func memberValue(raw json.RawMessage, s secretSchema) (string, error) {
	if s.secret {
		return hiddenValue, nil
	}
	if raw[0] != '"' {
		var b bytes.Buffer
		err := writeMasked(&b, raw, s)
		return b.String(), err
	}
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return "", err
	}
	if text = utf8cut.OneLine(text); text == "" {
		return `""`, nil
	}
	return text, nil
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
		itemSchema := s.item()
		b.WriteByte('[')
		for i, item := range items {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := writeMasked(b, item, itemSchema); err != nil {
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
