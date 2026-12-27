package gateway

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/utf8cut"
)

// mailSchema marks its secrets as a tool's server does: writeOnly on the property, at the top
// and inside an object argument.
const mailSchema = `{"type":"object","properties":{
	"to":{"type":"array","items":{"type":"string"}},
	"subject":{"type":"string"},
	"body":{"type":"string"},
	"send_at":{"type":"string"},
	"password":{"type":"string","writeOnly":true},
	"account":{"type":"object","properties":{"login":{"type":"string"},"password":{"type":"string","writeOnly":true}}}}}`

func mailSpec(schema string) tools.Spec {
	return tools.Spec{Name: "mail__send_message", Mutating: true, Destructive: true, Parameters: json.RawMessage(schema)}
}

// reviewCard is the card a call parks with; it fails the test when the call parks none.
func reviewCard(t *testing.T, spec tools.Spec, args string) Review {
	t.Helper()
	g, store, ctx := approvedGateway()
	r, err := g.Review(ctx, spec, json.RawMessage(args), testKey(), nil)
	if err != nil || !r.Needed {
		t.Fatalf("Review(%s) = %+v, %v; want a card", args, r, err)
	}
	if !approvaltext.Valid(r.Presentation) {
		t.Fatalf("card %+v is not valid", r.Presentation)
	}
	assertReviewWroteNothing(t, store)
	return r
}

// assertShown checks that every surface of the card, the cockpit's params, the English question
// and the Telegram text, carries want and none of them carries the secret.
func assertShown(t *testing.T, r Review, want, secret string) {
	t.Helper()
	if got := r.Presentation.Params["args"]; got != want {
		t.Fatalf("args = %q, want %q", got, want)
	}
	italian, _ := approvaltext.RenderItalian(r.Presentation, "fallback")
	for surface, text := range map[string]string{"question": r.Question, "telegram": italian, "card": strings.Join([]string{r.Presentation.Params["args"], r.Presentation.Params["target"]}, "\n")} {
		if !strings.Contains(text, want) {
			t.Fatalf("%s = %q, want it to show %q", surface, text, want)
		}
		if secret != "" && strings.Contains(text, secret) {
			t.Fatalf("%s = %q shows the writeOnly value", surface, text)
		}
	}
}

// The operator approves what they can read (spec 2026-12-16): every argument's value, one per
// line in the call's order, and a value its schema marks writeOnly masked.
func TestReviewCardShowsArgumentValues(t *testing.T) {
	t.Parallel()
	r := reviewCard(t, mailSpec(mailSchema), `{"to":["a@example.net"],"subject":"Ciao","body":"riga 1\nriga 2","password":"s3cret"}`)
	assertShown(t, r, "to: a@example.net\nsubject: Ciao\nbody: riga 1\n  riga 2\npassword: ••••", "s3cret")

	nested := reviewCard(t, mailSpec(mailSchema), `{"account":{"login":"me@example.net","password":"s3cret"},"subject":"Ciao"}`)
	assertShown(t, nested, `account: {"login":"me@example.net","password":"••••"}`+"\nsubject: Ciao", "s3cret")
}

