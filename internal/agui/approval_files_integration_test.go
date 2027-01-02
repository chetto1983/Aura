//go:build db_integration

package agui

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/dbtest"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/testenv"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// folderSink stands for the person's box: /workspace is a folder of this host.
type folderSink struct{ root string }

func (folderSink) Materialize(context.Context, string, []mcp.FilePart) []mcp.FileOutcome { return nil }

func (f folderSink) ReadFile(_ context.Context, path string) (mcp.FilePart, error) {
	data, err := os.ReadFile(strings.Replace(path, "/workspace", f.root, 1))
	if err != nil {
		return mcp.FilePart{}, tools.WrongFileError("there is no file at this path")
	}
	return mcp.FilePart{Name: filepath.Base(path), Data: data}, nil
}

// mailServer is a real MCP server over HTTP whose one tool sends a mail with its attachments.
type mailServer struct {
	mu   sync.Mutex
	got  []string
	tool tools.Tool
}

func (m *mailServer) calls() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.got...)
}

func newMailServer(t *testing.T, root string) *mailServer {
	t.Helper()
	m := &mailServer{}
	srv := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "mail", Version: "0"}, nil)
	destructive := true
	srv.AddTool(&sdkmcp.Tool{
		Name: "send_message", Title: "Send a message", Annotations: &sdkmcp.ToolAnnotations{DestructiveHint: &destructive},
		Meta: sdkmcp.Meta{"message_fields": []any{"subject"}, "recipient_fields": []any{"to"}},
		InputSchema: json.RawMessage(`{"type":"object","properties":{"to":{"type":"string"},"subject":{"type":"string"},
			"attachments":{"type":"array","items":{"type":"object","properties":{"content_base64":{"type":"string","contentEncoding":"base64"}}}}}}`),
	}, func(_ context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.got = append(m.got, string(req.Params.Arguments))
		return &sdkmcp.CallToolResult{Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: "sent"}}}, nil
	})
	web := httptest.NewServer(sdkmcp.NewStreamableHTTPHandler(func(*http.Request) *sdkmcp.Server { return srv }, &sdkmcp.StreamableHTTPOptions{Stateless: true}))
	t.Cleanup(web.Close)
	server := mcp.ManagedServer{Type: mcp.ServerTypeStreamableHTTP, URL: web.URL, Env: []string{"MCP_OAUTH_DISABLED=true"}}
	reg := tools.NewRegistry()
	closer, names, _, err := mcptools.MountManagedServerWithOptions(t.Context(), t.Context(), reg, "mail", server,
		mcptools.MountOptions{Egress: mcp.RuntimeEgressPolicy(false, server), Files: folderSink{root}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = closer() })
	m.tool, _ = reg.Get(names[0])
	return m
}

// dropOperations removes the operations of a conversation, as the database's owner: the app may not.
// A real server's answer has line breaks, and a stored one makes 0078's rollback fail, as it should,
// for the tests that take the whole schema down after this one.
func dropOperations(t *testing.T, convID string) {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), dbtest.MigrateURL(t, testenv.Require(t, "AURA_DB_MIGRATE_URL")))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	if _, err := conn.Exec(context.Background(), `DELETE FROM aura.idempotency_operations WHERE audit_conversation_id = $1`, convID); err != nil {
		t.Fatal(err)
	}
}

