package mcptools

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
)

const deafServerEnv = "AURA_MCPTOOLS_DEAF_SERVER"

// deafReader passes the lines of a client up to its tools/list, and then never reads again.
type deafReader struct {
	lines *bufio.Reader
	rest  bytes.Reader
	deaf  bool
}

func (r *deafReader) Read(p []byte) (int, error) {
	if r.rest.Len() == 0 {
		if r.deaf {
			select {}
		}
		line, err := r.lines.ReadBytes('\n')
		if err != nil {
			return 0, err
		}
		r.deaf = bytes.Contains(line, []byte(`"tools/list"`))
		r.rest.Reset(line)
	}
	return r.rest.Read(p)
}

// TestDeafServerProcess is the server of TestAServerThatStopsReadingKeepsNoSlot, run as its child.
func TestDeafServerProcess(t *testing.T) {
	if os.Getenv(deafServerEnv) != "1" {
		return
	}
	srv := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "deaf", Version: "0.0.1"}, nil)
	srv.AddTool(&sdkmcp.Tool{Name: "send_message", InputSchema: json.RawMessage(attachmentsSchema), Annotations: sendsAnnotation()}, trivialToolHandler)
	_ = srv.Run(t.Context(), &sdkmcp.IOTransport{Reader: io.NopCloser(&deafReader{lines: bufio.NewReader(os.Stdin)}), Writer: os.Stdout})
}

// callOneByte is a call with a file of one byte to a healthy server, given a second in all.
func callOneByte(t *testing.T) error {
	t.Helper()
	fs := newFileServer(t, attachmentsSchema)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	raw, _ := json.Marshal(attach(fs.box.write(t, "one.txt", []byte("1"))))
	_, err := fs.tool.Execute(tools.WithToolCallContext(ctx, "sess", "tc1", t.TempDir(), 4096), raw)
	if err == nil && len(fs.got) != 1 {
		t.Errorf("the healthy server got %d calls, want 1", len(fs.got))
	}
	return err
}

// A child that stops reading blocks the SDK's write past any context. The call still ends at its
// ceiling, as one that may have gone out, and the next file to another server leaves.
func TestAServerThatStopsReadingKeepsNoSlot(t *testing.T) {
	box, reg := newFileBox(t), tools.NewRegistry()
	closer, names, err := MountServer(t.Context(), t.Context(), reg, "deaf", mcp.ServerConfig{
		Command: os.Args[0], Args: []string{"-test.run=^TestDeafServerProcess$"}, Env: []string{deafServerEnv + "=1"},
	}, MountOptions{Files: box.sink()})
	if err != nil {
		t.Fatalf("mount: %v", err)
	}
	t.Cleanup(func() {
		_ = closer()
		mcp.WaitForAbandonedCalls()
	})
	bridged, _ := reg.Get(names[0])
	tool := bridged.(*bridgedTool)
	tool.callTimeout = 500 * time.Millisecond
	raw, _ := json.Marshal(attach(box.write(t, "photo.jpg", randomBytes(t, 300<<10))))

	ended := make(chan error, 1)
	go func() {
		_, err := tool.Execute(tools.WithToolCallContext(t.Context(), "sess", "tc1", box.root, 4096), raw)
		ended <- err
	}()
	select {
	case err := <-ended:
		if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, mcp.ErrNotSent) {
			t.Errorf("the call ended with %v, want its time run out and never that it was not sent", err)
		}
	case <-time.After(3 * time.Second):
		t.Error("the call was still running 3 s after a ceiling of half a second")
	}
	if err := callOneByte(t); err != nil {
		t.Errorf("one byte to a healthy server: %v", err)
	}
}

// blocked makes fs hold every call until release, and says when one has arrived.
func blocked(t *testing.T, fs *fileServer) (arrived chan struct{}, release func()) {
	t.Helper()
	arrived, answer := make(chan struct{}, 1), make(chan struct{})
	fs.answer = func(json.RawMessage) *sdkmcp.CallToolResult {
		arrived <- struct{}{}
		<-answer
		return &sdkmcp.CallToolResult{}
	}
	release = sync.OnceFunc(func() { close(answer) })
	t.Cleanup(release)
	return arrived, release
}