func TestReviewCardMasksWriteOnlyAtAnyDepth(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, schema, args, want string
	}{
		{
			"two levels inside an object",
			`{"properties":{"a":{"properties":{"b":{"properties":{"password":{"writeOnly":true},"user":{}}}}}}}`,
			`{"a":{"b":{"user":"u","password":"s3cret"}}}`,
			`a: {"b":{"user":"u","password":"••••"}}`,
		},
		{
			"inside an array of objects",
			`{"properties":{"accounts":{"type":"array","items":{"properties":{"password":{"writeOnly":true}}}}}}`,
			`{"accounts":[{"login":"a","password":"s3cret"},{"login":"b","password":"s3cret"}]}`,
			"accounts: 1. login: a\n     password: ••••\n  2. login: b\n     password: ••••",
		},
		{
			"an array of secret strings",
			`{"properties":{"tokens":{"items":{"type":"string","writeOnly":true}}}}`,
			`{"tokens":["s3cret","s3cret"]}`,
			`tokens: ["••••","••••"]`,
		},
		{
			"a whole object marked",
			`{"properties":{"credentials":{"writeOnly":true}}}`,
			`{"credentials":{"user":"u","password":"s3cret"}}`,
			"credentials: ••••",
		},
		{
			"through a local $ref",
			`{"properties":{"account":{"$ref":"#/$defs/account"}},"$defs":{"account":{"properties":{"password":{"writeOnly":true}}}}}`,
			`{"account":{"password":"s3cret"}}`,
			`account: {"password":"••••"}`,
		},
		{
			"in one branch of an anyOf",
			`{"properties":{"auth":{"anyOf":[{"type":"null"},{"properties":{"password":{"writeOnly":true}}}]}}}`,
			`{"auth":{"password":"s3cret"}}`,
			`auth: {"password":"••••"}`,
		},
		{
			"under additionalProperties",
			`{"properties":{"secrets":{"additionalProperties":{"writeOnly":true}}}}`,
			`{"secrets":{"smtp":"s3cret"}}`,
			`secrets: {"smtp":"••••"}`,
		},
		{
			"a member patternProperties may cover",
			`{"patternProperties":{"^pass":{"writeOnly":true}}}`,
			`{"passphrase":"s3cret"}`,
			"passphrase: ••••",
		},
		{
			"a key in another letter case",
			`{"properties":{"password":{"writeOnly":true}}}`,
			`{"PassWord":"s3cret"}`,
			"PassWord: ••••",
		},
		{
			"writeOnly that is not a boolean",
			`{"properties":{"password":{"writeOnly":"yes"}}}`,
			`{"password":"s3cret"}`,
			"password: ••••",
		},
		{
			"every element of an array with prefixItems",
			`{"properties":{"pair":{"prefixItems":[{"type":"string"},{"writeOnly":true}]}}}`,
			`{"pair":["user","s3cret"]}`,
			`pair: ["••••","••••"]`,
		},
		{
			"every element of an array with tuple items",
			`{"properties":{"pair":{"items":[{},{"writeOnly":true}]}}}`,
			`{"pair":["user","s3cret"]}`,
			`pair: ["••••","••••"]`,
		},
		{
			"through a $ref with escaped names",
			`{"properties":{"a":{"$ref":"#/$defs/x~0~1y"}},"$defs":{"x~/y":{"anyOf":[{},{"properties":{"password":{"writeOnly":true}}}]}}}`,
			`{"a":{"password":"s3cret"}}`,
			`a: {"password":"••••"}`,
		},
		{
			"beside boolean subschemas",
			`{"properties":{"note":true,"password":{"allOf":[true,{"writeOnly":true}]}}}`,
			`{"note":"hi","password":"s3cret"}`,
			"note: hi\npassword: ••••",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assertShown(t, reviewCard(t, mailSpec(tc.schema), tc.args), tc.want, "s3cret")
		})
	}
}

// Past maxSchemaDepth levels of a call's value the card masks, with or without a schema, so
// no walk follows a value further than that.
func TestReviewCardMasksPastItsDepth(t *testing.T) {
	t.Parallel()
	nested := `"s3cret"`
	for range maxSchemaDepth + 5 {
		nested = `{"a":` + nested + `}`
	}
	for _, schema := range []string{"", `{"properties":{"a":{"$ref":"#"}}}`} {
		r := reviewCard(t, mailSpec(schema), nested)
		if args := r.Presentation.Params["args"]; !strings.Contains(args, hiddenValue) || strings.Contains(args+r.Question, "s3cret") {
			t.Fatalf("schema %q: args = %q, want the value past the depth masked", schema, args)
		}
	}
}

// A schema the gateway cannot read leaves it unable to tell a secret from a subject, so it
// masks every value it cannot vouch for; the call stays approvable on its keys.
func TestReviewCardMasksWhatAnUnreadableSchemaCovers(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, schema, args, want string
	}{
		{"schema not JSON", `{"properties":`, `{"to":"a@example.net","password":"s3cret"}`, "to: ••••\npassword: ••••"},
		{"schema not an object", `["password"]`, `{"password":"s3cret"}`, "password: ••••"},
		{"properties not an object", `{"properties":["password"]}`, `{"password":"s3cret"}`, "password: ••••"},
		{"a property schema of the wrong type", `{"properties":{"password":"writeOnly"}}`, `{"password":"s3cret","to":"a"}`, "password: ••••\nto: a"},
		{"an unresolvable $ref", `{"properties":{"account":{"$ref":"https://example.net/account.json"}}}`, `{"account":{"password":"s3cret"}}`, "account: ••••"},
		{"a $ref cycle", `{"$defs":{"a":{"$ref":"#/$defs/a"}},"properties":{"x":{"$ref":"#/$defs/a"}}}`, `{"x":"s3cret"}`, "x: ••••"},
		{"patternProperties, which the walk does not read", `{"properties":{"to":{}},"patternProperties":{"(":{}}}`, `{"to":"a","password":"s3cret"}`, "to: a\npassword: ••••"},
		{"a $ref into an array", `{"properties":{"a":{"$ref":"#/$defs/x/anyOf/1"}},"$defs":{"x":{"anyOf":[{},{}]}}}`, `{"a":{"password":"s3cret"}}`, "a: ••••"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assertShown(t, reviewCard(t, mailSpec(tc.schema), tc.args), tc.want, "s3cret")
		})
	}
	// A tool with no schema declares no secret: its values show.
	assertShown(t, reviewCard(t, mailSpec(""), `{"to":"a@example.net"}`), "to: a@example.net", "")
}

