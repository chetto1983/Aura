package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvaltext"
)

// What stands at a file's place leaves the card, with the object or the list that only held it; every
// other value stays as the call wrote it, in its order.
func TestTheCardLosesThePathsAlone(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		raw    string
		places [][]any
		want   string
	}{
		"at the top":              {`{"b":1,"file":"/w/a","a":2}`, [][]any{{"file"}}, `{"b":1,"a":2}`},
		"alone":                   {`{"file":"/w/a"}`, [][]any{{"file"}}, ""},
		"in a list of objects":    {`{"z":"x","at":[{"name":"n","c":"/w/a"},{"c":"/w/b","name":"m"}]}`, [][]any{{"at", 0, "c"}, {"at", 1, "c"}}, `{"z":"x","at":[{"name":"n"},{"name":"m"}]}`},
		"one of the list":         {`{"at":["/w/a",null,"/w/b"]}`, [][]any{{"at", 0}, {"at", 2}}, `{"at":[null]}`},
		"all of the list":         {`{ "at" : [ {"c":"/w/a"} , {"c":"/w/b"} ] , "s" : "x" }`, [][]any{{"at", 0, "c"}, {"at", 1, "c"}}, `{"s":"x"}`},
		"a key that looks nested": {`{"a.c":"hidden?","a":{"c":"/w/a"},"[0]":"<&>"}`, [][]any{{"a", "c"}}, `{"a.c":"hidden?","[0]":"<&>"}`},
		"no file":                 {`{"a":1}`, nil, `{"a":1}`},
	} {
		got, kept, err := withoutPlaces(json.RawMessage(c.raw), c.places)
		if err != nil || kept != (c.want != "") || kept && string(got) != c.want {
			t.Errorf("%s: %s, kept %v, %v; want %s", name, got, kept, err, c.want)
		}
	}
	if _, _, err := withoutPlaces(json.RawMessage(`{"a":`), [][]any{{"a"}}); err == nil {
		t.Error("arguments that are not JSON were read")
	}
}

func TestReviewWithFilesShowsThemAndNoPath(t *testing.T) {
	t.Parallel()
	const schema = `{"type":"object","properties":{"to":{"type":"string"},"pin":{"type":"string","writeOnly":true},"photo":{"type":"string"}}}`
	files := tools.CallFiles{
		Files: []approvaltext.CardFile{approvaltext.NewCardFile("photo", "prova.png", []byte("x"))}, Places: [][]any{{"photo"}}, Binding: "b",
	}
	for raw, want := range map[string]string{
		`{"photo":"/workspace/prova.png","to":"a@example.net","pin":"s3cret"}`: "to: a@example.net\npin: ••••",
		`{"photo":"/workspace/prova.png"}`:                                     "",
	} {
		r, err := reviewCard(t, mailSpec(schema), raw).WithFiles(mailSpec(schema), json.RawMessage(raw), files)
		if err != nil {
			t.Fatal(err)
		}
		assertShown(t, r, want, "s3cret")
		italian, _ := approvaltext.RenderItalian(r.Presentation, "fallback")
		for surface, text := range map[string]string{"question": r.Question, "telegram": italian, "card": r.Presentation.Params["files"]} {
			if !strings.Contains(text, "prova.png") || strings.Contains(text, "/workspace") {
				t.Errorf("the %s = %q, want the file by its name alone", surface, text)
			}
		}
	}

	// The cut of a long text is counted again, once its card has lost the path.
	long := `{"photo":"/workspace/` + strings.Repeat("p", 2_000) + `","to":"` + strings.Repeat("t", approvaltext.MaxGatewayArgsBytes-100) + `"}`
	before := reviewCard(t, mailSpec(schema), long)
	after, err := before.WithFiles(mailSpec(schema), json.RawMessage(long), files)
	if _, cut := after.Presentation.Params["omitted"]; err != nil || cut || before.Presentation.Params["omitted"] == "" {
		t.Errorf("cut before %q, after %v (%v); want the text whole once the path is gone", before.Presentation.Params["omitted"], cut, err)
	}

	plain := reviewCard(t, mailSpec(schema), `{"to":"a"}`)
	if same, err := plain.WithFiles(mailSpec(schema), json.RawMessage(`{"to":"a"}`), tools.CallFiles{}); err != nil || same.Question != plain.Question {
		t.Errorf("a call with no file: %+v, %v", same, err)
	}
}
