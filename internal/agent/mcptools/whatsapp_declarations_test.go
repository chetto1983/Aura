package mcptools

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/mcp"
)

// declaredTool is what Aura must read of one WhatsApp tool: its tier, whom a call reaches and what
// of its text a person may correct.
type declaredTool struct {
	mutating, destructive, message bool
	recipients, text               []string
}

// whatsAppTools holds the tier and the recipients Aura's own tables gave each tool until 2026-12-23
// (bridge_risk.go and internal/consent/destinations.go), and the text its draft card let a person
// edit, less the recipient. The server declares them now, and a new image must keep them.
var whatsAppTools = map[string]declaredTool{
	"list_chats":                 {},
	"list_messages":              {},
	"search_contacts":            {},
	"get_contact":                {},
	"get_chat":                   {},
	"get_contact_chats":          {},
	"get_direct_chat_by_contact": {},
	"get_last_interaction":       {},
	"get_message_context":        {},
	// A read although it warms the bridge's media cache: a view may call read-only tools only
	// (CallForView), and this one exists so that a view can show a photo.
	"get_media_data":     {},
	"download_media":     {mutating: true},
	"send_message":       {mutating: true, destructive: true, message: true, recipients: []string{"recipient"}, text: []string{"message"}},
	"send_file":          {mutating: true, destructive: true, message: true, recipients: []string{"recipient"}},
	"send_audio_message": {mutating: true, destructive: true, message: true, recipients: []string{"recipient"}},
	"send_reaction":      {mutating: true, destructive: true, message: true, recipients: []string{"recipient"}},
}

// deployedWhatsAppTools is the tools/list answer of the image compose.yaml pins, as captured from it.
// The live tier compares a running image with this file (internal/mcp).
func deployedWhatsAppTools(t *testing.T) []*sdkmcp.Tool {
	t.Helper()
	raw, err := os.ReadFile("testdata/whatsapp_tools_list.json")
	if err != nil {
		t.Fatal(err)
	}
	var listed []*sdkmcp.Tool
	if err := json.Unmarshal(raw, &listed); err != nil {
		t.Fatal(err)
	}
	return listed
}

func whatsAppPolicy() bridgePolicy {
	return managedBridgePolicy(mcp.ManagedServer{Source: "recipe:whatsapp", Trust: mcp.ManagedTrust{Class: mcp.TrustTrustedRecipe}})
}

func TestTheWhatsAppServerDeclaresWhatAurasTablesSaid(t *testing.T) {
	t.Parallel()
	listed := deployedWhatsAppTools(t)
	if len(listed) != len(whatsAppTools) {
		t.Errorf("the image lists %d tools, want the %d below", len(listed), len(whatsAppTools))
	}
	for name, policy := range map[string]bridgePolicy{"as mounted": whatsAppPolicy(), "with no table of Aura's": {}} {
		for _, tool := range listed {
			want, known := whatsAppTools[tool.Name]
			spec := specFromToolDefWithPolicy("whatsapp", tool, policy)
			got := declaredTool{spec.Mutating, spec.Destructive, spec.DeclaresMessage, spec.RecipientFields, spec.MessageFields}
			if !known || got.mutating != want.mutating || got.destructive != want.destructive || got.message != want.message ||
				!slices.Equal(got.recipients, want.recipients) || !slices.Equal(got.text, want.text) {
				t.Errorf("%s, %s: Aura reads %+v, want %+v", tool.Name, name, got, want)
			}
		}
	}
}

// The tool-search corpus holds the same tools in the bridge's own words.
func TestTheToolCorpusHoldsTheDeployedWhatsAppTools(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../tools/testdata/deferred_manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	type entry struct {
		Name                 string
		Summary, Description string
		Parameters           any
	}
	var corpus []entry
	if err := json.Unmarshal(raw, &corpus); err != nil {
		t.Fatal(err)
	}
	for _, tool := range deployedWhatsAppTools(t) {
		spec := specFromToolDefWithPolicy("whatsapp", tool, whatsAppPolicy())
		want := entry{Name: spec.Name, Summary: spec.Summary, Description: spec.Description}
		if err := json.Unmarshal(spec.Parameters, &want.Parameters); err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(corpus, func(e entry) bool { return e.Name == spec.Name })
		if i < 0 || !reflect.DeepEqual(corpus[i], want) {
			t.Errorf("%s: the corpus does not hold what the deployed image serves", spec.Name)
		}
	}
}

