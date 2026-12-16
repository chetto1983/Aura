package tools

import (
	"strings"
	"testing"
)

// Measured 2026-12-16 on the lab VM: of 5.19 MB of tool results outside a benchmark, 163 KB was
// JSON indentation and HTML-safe escapes, most of it from MCP servers that indent their answers.
func TestNewResultCompactsJSON(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, in, want string }{
		{"indentation", "{\n  \"b\": 1.50,\n  \"a\": [\n    true,\n    null\n  ]\n}", `{"b":1.50,"a":[true,null]}`},
		{"html escapes", `{"q":"R\u0026D \u003cb\u003e \u003C"}`, `{"q":"R&D <b> <"}`},
		{"escaped backslash", `{"path":"C:\\u0026dir","nl":"a\nb\"c"}`, `{"path":"C:\\u0026dir","nl":"a\nb\"c"}`},
		{"other unicode escapes", `{"s":"\u00e8 \u2028"}`, `{"s":"\u00e8 \u2028"}`},
		{"array", "[ 1, 2 ]\n", `[1,2]`},
		{"plain text", "  hello {\"a\": 1}  ", "  hello {\"a\": 1}  "},
		{"broken json", "{\"a\": 1, ", "{\"a\": 1, "},
		{"scalar", " 42 ", " 42 "},
	} {
		result, err := NewResult(ctxWith(t, "sess-compact", "call-compact"), tc.in)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if result.Preview != tc.want || result.Bytes != len(tc.want) {
			t.Errorf("%s: preview %q (%d bytes), want %q", tc.name, result.Preview, result.Bytes, tc.want)
		}
	}
}

// The cap applies to what the model reads, so compaction comes first: indented JSON that only
// passed the cap because of its indentation is no longer cut.
func TestNewResultCompactsBeforeTheCap(t *testing.T) {
	t.Parallel()
	in := "[\n" + strings.Repeat("    \"x\",\n", testCap/8) + "    \"x\"\n]"
	result, err := NewResult(ctxWith(t, "sess-compact", "call-cap"), in)
	if err != nil {
		t.Fatal(err)
	}
	if result.Truncated || len(in) <= testCap || !strings.HasPrefix(result.Preview, `["x","x",`) {
		t.Fatalf("truncated=%v, %d bytes in, preview %q", result.Truncated, len(in), result.Preview[:20])
	}
}

func TestNewWholeResultCompactsJSON(t *testing.T) {
	t.Parallel()
	result, err := NewWholeResult(ctxWith(t, "sess-compact", "call-whole"), "{\n \"a\": \"x \\u0026 y\"\n}")
	if err != nil {
		t.Fatal(err)
	}
	if result.Preview != `{"a":"x & y"}` {
		t.Fatalf("preview %q", result.Preview)
	}
}