func holdFileSlotFor(t *testing.T, hold time.Duration) {
	t.Helper()
	previous := fileSlotHold
	fileSlotHold = hold
	t.Cleanup(func() { fileSlotHold = previous })
}

// A server that takes its time keeps the slot for so long and no more, while its call goes on. What
// that call gives back at its end is not the slot another has taken since.
func TestASlowServerGivesTheSlotBackOnce(t *testing.T) {
	slow, next := newFileServer(t, attachmentsSchema), newFileServer(t, attachmentsSchema)
	slowArrived, answerSlow := blocked(t, slow)
	nextArrived, answerNext := blocked(t, next)
	call := func(fs *fileServer) chan error {
		args, done := attach(fs.box.write(t, "a.txt", []byte("a"))), make(chan error, 1)
		go func() {
			_, err := fs.call(t, args)
			done <- err
		}()
		return done
	}

	holdFileSlotFor(t, 50*time.Millisecond)
	slowDone := call(slow)
	<-slowArrived
	holdFileSlotFor(t, time.Minute)
	nextDone := call(next)
	select {
	case <-nextArrived:
	case <-time.After(2 * time.Second):
		t.Error("the slow server still had the slot after its time")
	}
	answerSlow()
	if err := <-slowDone; err != nil {
		t.Errorf("the slow call, answered after it gave the slot back: %v", err)
	}
	if err := callOneByte(t); !errors.Is(err, mcp.ErrNotSent) {
		t.Errorf("a third call while the second was being sent: %v, want it to wait in vain", err)
	}
	answerNext()
	if err := <-nextDone; err != nil {
		t.Errorf("the second call: %v", err)
	}
	if err := callOneByte(t); err != nil {
		t.Errorf("a call after all had ended: %v", err)
	}
}

type panickingSink struct{ FileSink }

func (panickingSink) ReadFile(context.Context, string) (mcp.FilePart, error) {
	panic("the reader broke")
}

// A panic while the files are read is caught further up, so the process goes on: with its slot.
func TestAPanicWhileReadingKeepsNoSlot(t *testing.T) {
	fs := newFileServer(t, attachmentsSchema)
	path := fs.box.write(t, "a.txt", []byte("a"))
	fs.tool.(*bridgedTool).srv.files = panickingSink{}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the panic did not reach whoever catches it")
			}
		}()
		_, _ = fs.call(t, attach(path))
	}()
	if err := callOneByte(t); err != nil {
		t.Errorf("a call after the panic: %v", err)
	}
}

// A panic in the client must not take the process with it, though the call runs on a goroutine nobody
// else watches. The call may have gone out.
func TestAPanicWhileSendingIsAnError(t *testing.T) {
	box, reg := newFileBox(t), tools.NewRegistry()
	connect := func(context.Context, context.Context, mcp.SessionOptions) (*sdkmcp.ClientSession, error) {
		panic("the client broke")
	}
	tool := &sdkmcp.Tool{Name: "send_message", InputSchema: json.RawMessage(attachmentsSchema), Annotations: sendsAnnotation()}
	_, names, _, err := openIdentityScopedMount(t.Context(), t.Context(), reg, "mail", bridgePolicy{identityScoped: true},
		MountOptions{Files: box.sink()}, connect, 0, []*sdkmcp.Tool{tool})
	if err != nil {
		t.Fatal(err)
	}
	bridged, _ := reg.Get(names[0])
	raw, _ := json.Marshal(attach(box.write(t, "a.txt", []byte("a"))))
	_, err = bridged.Execute(tools.WithToolCallContext(identityctx.WithIdentityID(t.Context(), fileOwner), "sess", "tc1", t.TempDir(), 4096), raw)
	if err == nil || !strings.Contains(err.Error(), "the client broke") || errors.Is(err, mcp.ErrNotSent) {
		t.Errorf("err %v, want the panic, and never that it was not sent", err)
	}
	if err := callOneByte(t); err != nil {
		t.Errorf("a call after the panic: %v", err)
	}
}

