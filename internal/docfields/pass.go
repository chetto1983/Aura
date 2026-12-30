package docfields

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/arcadedb"
	"github.com/chetto1983/aura/internal/docfields/names"
	"github.com/chetto1983/aura/internal/docfields/rules"
)

// The pass (spec decision 3): one matcher, in Go, over each newly indexed document and, when the
// operator saves a rule, over every document. What it finds are suggestions: a rule's goes over what
// Aura had read and nobody confirmed, nothing else goes over a held value, and none brings back a
// rejected one.

// maxPassText bounds the text one document is matched against. A pass over that much text with
// any rule a label can hold stays well under a second (TestPassNeverStallsOnPathologicalPattern).
const maxPassText = 1 << 20

// The header keys the extractor maps (filecard HeaderPair, as an office invoice writes them),
// compared as NameKey. Any other key goes to the custom field of that name, when there is one.
var (
	dateKeys         = []string{"data emissione"}
	counterpartyKeys = []string{"cliente", "fornitore"}
	dateLayouts      = []string{time.DateOnly, "02/01/2006", "2/1/2006"}
)

// DocumentText is what the pass reads of one indexed document.
type DocumentText struct {
	SourceKey   string
	IndexedAt   string
	FileName    string
	Card        string
	HeaderPairs []string
	// Text is the document's passages, in order: all of them for the rules, the first for the fill.
	Text string
	// What follows FillDue alone reads. Record is what the document holds, and Header what its header pairs
	// say today, the first of a field first.
	Record Fields
	Header []Value
	// Filled says that it was read as it is now, against the lists as they are now, and Waits which
	// models it still waits for: both when it is new. ChatFor are the fields it waits for the chat model
	// for, all of them when there is none.
	Filled  bool
	Waits   Models
	ChatFor []string
	// TagsOnly says that the decision model has answered for its fields, and not for its tags.
	TagsOnly bool
	// Again says that this reading may change what Aura had put: the file, its place or a list changed since.
	Again bool
	// look is the count of changes it is read at (fill_again.go).
	look int
}

// PassResult counts what a pass did.
type PassResult struct {
	Documents int `json:"documents"`
	Suggested int `json:"suggested"`
	// Completing is true while the library's completion has batches left (complete.go), so the
	// caller runs the next pass at its own pace instead of waiting for a wake.
	Completing bool `json:"-"`
}

type rule struct {
	label   Label
	matcher rules.Matcher
}

// passLists is what a document is matched against: the labels that carry a rule, the
// counterparties by name, the custom fields by name and the person's own names.
type passLists struct {
	rules          []rule
	counterparties labelIndex
	customFields   map[string]string
	own            func(name string) bool
}

func compileLists(labels []Label, customFields map[string]string) (passLists, error) {
	l := passLists{counterparties: labelIndex{}, customFields: customFields, own: func(string) bool { return false }}
	for _, label := range labels {
		if label.Kind == KindCounterparty {
			l.counterparties.add(label.Kind, label.Name, label.ID)
		}
		if label.Algorithm == "" || label.Algorithm == rules.None {
			continue
		}
		matcher, err := rules.Compile(label.Algorithm, label.Pattern, label.CaseInsensitive)
		if err != nil {
			return passLists{}, fmt.Errorf("label %s: %w", label.ID, err)
		}
		l.rules = append(l.rules, rule{label: label, matcher: matcher})
	}
	return l, nil
}

// suggestions is every value the document suggests: the person's rules' first, then the extractor's,
// from its header pairs in order. For a single-valued field the first one wins, in suggest.
func (l passLists) suggestions(doc DocumentText) []Value {
	return append(l.byRules(doc), l.byHeader(doc)...)
}

func (l passLists) byHeader(doc DocumentText) []Value {
	var out []Value
	for _, pair := range doc.HeaderPairs {
		if v, ok := l.extract(pair); ok {
			out = append(out, v)
		}
	}
	return out
}

func (l passLists) byRules(doc DocumentText) []Value {
	var out []Value
	text := rules.NewText(matchText(doc))
	for _, r := range l.rules {
		if r.matcher.Match(text) {
			out = append(out, Value{Field: fieldOf(r.label.Kind), ValueKey: r.label.ID, SetBy: setByRulePrefix + r.label.ID,
				Evidence: fmt.Sprintf("%s %q", r.label.Algorithm, r.label.Pattern)})
		}
	}
	return out
}

func (l passLists) extract(pair string) (Value, bool) {
	key, value, ok := strings.Cut(pair, ": ")
	value = strings.TrimSpace(value)
	if !ok || value == "" {
		return Value{}, false
	}
	v := Value{SetBy: SetByExtractor, Evidence: pair}
	switch name := NameKey(key); {
	case slices.Contains(dateKeys, name):
		date, ok := isoDate(value)
		if !ok {
			return Value{}, false
		}
		v.Field, v.ValueKey = FieldDocumentDate, date
	case slices.Contains(counterpartyKeys, name):
		party, ok := names.Bounded(names.WithoutLabel(value))
		if !ok || l.own(party) {
			return Value{}, false
		}
		v.Field, v.ValueKey, v.Display = FieldCounterparty, l.counterparties.find(KindCounterparty, party), party
		if v.ValueKey == "" {
			v.ValueKey = proposedPrefix + party
		}
	case l.customFields[name] != "":
		v.Field, v.ValueKey, v.Display = customFieldPrefix+l.customFields[name], value, value
	default:
		return Value{}, false
	}
	return v, true
}

func fieldOf(kind Kind) string {
	switch kind {
	case KindType:
		return FieldType
	case KindCounterparty:
		return FieldCounterparty
	default:
		return FieldTag
	}
}