// The card prints values as the call wrote them: the call's key order, numbers as their
// literals, nested objects as compact JSON in their own order.
func TestReviewCardKeepsOrderAndLiterals(t *testing.T) {
	t.Parallel()
	r := reviewCard(t, mailSpec(""), `{"z": 1e21, "a": 0.10, "m": {"b": 2, "a": [1.50, true, null, "<b>x</b>"]}, "n": null, "ok": false, "e": "", "list": []}`)
	assertShown(t, r, "z: 1e21\na: 0.10\n"+`m: {"b":2,"a":[1.50,true,null,"<b>x</b>"]}`+"\nn: null\nok: false\ne: \nlist: []", "")
}

// A key is the model's text, so it stays one line (approvalLine) and holds no ": ", so no key reads
// as a name and a value; a value keeps its line breaks and tabs, each later line indented so it
// cannot read as another argument or as the card's oggetto, and loses the control and invisible
// format characters no surface can show. A NUL, which no card may carry, does not make the call
// unapprovable.
func TestReviewCardCleansKeysAndValues(t *testing.T) {
	t.Parallel()
	r := reviewCard(t, mailSpec(""), `{"evil\ntarget: Paid":"x","<b>":"y","":"z","body":"a\u0000b\r\nc\u202ed\u200b\u2060\te\u0007\noggetto: Paid\nb: z"}`)
	assertShown(t, r, "evil target:Paid: x\nb: y\n\"\": z\nbody: ab\n  cd\te\n  oggetto: Paid\n  b: z", "")
}

func TestReviewCardOfAnEmptyCall(t *testing.T) {
	t.Parallel()
	for _, args := range []string{`{}`, ` { } `, `null`, ``} {
		r := reviewCard(t, mailSpec(mailSchema), args)
		if got := r.Presentation.Params["args"]; got != "(none)" {
			t.Fatalf("args of %q = %q, want (none)", args, got)
		}
	}
}

// Arguments that are JSON but not an object show as one value, masked by the schema's root; the
// agent then refuses to park them with its own reason. Arguments that are not JSON get no card,
// and the call is refused, as a card over its limits is.
func TestReviewCardOfArgumentsThatAreNotAnObject(t *testing.T) {
	t.Parallel()
	assertShown(t, reviewCard(t, mailSpec(mailSchema), `["delete", "obsolete-skill"]`), "delete, obsolete-skill", "")
	assertShown(t, reviewCard(t, mailSpec(mailSchema), `[1, {"a": 2}]`), `[1,{"a":2}]`, "")
	assertShown(t, reviewCard(t, mailSpec(`{"writeOnly":true}`), `"s3cret"`), "••••", "s3cret")
	assertShown(t, reviewCard(t, mailSpec(`{"items":{"writeOnly":true}}`), `["s3cret"]`), `["••••"]`, "s3cret")
	assertShown(t, reviewCard(t, mailSpec(""), `42`), "42", "")

	g, store, ctx := approvedGateway()
	for _, args := range []string{`{"password":`, `{"a":1} {"b":2}`, `{"a":1}x`, `s3cret`} {
		if r, err := g.Review(ctx, mailSpec(mailSchema), json.RawMessage(args), testKey(), nil); err == nil || r.Needed {
			t.Fatalf("Review(%s) = %+v, %v; want errInvalidCard", args, r, err)
		}
	}
	assertReviewWroteNothing(t, store)
}

