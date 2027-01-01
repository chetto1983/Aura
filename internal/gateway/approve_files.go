package gateway

import (
	"bytes"
	"encoding/json"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvaltext"
)

// WithFiles is r for a call that sends files: its card shows each by its name, kind and size, and the
// path that stood for it in the arguments of raw is not shown. Any other value is.
func (r Review) WithFiles(spec tools.Spec, raw json.RawMessage, files tools.CallFiles) (Review, error) {
	if len(files.Files) == 0 {
		return r, nil
	}
	shown, _, err := withoutPlaces(raw, files.Places)
	if err != nil {
		return r, err
	}
	args, err := renderCardArgs(spec, shown, r.Presentation.Params["target"] != "")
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

// withoutPlaces is a JSON value without what stands at places, each the keys and indexes that lead to
// it, and with the rest in its own order. An object or a list the removal empties goes too; kept is
// false when nothing is left.
func withoutPlaces(raw json.RawMessage, places [][]any) (left json.RawMessage, kept bool, err error) {
	if len(places) == 0 {
		return raw, true, nil
	}
	if len(places[0]) == 0 {
		return nil, false, nil
	}
	raw = bytes.TrimSpace(raw)
	var b bytes.Buffer
	add := func(step any, key string, value json.RawMessage) error {
		var under [][]any
		for _, place := range places {
			if place[0] == step {
				under = append(under, place[1:])
			}
		}
		value, keep, err := withoutPlaces(value, under)
		if err != nil || !keep {
			return err
		}
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(key)
		b.Write(value)
		return nil
	}
	shape := "[]"
	if _, named := places[0][0].(string); named {
		shape = "{}"
		members, err := objectMembers(raw)
		if err != nil {
			return nil, false, err
		}
		for _, m := range members {
			var key bytes.Buffer
			writeJSONString(&key, m.key)
			if err := add(m.key, key.String()+":", m.value); err != nil {
				return nil, false, err
			}
		}
	} else {
		items, err := arrayItems(raw)
		if err != nil {
			return nil, false, err
		}
		for i, item := range items {
			if err := add(i, "", item); err != nil {
				return nil, false, err
			}
		}
	}
	return json.RawMessage(shape[:1] + b.String() + shape[1:]), b.Len() > 0, nil
}
