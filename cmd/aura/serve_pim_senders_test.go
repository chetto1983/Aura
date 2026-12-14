package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
)

const pimListing = `{"accounts":[
  {"accountId":"t__lavoro","provider":"imap","displayName":"tecnico","email":"tecnico@example.com"},
  {"accountId":"t__calendario","provider":"ics","displayName":"Ferie"}]}`

// pimTool is one tool the bridge mounted from the PIM recipe. It records every call's raw
// arguments and answers each with the same text.
type pimTool struct {
	tool, answer string
	calls        []json.RawMessage
}

func (p *pimTool) Spec() tools.Spec {
	return tools.Spec{Name: "calendar__" + p.tool, TrustedRecipeSource: "recipe:calendar", TrustedRecipeTool: p.tool}
}

func (p *pimTool) Execute(ctx context.Context, args json.RawMessage) (tools.ToolResult, error) {
	p.calls = append(p.calls, args)
	return tools.NewResult(ctx, p.answer)
}

// The PIM's list_accounts names each account's sending address (aura-pim-mcp #4). An account it
// does not list is unknown; one it lists without an address is known, with none.
func TestTheSenderIsReadFromTheAccountListing(t *testing.T) {
	cases := []struct {
		account, address string
		known            bool
	}{
		{"t__lavoro", "tecnico@example.com", true},
		{"t__calendario", "", true},
		{"t__inventato", "", false},
	}
	for _, tc := range cases {
		address, known, err := senderIn(pimListing, tc.account)
		if err != nil || address != tc.address || known != tc.known {
			t.Errorf("%s: senderIn = %q, %v, %v", tc.account, address, known, err)
		}
	}
	if _, _, err := senderIn("not json", "t__lavoro"); err == nil {
		t.Fatal("an unreadable listing must be an error, not an unknown account")
	}
}

func TestSendingAddressUsesListAccountsTool(t *testing.T) {
	accounts := &pimTool{tool: "list_accounts", answer: pimListing}
	reg := tools.NewRegistry()
	reg.Register(accounts)
	senders := pimSenders{reg: reg, runDir: t.TempDir(), previewCap: 4096}

	address, known, err := senders.SendingAddress(context.Background(), "t__lavoro")
	if err != nil || !known || address != "tecnico@example.com" {
		t.Fatalf("SendingAddress = %q, %v, %v; want tecnico@example.com", address, known, err)
	}
	if len(accounts.calls) != 1 || string(accounts.calls[0]) != `{}` {
		t.Fatalf("list_accounts calls = %s, want one call with {}", accounts.calls)
	}

	unmounted := pimSenders{reg: tools.NewRegistry(), runDir: t.TempDir(), previewCap: 4096}
	if _, _, err := unmounted.SendingAddress(context.Background(), "t__lavoro"); err == nil || !strings.Contains(err.Error(), "list_accounts") {
		t.Fatalf("SendingAddress with no list_accounts mounted = %v, want an error naming it", err)
	}
}

// The operator reads what a missing list_accounts means, with the missing tool kept as its cause.
func TestNoListAccountsMeansEmailIsNotConnected(t *testing.T) {
	_, err := pimAccountListing(context.Background(), tools.NewRegistry())
	if err == nil || !strings.HasPrefix(err.Error(), "email is not connected") || !errors.Is(err, errListAccountsNotMounted) {
		t.Fatalf("pimAccountListing with no list_accounts mounted = %v, want email is not connected", err)
	}
}
