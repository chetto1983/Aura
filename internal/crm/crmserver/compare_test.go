//go:build db_integration

package crmserver_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

func parse(t *testing.T, raw string) any {
	t.Helper()
	var value any
	if err := decode([]byte(raw), &value); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	return value
}

// A replay that cannot fail proves nothing.
func TestCompareAllSeesWhatDiffers(t *testing.T) {
	const recorded = `{"content":[{"type":"text","text":"{\"total\":10.0,\"items\":[{\"a\":1,\"b\":null}]}"}],"structuredContent":{"total":10.0}}`
	roundsTotals := func(files ...string) []difference {
		return []difference{{reason: "R7", files: files, settle: func(want, got *answer) {
			for _, side := range []*answer{want, got} {
				side.Value.(map[string]any)["structuredContent"] = nil
			}
		}}}
	}
	for name, test := range map[string]struct {
		got      string
		failed   bool
		err      error
		accepted []difference
		want     []string // one word of each problem; none is a replay that passes
	}{
		"the same, written otherwise": {got: `{"structuredContent":{"total":10},"content":[{"text":"{\"items\":[{\"b\":null,\"a\":1}],\"total\":10}","type":"text"}]}`},
		"another number in the text":  {got: strings.Replace(recorded, `10.0,`, `10.1,`, 1), want: []string{"answer.content[0].text.total"}},
		"a name missing":              {got: strings.Replace(recorded, `,\"b\":null`, ``, 1), want: []string{"items[0].b: missing"}},
		"a name too many":             {got: strings.Replace(recorded, `\"a\":1`, `\"a\":1,\"c\":2`, 1), want: []string{"items[0].c: not in the recording"}},
		"an entry missing":            {got: strings.Replace(recorded, `{\"a\":1,\"b\":null}`, ``, 1), want: []string{"0 entries, want 1"}},
		"another kind of value":       {got: strings.Replace(recorded, `:10.0}`, `:"10.0"}`, 1), want: []string{"structuredContent.total"}},
		"a refusal instead":           {got: recorded, failed: true, want: []string{"is_error"}},
		"no answer":                   {err: errors.New("404"), want: []string{"was not compared"}},
		"accepted":                    {got: strings.Replace(recorded, `:10.0}`, `:11}`, 1), accepted: roundsTotals("records/*")},
		"accepted for nothing":        {got: recorded, accepted: roundsTotals("records/*"), want: []string{"explains nothing"}},
		"accepted elsewhere":          {got: strings.Replace(recorded, `:10.0}`, `:11}`, 1), accepted: roundsTotals("filters/*"), want: []string{"structuredContent.total"}},
	} {
		t.Run(name, func(t *testing.T) {
			questions := map[string]question{"records/one": {Call: "get", Arguments: json.RawMessage(`{}`), Answer: parse(t, recorded)}}
			problems := compareAll(questions, test.accepted, func(question) (answer, error) {
				if test.err != nil {
					return answer{}, test.err
				}
				return answer{IsError: test.failed, Value: parse(t, test.got)}, nil
			})
			if len(problems) != len(test.want) {
				t.Fatalf("problems = %q, want %q", problems, test.want)
			}
			for i, want := range test.want {
				if !strings.Contains(problems[i], want) {
					t.Errorf("problem %q, want %q in it", problems[i], want)
				}
			}
		})
	}
	if problems := compareAll(nil, nil, nil); !slices.Equal(problems, []string{"no recorded answer to compare"}) {
		t.Errorf("an empty folder: %q", problems)
	}
}

func TestReadToolAnswer(t *testing.T) {
	for body, want := range map[string]string{
		"event: message\ndata: {\"result\":{\"isError\":true,\"content\":[]}}\n\n": `true {"content":[]}`,
		`{"result":{"content":[{"text":"data: x"}]}}`:                              `false {"content":[{"text":"data: x"}]}`,
		`{"error":{"code":-32602}}`:                                                `true {"error":{"code":-32602}}`,
		`{}`:                                                                       "error",
		`<html>`:                                                                   "error",
	} {
		got := "error"
		if read, err := readToolAnswer([]byte(body)); err == nil {
			value, _ := json.Marshal(read.Value)
			got = map[bool]string{true: "true ", false: "false "}[read.IsError] + string(value)
		}
		if got != want {
			t.Errorf("%s: %s, want %s", body, got, want)
		}
	}
}
