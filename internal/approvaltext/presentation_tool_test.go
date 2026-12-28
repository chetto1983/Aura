package approvaltext

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"
	"unicode/utf8"
)

func gatewayCard() Presentation {
	return Presentation{Key: GatewayKey, Params: map[string]string{
		"tool": "skill_manage", "risk": "destructive", "args": "action, name", "target": "Skill obsoleta",
	}}
}

func TestToolApprovalContextRoundTrips(t *testing.T) {
	t.Parallel()
	raw, err := ToolApprovalContext("skill_manage", gatewayCard())
	if err != nil {
		t.Fatalf("ToolApprovalContext: %v", err)
	}
	if !IsToolApproval(raw) {
		t.Fatalf("IsToolApproval(%s) = false, want true", raw)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("context is not an object: %v", err)
	}
	if RootString(fields, "tool") != "skill_manage" {
		t.Fatalf("tool = %q, want skill_manage", RootString(fields, "tool"))
	}
	// The card is the host's: the stored one is trusted.
	got, ok := FromContext(raw)
	if !ok || got.Key != GatewayKey || !maps.Equal(got.Params, gatewayCard().Params) {
		t.Fatalf("FromContext = %+v, %v, want the stored gateway card", got, ok)
	}
	// WithoutPresentation is the model-context path: it never keeps a stored card.
	stripped, err := WithoutPresentation(raw)
	if err != nil {
		t.Fatalf("WithoutPresentation: %v", err)
	}
	if _, ok := FromContext(stripped); ok {
		t.Fatal("WithoutPresentation kept a tool_approval card")
	}
}

func TestToolApprovalContextRejectsInvalidPresentation(t *testing.T) {
	t.Parallel()
	unknownParam := gatewayCard()
	unknownParam.Params["body"] = "secret"
	oversized := gatewayCard()
	oversized.Params["args"] = strings.Repeat("a", MaxGatewayArgsBytes+1)
	for name, p := range map[string]Presentation{
		"unknown key":      {Key: "approval.forged", Params: map[string]string{"tool": "x"}},
		"no params":        {Key: GatewayKey},
		"missing required": {Key: GatewayKey, Params: map[string]string{"tool": "x", "risk": "destructive"}},
		"unknown param":    unknownParam,
		"oversized param":  oversized,
	} {
		t.Run(name, func(t *testing.T) {
			if Valid(p) {
				t.Fatalf("Valid(%+v) = true", p)
			}
			if raw, err := ToolApprovalContext("skill_manage", p); err == nil {
				t.Fatalf("ToolApprovalContext accepted an invalid card: %s", raw)
			}
		})
	}
	if raw, err := ToolApprovalContext("", gatewayCard()); err == nil {
		t.Fatalf("ToolApprovalContext accepted an empty tool: %s", raw)
	}
	// A stored card that is not valid is not trusted either.
	forged := json.RawMessage(`{"type":"tool_approval","tool":"x","approval_presentation":{"key":"approval.forged","params":{"a":"b"}}}`)
	if _, ok := FromContext(forged); ok {
		t.Fatal("FromContext trusted an invalid stored card")
	}
}

func TestIsToolApprovalReadsTheExactKey(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]bool{
		`{"type":"tool_approval"}`:                          true,
		`{"TYPE":"tool_approval"}`:                          false,
		`{"type":"Tool_Approval"}`:                          false,
		`{"type":"gateway_approval"}`:                       false,
		`{"type":["tool_approval"]}`:                        false,
		`not json`:                                          false,
		`{"tool":"x","type":"other"}`:                       false,
		`{"tool":"x","type":"tool_approval","tier":"high"}`: true,
	} {
		if got := IsToolApproval(json.RawMessage(raw)); got != want {
			t.Errorf("IsToolApproval(%s) = %v, want %v", raw, got, want)
		}
	}
}