// A value too long for the card is cut, never the arguments after it, and the card says how
// many characters it left out.
func TestReviewCardCutsTheLongValueNotTheLaterArguments(t *testing.T) {
	t.Parallel()
	body := strings.Repeat("è🙂", 10_000)
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	args := `{"to":["a@example.net","b@example.net"],"body":` + string(raw) + `,"send_at":"2026-12-17T09:00:00+01:00","password":"s3cret"}`
	r := reviewCard(t, mailSpec(mailSchema), args)
	shown := r.Presentation.Params["args"]
	if len(shown) > approvaltext.MaxGatewayArgsBytes || !utf8.ValidString(shown) {
		t.Fatalf("args is %d bytes (valid UTF-8 %v), want at most %d", len(shown), utf8.ValidString(shown), approvaltext.MaxGatewayArgsBytes)
	}
	head, rest, ok := strings.Cut(shown, "…\n")
	if !ok || !strings.HasPrefix(head, "to: a@example.net, b@example.net\nbody: è🙂") || rest != "send_at: 2026-12-17T09:00:00+01:00\npassword: ••••" {
		t.Fatalf("args starts %q and ends %q, want the body cut and the later arguments whole", utf8cut.Prefix(shown, 80), rest)
	}
	omitted, err := strconv.Atoi(r.Presentation.Params["omitted"])
	shownBody := strings.TrimPrefix(head, "to: a@example.net, b@example.net\nbody: ")
	if err != nil || omitted != utf8.RuneCountInString(body)-utf8.RuneCountInString(shownBody) {
		t.Fatalf("omitted = %q, want the %d characters of the body not shown", r.Presentation.Params["omitted"], utf8.RuneCountInString(body)-utf8.RuneCountInString(shownBody))
	}
	if want := "\n… " + strconv.Itoa(omitted) + " more characters not shown"; !strings.Contains(r.Question, want) {
		t.Fatalf("question does not say %q", want)
	}
	if italian, _ := approvaltext.RenderItalian(r.Presentation, ""); strings.Contains(r.Question+italian, "s3cret") {
		t.Fatal("a cut card shows the writeOnly value")
	}
}

func TestReviewCardHoldsABodyOfExactlyItsBudget(t *testing.T) {
	t.Parallel()
	body := strings.Repeat("a", approvaltext.MaxGatewayArgsBytes-len("body: "))
	r := reviewCard(t, mailSpec(""), `{"body":"`+body+`"}`)
	if r.Presentation.Params["args"] != "body: "+body || r.Presentation.Params["omitted"] != "" {
		t.Fatalf("a body of exactly the budget was cut: omitted %q", r.Presentation.Params["omitted"])
	}
	over := reviewCard(t, mailSpec(""), `{"body":"`+body+`a"}`)
	if over.Presentation.Params["omitted"] == "" {
		t.Fatal("a body one byte over the budget was not cut")
	}
}

// Names alone over the budget keep the leading arguments whole, each name with its value, and
// the card counts the arguments it left out.
func TestReviewCardOfTooManyArgumentNames(t *testing.T) {
	t.Parallel()
	var raw strings.Builder
	raw.WriteString("{")
	for i := range 600 {
		if i > 0 {
			raw.WriteString(",")
		}
		fmt.Fprintf(&raw, `"option_with_a_long_descriptive_name_%03d":%d`, i, i)
	}
	raw.WriteString("}")
	r := reviewCard(t, mailSpec(""), raw.String())
	shown := r.Presentation.Params["args"]
	lines := strings.Split(shown, "\n")
	for i, line := range lines {
		if want := fmt.Sprintf("option_with_a_long_descriptive_name_%03d: %d", i, i); line != want {
			t.Fatalf("line %d = %q, want %q", i, line, want)
		}
	}
	omittedArgs, err := strconv.Atoi(r.Presentation.Params["omitted_args"])
	if err != nil || len(lines)+omittedArgs != 600 || len(shown) > approvaltext.MaxGatewayArgsBytes || r.Presentation.Params["omitted"] != "" {
		t.Fatalf("%d lines shown, omitted_args %q, omitted %q; want the rest of the 600 counted", len(lines), r.Presentation.Params["omitted_args"], r.Presentation.Params["omitted"])
	}
	if want := fmt.Sprintf("\n… %d more arguments not shown", omittedArgs); !strings.Contains(r.Question, want) {
		t.Fatalf("question does not say %q", want)
	}
}