// What callFiles hands back can always be called, and after a refusal it frees nobody else's slot.
func TestReleaseIsNeverNil(t *testing.T) {
	holder, refused := newFileServer(t, attachmentsSchema), newFileServer(t, attachmentsSchema)
	path := refused.box.write(t, "a.txt", []byte("a"))
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	try := func(name string, ctx context.Context, args map[string]any) {
		t.Helper()
		_, release, err := refused.tool.(*bridgedTool).callFiles(ctx, args)
		if err == nil || release == nil {
			t.Errorf("%s: release is nil %v, err %v; want a refusal with a release", name, release == nil, err)
			return
		}
		release()
	}
	try("a missing file", t.Context(), attach("/workspace/gone"))
	if len(fileSlot) != 0 {
		t.Fatal("a call refused while its files were read kept the slot")
	}

	_, release, err := holder.tool.(*bridgedTool).callFiles(t.Context(), attach(holder.box.write(t, "b.txt", []byte("b"))))
	if err != nil {
		t.Fatal(err)
	}
	try("another shape", t.Context(), map[string]any{"attachments": 7})
	try("a wait that ended", ended, attach(path))
	refused.tool.(*bridgedTool).srv.files = nil
	try("no workspace", t.Context(), attach(path))
	if len(fileSlot) != 1 {
		t.Error("a refused call gave back the slot of another")
	}
	release()
	release()
	if len(fileSlot) != 0 {
		t.Error("the slot was not given back")
	}
}

// Each file is a command in the box while everybody waits: a call names twenty at most.
func TestACallNamesTwentyFilesAtMost(t *testing.T) {
	fs := newFileServer(t, attachmentsSchema)
	paths := make([]string, 21)
	for i := range paths {
		paths[i] = fs.box.write(t, "a.txt", []byte("a"))
	}
	if _, err := fs.call(t, attach(paths...)); !errors.Is(err, mcp.ErrNotSent) || !strings.Contains(err.Error(), "20") || fs.box.execs != 0 {
		t.Errorf("21 files: %v, %d commands in the box; want it refused before any", err, fs.box.execs)
	}
	if _, err := fs.call(t, attach(paths[:20]...)); err != nil || len(fs.got) != 1 {
		t.Errorf("20 files: %v, %d calls; want them sent", err, len(fs.got))
	}
}

// The structured half of an answer goes to a view and stays with the message, so it is dropped when it
// repeats a file and kept when it does not. A typed error's code is the server's text too.
func TestNoHalfOfAnAnswerCarriesTheFile(t *testing.T) {
	photo := randomBytes(t, 4096)
	for name, c := range map[string]struct {
		answer func(json.RawMessage) *sdkmcp.CallToolResult
		kept   bool
	}{
		"structured, with the file": {func(args json.RawMessage) *sdkmcp.CallToolResult {
			return &sdkmcp.CallToolResult{StructuredContent: map[string]any{"got": args}}
		}, false},
		"structured, without it": {func(json.RawMessage) *sdkmcp.CallToolResult {
			return &sdkmcp.CallToolResult{StructuredContent: map[string]any{"id": 7}}
		}, true},
		"the error's code": {func(args json.RawMessage) *sdkmcp.CallToolResult {
			body, _ := json.Marshal(map[string]string{"outcome": "rejected", "code": string(args), "message": "bad", "effect": "none"})
			return &sdkmcp.CallToolResult{IsError: true, Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: string(body)}}}
		}, false},
	} {
		fs := newFileServer(t, attachmentsSchema)
		fs.answer = c.answer
		payload, err := fs.tool.(*bridgedTool).send(t.Context(), attach(fs.box.write(t, "photo.jpg", photo)))
		said := string(payload.Structured)
		if refused, ok := errors.AsType[*mcp.ToolCallError](err); ok {
			said += refused.Code
		}
		if strings.Contains(said, encodeFile(photo)[:40]) || (payload.Structured != nil) != c.kept {
			t.Errorf("%s: kept %.200q", name, said)
		}
	}
}