func TestBriefPerKey(t *testing.T) {
	t.Parallel()
	noTarget := gatewayCard()
	delete(noTarget.Params, "target")
	for name, tc := range map[string]struct {
		p    Presentation
		want string
	}{
		"gateway with target": {gatewayCard(), "(args: action, name) on Skill obsoleta"},
		"gateway":             {noTarget, "(args: action, name)"},
		"gateway values": {Presentation{Key: GatewayKey, Params: map[string]string{
			"tool": "mail__send_message", "risk": "destructive", "args": "to: a@example.net\nbody: riga 1\n  riga 2",
		}}, "(args: to: a@example.net; body: riga 1 riga 2)"},
		"gateway, the target alone": {Presentation{Key: GatewayKey, Params: map[string]string{
			"tool": "crm__delete-company-tool", "risk": "destructive", "args": "", "target": "azienda «Rossi»",
		}}, "on azienda «Rossi»"},
		"shell": {Presentation{Key: ShellKey, Params: map[string]string{
			"cwd": "/workspace/proj", "command": "rm -rf build\necho done", "digest": "abc",
		}}, "`rm -rf build` in /workspace/proj"},
		"plugin install":    {Presentation{Key: PluginInstallKey, Params: cardParams(PluginInstallKey, "plugin", "acme-tools")}, "plugin acme-tools"},
		"plugin remove":     {Presentation{Key: PluginRemoveKey, Params: cardParams(PluginRemoveKey, "plugin", "acme-tools")}, "plugin acme-tools"},
		"task cancel":       {Presentation{Key: TaskCancelKey, Params: cardParams(TaskCancelKey, "task", "019f9349")}, "cancel of task 019f9349"},
		"retired scheduled": {Presentation{Key: "approval.scheduled.task", Params: map[string]string{"task": "019f9349", "kind": "agent_job"}}, ""},
		"invalid":           {Presentation{Key: GatewayKey, Params: map[string]string{"tool": "x"}}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			if got := Brief(tc.p); got != tc.want {
				t.Fatalf("Brief = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestBriefIsBoundedOnARuneBoundary(t *testing.T) {
	t.Parallel()
	long := Presentation{Key: ShellKey, Params: map[string]string{
		"cwd": "/workspace", "command": strings.Repeat("è", 300), "digest": "abc",
	}}
	got := Brief(long)
	if n := utf8.RuneCountInString(got); n != maxBriefRunes {
		t.Fatalf("Brief has %d runes, want %d", n, maxBriefRunes)
	}
	if !utf8.ValidString(got) || !strings.HasSuffix(got, "…") || !strings.HasPrefix(got, "`èèè") {
		t.Fatalf("Brief = %q, want a valid prefix cut with an ellipsis", got)
	}
}

// cardParams fills every line of a line card, the subject line with value.
func cardParams(key, subject, value string) map[string]string {
	card, _ := cardFor(key)
	params := map[string]string{"digest": "abc"}
	for _, line := range card.lines {
		params[line.param] = "line"
	}
	params[subject] = value
	return params
}

func TestCardDetailsIsWhatTheGatewayCardShowed(t *testing.T) {
	t.Parallel()
	stored := func(p Presentation) json.RawMessage {
		raw, err := ToolApprovalContext("tool", p)
		if err != nil {
			t.Fatalf("ToolApprovalContext: %v", err)
		}
		return raw
	}
	multiline := Presentation{Key: GatewayKey, Params: map[string]string{
		"tool": "mail__send_message", "risk": "external_send", "args": "to: me@example.com\nbody: ciao\n  è tutto\npassword: ••••",
	}}
	none := Presentation{Key: GatewayKey, Params: map[string]string{"tool": "t", "risk": "r", "args": "(none)"}}
	fitted := Presentation{Key: GatewayKey, Params: map[string]string{
		"tool": "t", "risk": "r", "args": "to: me@example.com\nbody: ciao…", "omitted": "120", "omitted_args": "1",
	}}
	malformed := Presentation{Key: GatewayKey, Params: map[string]string{
		"tool": "t", "risk": "r", "args": "name: x", "omitted": "-3", "omitted_args": "many",
	}}
	shell := Presentation{Key: ShellKey, Params: map[string]string{"cwd": "/workspace", "command": "rm -rf x", "digest": "abc"}}
	forged, err := json.Marshal(map[string]any{"type": "ask_user", "approval_presentation": multiline})
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		raw  json.RawMessage
		want FittedArgs
	}{
		"a gateway card":                   {stored(multiline), FittedArgs{Text: multiline.Params["args"]}},
		"a gateway card with no arguments": {stored(none), FittedArgs{}},
		"a gateway card cut to fit": {stored(fitted), FittedArgs{
			Text: "to: me@example.com\nbody: ciao…", OmittedChars: 120, OmittedArgs: 1,
		}},
		"a card that names its target": {stored(Presentation{Key: GatewayKey, Params: map[string]string{
			"tool": "board", "risk": "destructive", "args": "action: delete", "target": "Fattura · Done",
		}}), FittedArgs{Text: "Fattura · Done\naction: delete"}},
		"a target and no arguments": {stored(Presentation{Key: GatewayKey, Params: map[string]string{
			"tool": "crm__delete-company-tool", "risk": "destructive", "args": "", "target": "azienda «Rossi»",
		}}), FittedArgs{Text: "azienda «Rossi»"}},
		"a target of a call with no arguments": {stored(Presentation{Key: GatewayKey, Params: map[string]string{
			"tool": "t", "risk": "r", "args": "(none)", "target": "tutto",
		}}), FittedArgs{Text: "tutto"}},
		"a card whose counts are not counts":  {stored(malformed), FittedArgs{Text: "name: x"}},
		"another card":                        {stored(shell), FittedArgs{}},
		"a card in a context of another type": {forged, FittedArgs{}},
		"a context that is not JSON":          {json.RawMessage(`{not json`), FittedArgs{}},
		"no context":                          {nil, FittedArgs{}},
		"a card that is not valid":            {json.RawMessage(`{"type":"tool_approval","approval_presentation":{"key":"approval.gateway.mutation","params":{"args":"x"}}}`), FittedArgs{}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := CardDetails(tc.raw); got != tc.want {
				t.Fatalf("CardDetails = %+v, want %+v", got, tc.want)
			}
		})
	}
}