// The whole way of a file, over the real stores, a real MCP server and the cockpit's routes: the card
// shows it, its picture is served to its owner while it waits, and the accept sends that file or nothing.
func TestAFileIsShownOnItsCardAndOnlyItLeaves(t *testing.T) {
	root := t.TempDir()
	server := newMailServer(t, root) // one mount: a process has two always-loaded slots
	var drawn bytes.Buffer
	if err := png.Encode(&drawn, image.NewGray(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	photo := drawn.Bytes()
	write := func(name string, data []byte) {
		if err := os.WriteFile(filepath.Join(root, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const args = `{"to":"a@example.com","subject":"Foto","attachments":[{"content_base64":"/workspace/prova.png"},{"content_base64":"/workspace/nota.pdf"}]}`

	for name, changed := range map[string]bool{"as it was": false, "changed while the card waited": true} {
		t.Run(name, func(t *testing.T) {
			write("prova.png", photo)
			write("nota.pdf", []byte("%PDF-1.7"))
			before := len(server.calls())
			h := newParkedHTTPWith(t, false, &parkedSkill{}, []tools.Tool{server.tool},
				gatedRound(agenttest.MakeToolCall("M", server.tool.Spec().Name, args)), answerWith("F", "Fatto."))
			t.Cleanup(func() { dropOperations(t, h.convID) })
			h.run(h.userRun("manda la foto"))
			token, seq := h.cards()["M"], h.parkedSeq()

			_, list := h.get("/api/approvals")
			if !strings.Contains(list, `\"name\":\"prova.png\"`) || !strings.Contains(list, `\"mime\":\"application/pdf\"`) || strings.Contains(list, "/workspace") || strings.Contains(list, "content_base64") {
				t.Fatalf("the card = %s; want the files and no path", list)
			}
			picture := func(n string) (int, string) { return h.get("/api/approvals/" + token + "/files/" + n) }
			if code, body := picture("0"); code != http.StatusOK || body != string(photo) {
				t.Fatalf("the picture = %d, %d bytes", code, len(body))
			}
			if code, _ := picture("1"); code != http.StatusNotFound {
				t.Fatalf("a PDF = %d, want 404", code)
			}
			stranger := httptest.NewRecorder()
			h.server.Mux().ServeHTTP(stranger, httptest.NewRequestWithContext(identityctx.WithIdentityID(t.Context(), uuid.NewString()),
				http.MethodGet, "/api/approvals/"+token+"/files/0", nil))
			if stranger.Code != http.StatusNotFound {
				t.Fatalf("another person's picture = %d, want 404", stranger.Code)
			}

			if changed {
				write("prova.png", append(bytes.Clone(photo), 0))
				if code, _ := picture("0"); code != http.StatusConflict {
					t.Fatalf("the picture of a changed file = %d, want 409", code)
				}
			}
			if code, body := h.resolve(token, askuser.ActionAccept); code != http.StatusOK {
				t.Fatalf("accept = %d %s", code, body)
			}
			if code, _ := picture("0"); code != http.StatusNotFound {
				t.Fatalf("the picture of a decided card = %d, want 404", code)
			}
			h.run(h.continueRun())
			sent, status := server.calls()[before:], h.statuses(seq)["M"]
			reqs := h.client.RecordedRequests()
			answer := strings.Join(toolMessages(reqs[len(reqs)-1], "M"), "")
			if changed {
				if len(sent) != 0 || status != toolapprovals.StatusNotRun || !strings.Contains(answer, "the file changed after it was approved; nothing was sent") {
					t.Fatalf("sent %d, record %s, the model read %q; want nothing sent, and said", len(sent), status, answer)
				}
			} else if len(sent) != 1 || status != toolapprovals.StatusDone || !strings.Contains(sent[0], base64.StdEncoding.EncodeToString(photo)) {
				t.Fatalf("sent %.300v, record %s; want the photo once", sent, status)
			}

			decided, err := h.records.DecidedBetween(context.Background(), localIdentityID, time.Now().Add(-time.Minute), time.Now().Add(time.Minute))
			if err != nil {
				t.Fatal(err)
			}
			decided = slices.DeleteFunc(decided, func(d toolapprovals.Decided) bool { return d.ConversationID != h.convID })
			if len(decided) != 1 || len(decided[0].Files) != 2 || decided[0].Files[0].Name != "prova.png" || strings.Contains(decided[0].Details+decided[0].Brief, "/workspace") {
				t.Fatalf("the history = %+v; want this card with the files and no path", decided)
			}
			var bytesKept int
			if err := h.pool.QueryRow(ownerCtx(), `SELECT count(*) FROM aura.tool_invocations WHERE conversation_id = $1 AND position($2 in to_jsonb(tool_invocations)::text) > 0`,
				h.convID, base64.StdEncoding.EncodeToString(photo)[:40]).Scan(&bytesKept); err != nil || bytesKept != 0 {
				t.Fatalf("%d ledger rows hold the file's bytes (%v)", bytesKept, err)
			}
		})
	}
}
