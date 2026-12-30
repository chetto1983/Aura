package crm

// The formatted texts of a write are converted before its transaction begins: converting a large one waits
// for its turn (W44), and nobody waits for that with a row or a connection held (W47).

import (
	"context"
)

// formatted is a rich text of a write as it is to be kept, or why it cannot be. With both, it is the text the
// record held before the transaction, sent back as it was read: ours would not take it, and it stays.
type formatted struct {
	kept string
	err  error
	// stored is what the record held before the transaction, and again what would be kept of that. They are
	// set for a change that brings another text than the one stored, which may still say the same: one that
	// another writer kept in its own form.
	stored, again string
}

// restates tells whether brought is the text now stored in another form. A text stored since it was
// converted is not that one, and what is brought changes it.
func (f formatted) restates(stored, brought string) bool {
	return f.stored != "" && f.stored == stored && f.again == brought
}

// toKeep is what the field is to hold, when the record holds stored now.
func (f formatted) toKeep(stored string) (string, error) {
	if f.err != nil && f.kept != "" && f.kept == stored {
		return stored, nil
	}
	return f.kept, f.err
}

// prepare reads what a write needs before its transaction: the fields of the kind, and the formatted texts
// converted.
func (s *Store) prepare(ctx context.Context, c Caller, e Entity, w Write) (Write, error) {
	fields, err := s.fields(ctx, c.WorkspaceID)
	if err != nil {
		return Write{}, err
	}
	w.fields, w.formatted = fields[e.Type], map[string]formatted{}
	for _, f := range w.fields {
		raw, named := w.Custom[f.Code]
		if !named || f.Type != richType || f.Encrypted {
			continue
		}
		// What is no text is nothing, or is refused with the other fields.
		text, isText := scalarText(opened(raw))
		if !isText {
			continue
		}
		var done formatted
		done.kept, done.err = readRichText(ctx, unsigned(text), e.Type == "task")
		// A caller who gave up while waiting is not told that the text is wrong.
		if ctx.Err() != nil {
			return Write{}, ctx.Err()
		}
		w.formatted[f.Code] = done
	}
	return w, s.home(ctx, c, w.formatted)
}

// restating converts again the texts that the record holds otherwise than the write brings them. Like prepare
// it is for before the transaction.
func (s *Store) restating(ctx context.Context, c Caller, e Entity, id string, w Write) (Write, error) {
	if len(w.formatted) == 0 || !isID(id) {
		return w, nil
	}
	held, err := s.valuesOf(ctx, c, e, id)
	if err != nil {
		return Write{}, err
	}
	// refused is what was sent and what is stored of the texts that our reader does not take.
	refused := map[string][2]string{}
	for _, f := range w.fields {
		done, brought := w.formatted[f.Code]
		stored := held[f.ID].TextValue
		if !brought || !stored.Valid || stored.String == done.kept {
			continue
		}
		if done.err != nil {
			sent, _ := scalarText(opened(w.Custom[f.Code]))
			refused[f.Code] = [2]string{unsigned(sent), stored.String}
			continue
		}
		if again, err := readRichText(ctx, stored.String, e.Type == "task"); err == nil {
			done.stored, done.again = stored.String, again
			w.formatted[f.Code] = done
		}
	}
	if ctx.Err() != nil {
		return w, ctx.Err()
	}
	if err := s.home(ctx, c, w.formatted); err != nil {
		return w, err
	}
	// After home, which is not to rewrite what stays as it is.
	for code, text := range refused {
		sent, stored := text[0], text[1]
		same, err := s.isSentBack(ctx, c, sent, stored)
		if err != nil {
			return w, err
		}
		if same {
			done := w.formatted[code]
			done.kept = stored
			w.formatted[code] = done
		}
	}
	return w, nil
}

// isSentBack says whether a text is the stored one as an answer shows it, whatever the address each file
// is at: the cockpit sends back its own.
func (s *Store) isSentBack(ctx context.Context, c Caller, sent, stored string) (bool, error) {
	files, err := s.filesAmong(ctx, c, filesNamed(sent, stored))
	if err != nil {
		return false, err
	}
	written := func(text string) string { return keptLinks(text, s.options.BaseURL, files) }
	return written(sent) == written(stored) || written(sent) == written(answeredHTML(stored)), nil
}