func isoDate(value string) (string, bool) {
	for _, layout := range dateLayouts {
		if t, err := time.Parse(layout, value); err == nil {
			return t.Format(time.DateOnly), true
		}
	}
	return "", false
}

// matchText is the text the rules read: the name, the card, the pairs and the passages, bounded.
func matchText(doc DocumentText) string {
	text := strings.Join(append([]string{doc.FileName, doc.Card}, append(doc.HeaderPairs, doc.Text)...), "\n")
	if len(text) > maxPassText {
		text = text[:maxPassText]
	}
	return text
}

// RunPass completes a few batches of the library, then suggests values for the documents no pass
// has read at their current indexed_at, a batch at a time, and marks them read. A failed batch of
// the completion does not hold the suggestions back: its error is joined with the pass's, and the
// next pass tries again. An identity with nothing indexed costs one schema read. The first pass of a
// library marks the papers from before, ahead of any it reads itself.
func (s *Store) RunPass(ctx context.Context, identityID string) (PassResult, error) {
	c, err := s.tenants.For(ctx, identityID)
	if err != nil {
		return PassResult{}, fmt.Errorf("document fields pass for %s: %w", identityID, err)
	}
	indexed, err := hasIndexedDocuments(ctx, c)
	if err != nil || !indexed {
		return PassResult{}, withoutDetail(err)
	}
	if err := s.markBefore(ctx, identityID); err != nil {
		return PassResult{}, withoutDetail(err)
	}
	completeErr := s.completeLibrary(ctx, identityID)
	result, err := s.suggestDue(ctx, identityID, c)
	result.Completing = s.state(identityID) != schemaComplete
	return result, errors.Join(err, withoutDetail(completeErr))
}

// suggestDue skips its due read while the library's signature has not moved since a pass left
// nothing due (pass_gate.go). A signature that cannot be read costs the due read, never a document.
func (s *Store) suggestDue(ctx context.Context, identityID string, c *arcadedb.Client) (PassResult, error) {
	sig, sigErr := readLibrarySignature(ctx, c)
	if sigErr != nil {
		sigErr = fmt.Errorf("read the library signature: %w", sigErr)
	} else if s.quiet(identityID, sig) {
		return PassResult{}, nil
	}
	result, docs, err := s.suggestRead(ctx, identityID, c)
	if sigErr == nil && err == nil && len(docs) < passBatch {
		s.recordQuiet(identityID, sig)
	} else {
		s.forgetQuiet(identityID)
	}
	return result, errors.Join(withoutDetail(err), withoutDetail(sigErr))
}

// suggestRead reads the due documents, suggests their values and marks them read.
func (s *Store) suggestRead(ctx context.Context, identityID string, c *arcadedb.Client) (PassResult, []DocumentText, error) {
	docs, err := readDocumentsDue(ctx, c, passBatch)
	if err != nil || len(docs) == 0 {
		return PassResult{}, docs, err
	}
	lists, err := s.passLists(ctx, identityID)
	if err != nil {
		return PassResult{}, docs, err
	}
	result, err := s.suggestAll(ctx, identityID, docs, lists.suggestions)
	if err != nil {
		return result, docs, err
	}
	return result, docs, markPassed(ctx, c, docs)
}

// RunRule runs one label's rule, and nothing else, over every indexed document: what saving a rule does.
func (s *Store) RunRule(ctx context.Context, identityID, labelID string) (PassResult, error) {
	label, err := s.label(ctx, identityID, labelID)
	if err != nil {
		return PassResult{}, err
	}
	lists, err := compileLists([]Label{label}, nil)
	if err != nil || len(lists.rules) == 0 {
		return PassResult{}, err
	}
	c, err := s.client(ctx, identityID)
	if err != nil {
		return PassResult{}, err
	}
	var total PassResult
	for after := ""; ; {
		docs, err := documentsFrom(ctx, c, after, passBatch)
		if err != nil {
			return total, err
		}
		if len(docs) == 0 {
			return total, nil
		}
		result, err := s.suggestAll(ctx, identityID, docs, lists.byRules)
		total.Documents += result.Documents
		total.Suggested += result.Suggested
		if err != nil {
			return total, err
		}
		after = docs[len(docs)-1].SourceKey
	}
}

func (s *Store) suggestAll(ctx context.Context, identityID string, docs []DocumentText, suggestions func(DocumentText) []Value) (PassResult, error) {
	result := PassResult{Documents: len(docs)}
	for _, doc := range docs {
		vs := suggestions(doc)
		if len(vs) == 0 {
			continue
		}
		recordID, err := s.recordInPlace(ctx, identityID, doc.SourceKey)
		if err != nil {
			return result, err
		}
		if recordID == "" {
			continue
		}
		n, err := s.Suggest(ctx, identityID, recordID, vs)
		if err != nil {
			return result, fmt.Errorf("suggest a document's fields: %w", err)
		}
		result.Suggested += n
	}
	return result, nil
}

// recordInPlace is the id of the record of a document the pass has read, made if it has none, or "" when
// the document has left its key since: a record made there would be the next file's of that name.
func (s *Store) recordInPlace(ctx context.Context, identityID, sourceKey string) (string, error) {
	c, err := s.client(ctx, identityID)
	if err != nil {
		return "", err
	}
	defer lockIdentity(identityID)()
	rows, err := c.Query(ctx, "SELECT source_key FROM "+admittedBy("source_key", notGone, " WHERE source_key = :k"), map[string]any{"k": sourceKey})
	if err != nil {
		return "", fmt.Errorf("read the document a rule matched: %w", err)
	}
	if len(rows) == 0 {
		return "", nil
	}
	ids, err := s.recordsFor(ctx, c, identityID, []string{sourceKey})
	if err != nil {
		return "", err
	}
	return ids[0], nil
}
