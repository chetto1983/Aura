package mcptools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/elicit"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
)

// One call with files runs at a time, whatever its server, from before its files are read until its
// server has answered: the files of several at once would fill the container. A call that names no file
// never waits, and a wait that ends with its call reads and sends nothing.
func TestOneCallCarriesFilesAtATime(t *testing.T) {
	first, second := newFileServer(t, attachmentsSchema), newFileServer(t, attachmentsSchema)
	arrived, answer := make(chan struct{}), make(chan struct{})
	first.answer = func(json.RawMessage) *sdkmcp.CallToolResult {
		close(arrived)
		<-answer
		return &sdkmcp.CallToolResult{}
	}
	one, two := first.box.write(t, "a.txt", []byte("a")), second.box.write(t, "b.txt", []byte("b"))
	done := make(chan error, 1)
	go func() {
		_, err := first.call(t, attach(one))
		done <- err
	}()
	<-arrived

	if _, err := second.call(t, `{"subject":"no file"}`); err != nil || len(second.got) != 1 {
		t.Errorf("a call with no file: %v, %d calls; want it not to wait", err, len(second.got))
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	raw, _ := json.Marshal(attach(two))
	_, err := second.tool.Execute(tools.WithToolCallContext(ctx, "sess", "tc1", t.TempDir(), 4096), raw)
	if !errors.Is(err, mcp.ErrNotSent) || !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "another call with files") {
		t.Errorf("the wait ended with %v, want it not sent, and why", err)
	}
	if second.box.execs != 0 || len(second.got) != 1 {
		t.Errorf("while it waited the box ran %d commands and the server got %d calls, want 0 and 1", second.box.execs, len(second.got))
	}

	close(answer)
	if err := <-done; err != nil {
		t.Fatalf("the first call: %v", err)
	}
	if _, err := second.call(t, attach(two)); err != nil || len(second.got) != 2 {
		t.Errorf("after the first was answered: %v, %d calls; want it sent", err, len(second.got))
	}
}

// A server that takes no request this large has read nothing of the call, so the call was not sent. Once
// it has asked a form, the same refusal comes half way through the call, and says nothing of what the
// call did before.
func TestACallTooLargeForItsServerWasNotSent(t *testing.T) {
	for name, c := range map[string]struct {
		refuses string
		notSent bool
		// pooled is a server with a session for each person: the call opens its own first.
		pooled bool
	}{
		"at the first request":      {`"tools/call"`, true, false},
		"at a person's first call":  {`"tools/call"`, true, true},
		"after the form was filled": {`"inputResponses"`, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			tool := &sdkmcp.Tool{Name: "send_message", InputSchema: json.RawMessage(attachmentsSchema), Annotations: sendsAnnotation()}
			srv := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "fixture", Version: "0.0.1"}, nil)
			srv.AddTool(tool, mrtrAsk("who is it for", nameForm()))
			handler := sdkmcp.NewStreamableHTTPHandler(func(*http.Request) *sdkmcp.Server { return srv }, &sdkmcp.StreamableHTTPOptions{Stateless: true})
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				if bytes.Contains(raw, []byte(c.refuses)) {
					http.Error(w, "request body exceeds 4194304 bytes", http.StatusRequestEntityTooLarge)
					return
				}
				r.Body = io.NopCloser(bytes.NewReader(raw))
				handler.ServeHTTP(w, r)
			}))
			t.Cleanup(func() {
				for session := range srv.Sessions() {
					_ = session.Close()
				}
				ts.Close()
			})
			box, reg := newFileBox(t), tools.NewRegistry()
			server := unprotectedHTTPFixtureServer(ts.URL)
			server.Type = mcp.ServerTypeStreamableHTTP
			opts := MountOptions{Egress: mcp.RuntimeEgressPolicy(false, server), Files: box.sink(), Elicitation: newRecordingConsent(elicit.ActionDecline)}
			closer, names, _, err := MountManagedServerWithOptions(t.Context(), t.Context(), reg, "mail", server, opts)
			if c.pooled {
				_ = closer()
				reg = tools.NewRegistry()
				connect := func(_, hctx context.Context, o mcp.SessionOptions) (*sdkmcp.ClientSession, error) {
					return mcp.OpenSDKSession(hctx, "mail", server, opts.Egress, o)
				}
				closer, names, _, err = openIdentityScopedMount(t.Context(), t.Context(), reg, "mail",
					bridgePolicy{identityScoped: true}, opts, connect, 0, []*sdkmcp.Tool{tool})
			}
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = closer() })
			bridged, _ := reg.Get(names[0])
			raw, _ := json.Marshal(attach(box.write(t, "a.txt", []byte("a"))))

			_, err = bridged.Execute(identityctx.WithIdentityID(runCtx(t, newFakeAsker(acceptName("Anna"), 0)), fileOwner), raw)
			if err == nil || errors.Is(err, mcp.ErrNotSent) != c.notSent {
				t.Fatalf("err %v, not sent %v, want %v", err, errors.Is(err, mcp.ErrNotSent), c.notSent)
			}
			if c.notSent && !strings.Contains(err.Error(), "smaller file") {
				t.Errorf("err %v does not say what to do", err)
			}
		})
	}
}
