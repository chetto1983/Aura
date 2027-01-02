package gateway

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvaltext"
)

// filePlace is where a file stands in a call's arguments, as the keys and indexes that lead to it, and
// what its line on the card says already, for a text beside it to leave out (lineSays).
type filePlace struct {
	steps []any
	said  []string
}

// WithFiles is r for a call that sends files: its card shows each by its name, kind and size, and the
// path that stood for it in the arguments of raw is not shown, nor a text beside it that says the same,
// where that is all its argument holds. Any other value is, and so is every argument the tool's server
// declares as what a person reads.
func (r Review) WithFiles(spec tools.Spec, raw json.RawMessage, files tools.CallFiles) (Review, error) {
	if len(files.Files) == 0 {
		return r, nil
	}
	places := make([]filePlace, len(files.Files))
	for i, file := range files.Files {
		places[i] = filePlace{steps: files.Places[i], said: lineSays(spec, file)}
	}
	keep := slices.AppendSeq(slices.Concat(spec.RecipientFields, spec.MessageFields), maps.Values(spec.NamedBy))
	shown, _, err := withoutFiles(raw, places, keep)
	if err != nil {
		return r, err
	}
	args, err := renderCardArgs(spec, shown, r.Presentation.Params["target"] != "", r.Presentation.Message)
	if err != nil {
		return r, errInvalidCard
	}
	if args.Text == noCardArgs {
		args.Text = "" // the files stand for the call's only arguments
	}
	if r.Presentation, err = approvaltext.WithFiles(r.Presentation, files.Files); err != nil {
		return r, err
	}
	setCardArgs(r.Presentation.Params, args)
	if !approvaltext.Valid(r.Presentation) {
		return r, errInvalidCard
	}
	r.Question = CardQuestion(r.Presentation)
	return r, nil
}

// lineSays is what a file's line on the card says that a text beside the file may leave out. The model
// names the file, and a page it read can have chosen the name of whoever receives the call. Only a
// server that declares its recipients tells that another argument is not one, and even there a name
// with an @ can be an address: the sender's, or one the server forgot.
func lineSays(spec tools.Spec, file approvaltext.CardFile) []string {
	switch {
	case len(spec.RecipientFields) == 0:
		return nil
	case strings.Contains(file.Name, "@"):
		return []string{file.MIME}
	}
	return []string{file.Name, file.MIME}
}

// withoutFiles is a JSON value without the files that stand in it and with the rest in its own order. A
// text beside a file that says again what its line says goes too, unless the member that holds them has
// something else to show: then only the paths go, so that its items still say which file is which. No
// member called as in keep goes for what it says, nor anything in it. An object or a list the removal
// empties goes too; kept is false when nothing is left.
func withoutFiles(raw json.RawMessage, places []filePlace, keep []string) (left json.RawMessage, kept bool, err error) {
	if len(places) == 0 {
		return raw, true, nil
	}
	if len(places[0].steps) == 0 {
		return nil, false, nil
	}
	raw = bytes.TrimSpace(raw)
	var b bytes.Buffer
	add := func(step any, key string, value json.RawMessage, whole bool) error {
		var under []filePlace
		for _, place := range places {
			if place.steps[0] == step {
				under = append(under, filePlace{steps: place.steps[1:], said: place.said})
			}
		}
		if whole {
			under = pathsAlone(under)
		}
		left, kept, err := withoutFiles(value, under, keep)
		if _, member := step.(string); member && kept && slices.ContainsFunc(under, func(p filePlace) bool { return len(p.said) > 0 }) {
			left, kept, err = withoutFiles(value, pathsAlone(under), keep)
		}
		if err != nil || !kept {
			return err
		}
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(key)
		b.Write(left)
		return nil
	}
	shape := "[]"
	if _, named := places[0].steps[0].(string); named {
		shape = "{}"
		members, err := objectMembers(raw)
		if err != nil {
			return nil, false, err
		}
		for _, m := range members {
			whole := slices.ContainsFunc(keep, func(name string) bool { return strings.EqualFold(cardName(name), cardName(m.key)) })
			if !whole && saidAgain(m.value, places) {
				continue
			}
			var key bytes.Buffer
			writeJSONString(&key, m.key)
			if err := add(m.key, key.String()+":", m.value, whole); err != nil {
				return nil, false, err
			}
		}
	} else {
		items, err := arrayItems(raw)
		if err != nil {
			return nil, false, err
		}
		for i, item := range items {
			if err := add(i, "", item, false); err != nil {
				return nil, false, err
			}
		}
	}
	return json.RawMessage(shape[:1] + b.String() + shape[1:]), b.Len() > 0, nil
}

// pathsAlone is places with nothing said by their lines: their paths go, and no text beside them.
func pathsAlone(places []filePlace) []filePlace {
	alone := make([]filePlace, len(places))
	for i, place := range places {
		alone[i] = filePlace{steps: place.steps}
	}
	return alone
}

// saidAgain is whether a member says what the line of a file beside it, in the same object, already does.
func saidAgain(value json.RawMessage, places []filePlace) bool {
	var text string
	return value[0] == '"' && json.Unmarshal(value, &text) == nil && slices.ContainsFunc(places, func(p filePlace) bool {
		return len(p.steps) == 1 && slices.Contains(p.said, text)
	})
}
