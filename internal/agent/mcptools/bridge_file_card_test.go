package mcptools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/mcp"
)

const fileChanged = "the file changed after it was approved; nothing was sent"

// pngBytes start as a PNG does, for a test that only has to tell one.
var pngBytes = append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), make([]byte, 64)...)

// askedMail is a chat whose person is shown a card for each mail, with Gofer's shape of attachments.
func askedMail(t *testing.T) *fileTurn {
	t.Helper()
	return &fileTurn{
		box: newFileBox(t), asked: true,
		meta: sdkmcp.Meta{"message_fields": []any{"subject"}, "recipient_fields": []any{"to"}},
		properties: map[string]any{
			"to": map[string]any{"type": "string"}, "subject": map[string]any{"type": "string"},
			"attachments": map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": map[string]any{
				"filename":       map[string]any{"type": "string"},
				"content_base64": map[string]any{"type": "string", "contentEncoding": "base64"},
			}}},
		},
	}
}

// mailArgs is a mail with an attachment for each path, under the name the recipient reads.
func mailArgs(t *testing.T, subject string, paths ...string) string {
	t.Helper()
	list := make([]map[string]string, len(paths))
	for i, path := range paths {
		list[i] = map[string]string{"filename": fmt.Sprintf("allegato %d", i+1), "content_base64": path}
	}
	raw, err := json.Marshal(map[string]any{"to": "me@example.com", "subject": subject, "attachments": list})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func textRound() agenttest.FakeTurn { return agenttest.TextChunks("stop", "done") }

// park runs a turn whose one message makes a call for each args, and returns the card of each.
func (ft *fileTurn) park(t *testing.T, args ...string) []*agent.AwaitingInput {
	t.Helper()
	if ft.registry == nil {
		ft.open(t)
	}
	var round agenttest.FakeTurn
	switch len(args) {
	case 1:
		round = agenttest.ToolCallTurn(agenttest.MakeToolCall("C1", ft.sendName, args[0]))
	case 2:
		round = agenttest.ToolCallTurn(agenttest.MakeToolCall("C1", ft.sendName, args[0]), agenttest.MakeToolCall("C2", ft.sendName, args[1]))
	}
	parked := ft.turn(t, nil, round, textRound())
	if parked == nil {
		return nil
	}
	return parked.Pauses
}

// accepted is the record of an accept of the parked call, as the Runner reads it back.
func (ft *fileTurn) accepted(pause *agent.AwaitingInput) tools.ApprovedCall {
	p := pause.Approval
	return tools.ApprovedCall{
		ConversationID: ft.conversation, ToolCallID: pause.ToolCallID, ToolName: p.ToolName, Arguments: p.ExecuteArgs,
		Fingerprint: p.Fingerprint, OperatorID: fileOwner, Scope: string(gateway.ScopeOnce), Binding: p.Binding,
	}
}

// sends counts the operations the ledger gave to a tool's call.
func (ft *fileTurn) sends() int {
	n := 0
	for key := range ft.operations.rows {
		if key.Scope == idempotency.ScopeMCPTool {
			n++
		}
	}
	return n
}

// The card of a parked call shows its files and ties them to the call; neither their paths nor their
// bytes are on it, and every other value is, the name the recipient reads too. Nothing was sent.
func TestAParkedCallShowsItsFiles(t *testing.T) {
	ft := askedMail(t)
	photo := ft.box.write(t, "foto \u202egnp.exe\nvacanze.png", pngBytes)
	page := ft.box.write(t, "finta.png", []byte("<!DOCTYPE html><html><body>ciao</body></html>"))

	pauses := ft.park(t, mailArgs(t, "Foto", photo, page))
	if len(pauses) != 1 || len(ft.received) != 0 {
		t.Fatalf("%d cards, %d calls to the server; want one and none", len(pauses), len(ft.received))
	}
	card := pauses[0].Approval
	if card.Binding == "" || string(card.ExecuteArgs) != mailArgs(t, "Foto", photo, page) {
		t.Errorf("binding %q, arguments %s; want the files tied and the call as the model wrote it", card.Binding, card.ExecuteArgs)
	}
	const shown = "to: me@example.com\nsubject: Foto\nattachments: 1. filename: allegato 1\n  2. filename: allegato 2"
	if args := card.Presentation.Params["args"]; args != shown {
		t.Errorf("the card's values are\n%s\nwant\n%s", args, shown)
	}
	files := approvaltext.Files(card.Presentation)
	if len(files) != 2 || files[0].Name != "foto gnp.exe vacanze.png" || files[0].MIME != "image/png" || files[0].Size != int64(len(pngBytes)) ||
		files[0].SHA256 != approvaltext.FileDigest(pngBytes) || files[1].Name != "finta.png" || files[1].MIME != "text/html" || files[1].Arg != "attachments" {
		t.Errorf("files = %+v, want each as its content is, in order", files)
	}
	said := pauses[0].Question + fmt.Sprint(card.Presentation.Params) + approvaltext.Brief(card.Presentation)
	if strings.Contains(said, "/workspace") || strings.Contains(said, base64.StdEncoding.EncodeToString(pngBytes)[:16]) {
		t.Errorf("a path or the bytes are on the card: %s", said)
	}
	if !strings.Contains(pauses[0].Question, "\nfile: finta.png, 45 B") {
		t.Errorf("the question names no file: %s", pauses[0].Question)
	}
	if len(fileSlot) != 0 {
		t.Error("the card waits with the slot in its hand")
	}
}

// An accepted call sends the files its card showed, and none at all when one of them is no longer that:
// the call is refused before the ledger takes it, and the model reads that nothing was sent.
func TestOnlyTheApprovedFilesLeave(t *testing.T) {
	for name, c := range map[string]struct {
		meanwhile func(t *testing.T, ft *fileTurn, call *tools.ApprovedCall)
		says      string
	}{
		"nothing changed": {func(*testing.T, *fileTurn, *tools.ApprovedCall) {}, ""},
		"written again the same": {func(t *testing.T, ft *fileTurn, _ *tools.ApprovedCall) {
			ft.box.write(t, "b.pdf", []byte("%PDF-1.7 two"))
		}, ""},
		"one byte changed": {func(t *testing.T, ft *fileTurn, _ *tools.ApprovedCall) {
			ft.box.write(t, "b.pdf", []byte("%PDF-1.7 twO"))
		}, fileChanged},
		"removed": {func(t *testing.T, ft *fileTurn, _ *tools.ApprovedCall) {
			if err := os.Remove(filepath.Join(ft.box.root, "b.pdf")); err != nil {
				t.Fatal(err)
			}
		}, fileChanged},
		"a link out of the box": {func(t *testing.T, ft *fileTurn, _ *tools.ApprovedCall) {
			path := filepath.Join(ft.box.root, "b.pdf")
			if err := errors.Join(os.Remove(path), os.Symlink("/etc/passwd", path)); err != nil {
				t.Fatal(err)
			}
		}, fileChanged},
		"no binding": {func(_ *testing.T, _ *fileTurn, call *tools.ApprovedCall) { call.Binding = "" }, fileChanged},
		"the two swapped": {func(t *testing.T, ft *fileTurn, _ *tools.ApprovedCall) {
			ft.box.write(t, "a.png", []byte("%PDF-1.7 two"))
			ft.box.write(t, "b.pdf", pngBytes)
		}, fileChanged},
		"a box that does not answer": {func(_ *testing.T, ft *fileTurn, _ *tools.ApprovedCall) {
			ft.box.execErr = errors.New("daemon gone")
		}, "nothing was sent: attachments[0].content_base64: the workspace could not be reached"},
		// After the check, while the gateway decides: only the bytes read for the send can tell.
		"changed after the check": {func(t *testing.T, ft *fileTurn, _ *tools.ApprovedCall) {
			ft.box.execs = 0
			ft.box.before = func(n int) {
				if n == 3 {
					ft.box.write(t, "b.pdf", []byte("other"))
				}
			}
		}, fileChanged},
	} {
		t.Run(name, func(t *testing.T) {
			ft := askedMail(t)
			args := mailArgs(t, "Foto", ft.box.write(t, "a.png", pngBytes), ft.box.write(t, "b.pdf", []byte("%PDF-1.7 two")))
			pauses := ft.park(t, args)
			if len(pauses) != 1 {
				t.Fatalf("%d cards, want one", len(pauses))
			}
			call := ft.accepted(pauses[0])
			c.meanwhile(t, ft, &call)
			ft.ended = nil
			ft.turn(t, []tools.ApprovedCall{call}, textRound())

			if len(ft.ended) != 1 {
				t.Fatalf("%d calls ended, want one", len(ft.ended))
			}
			if end, answer := ft.ended[0], ft.read("C1"); c.says == "" {
				if len(ft.calls) != 1 || end.Refused || end.Error != "" || !strings.Contains(string(ft.calls[0]), base64.StdEncoding.EncodeToString(pngBytes)) {
					t.Errorf("the server got %d calls, the call ended %+v; want it sent", len(ft.calls), end)
				}
			} else if len(ft.calls) != 0 || !end.Refused || !strings.Contains(answer, c.says) || strings.Contains(answer, "may have gone out") {
				t.Errorf("the server got %d calls, the call ended %+v, the model read %q; want it refused: %s", len(ft.calls), end, answer, c.says)
			}
			if wanted := map[bool]int{true: 1}[c.says == "" || name == "changed after the check"]; ft.sends() != wanted {
				t.Errorf("the ledger took %d sends, want %d", ft.sends(), wanted)
			}
			if len(fileSlot) != 0 {
				t.Error("the slot was not given back")
			}
		})
	}
}

// Two accepted cards of one turn share the operation's round, and here its whole key: the one whose file
// is not the approved one is refused before it takes the key, so the other still sends.
func TestARefusedFileDoesNotSpendTheOperation(t *testing.T) {
	ft := askedMail(t)
	pauses := ft.park(t, mailArgs(t, "Foto", ft.box.write(t, "a.png", pngBytes)))
	stale := ft.accepted(pauses[0])
	good := stale
	stale.ToolCallID, stale.Binding = "C0", strings.Repeat("0", 64)
	ft.ended = nil
	ft.turn(t, []tools.ApprovedCall{stale, good}, textRound())
	if len(ft.calls) != 1 || !strings.Contains(ft.read("C0"), fileChanged) || !strings.Contains(ft.read("C1"), "sent") {
		t.Errorf("the server got %d calls; the model read %q and %q", len(ft.calls), ft.read("C0"), ft.read("C1"))
	}
}

// The accept is of one call: after it, and with it, the text the person corrected changes nothing of the
// files.
func TestACorrectedTextKeepsTheFiles(t *testing.T) {
	ft := askedMail(t)
	path := ft.box.write(t, "a.png", pngBytes)
	pauses := ft.park(t, mailArgs(t, "Foto", path))
	call := ft.accepted(pauses[0])
	call.Arguments = json.RawMessage(mailArgs(t, "Le foto del mare", path))
	call.Fingerprint = tools.CallFingerprint(call.Arguments)
	ft.turn(t, []tools.ApprovedCall{call}, textRound())
	if len(ft.calls) != 1 || !strings.Contains(string(ft.calls[0]), "Le foto del mare") {
		t.Errorf("the server got %s, want the corrected mail", ft.calls)
	}
}

// Who answered "always" sees no card: the file is read once, when it leaves.
func TestAlwaysSendsWithNoCard(t *testing.T) {
	ft := askedMail(t)
	ft.asked = false
	if pauses := ft.park(t, mailArgs(t, "Foto", ft.box.write(t, "a.png", pngBytes))); len(pauses) != 0 || len(ft.calls) != 1 || ft.box.execs != 1 {
		t.Errorf("%d cards, %d calls, %d reads; want none, one and one", len(pauses), len(ft.calls), ft.box.execs)
	}
}

// What cannot be sent is refused before anybody is asked, in the words that say what to do.
func TestACallWithNoUsableFileHasNoCard(t *testing.T) {
	for name, c := range map[string]struct {
		paths func(t *testing.T, ft *fileTurn) []string
		says  string
	}{
		"a missing file": {func(*testing.T, *fileTurn) []string { return []string{"/workspace/gone.png"} }, "there is no file at this path"},
		"the content":    {func(*testing.T, *fileTurn) []string { return []string{"iVBORw0KGgoAAAANSUhEUg"} }, "never the content"},
		"too many": {func(t *testing.T, ft *fileTurn) []string {
			path := ft.box.write(t, "a.png", pngBytes)
			paths := make([]string, maxCallFiles+1)
			for i := range paths {
				paths[i] = path
			}
			return paths
		}, "20 files at most"},
	} {
		t.Run(name, func(t *testing.T) {
			ft := askedMail(t)
			pauses := ft.park(t, mailArgs(t, "Foto", c.paths(t, ft)...))
			if answer := ft.read("C1"); len(pauses) != 0 || len(ft.calls) != 0 || !strings.Contains(answer, "Refused before the operator was asked") || !strings.Contains(answer, c.says) {
				t.Errorf("%d cards, %d calls, the model read %q; want it refused: %s", len(pauses), len(ft.calls), answer, c.says)
			}
			if len(fileSlot) != 0 {
				t.Error("the slot was not given back")
			}
		})
	}
}

// Twenty files with long names have a card, which every surface can show.
func TestTwentyLongNamesFitTheCard(t *testing.T) {
	ft := askedMail(t)
	paths := make([]string, maxCallFiles)
	for i := range paths {
		paths[i] = ft.box.write(t, fmt.Sprintf("%02d %s.png", i, strings.Repeat("è", 110)), pngBytes)
	}
	pauses := ft.park(t, mailArgs(t, "Foto", paths...))
	if len(pauses) != 1 {
		t.Fatalf("no card: %s", ft.read("C1"))
	}
	card := pauses[0].Approval.Presentation
	files := approvaltext.Files(card)
	if !approvaltext.Valid(card) || len(files) != maxCallFiles || !strings.HasPrefix(files[19].Name, "19 èè") || !strings.HasSuffix(files[19].Name, "è.png") {
		t.Errorf("files = %+v", files)
	}
}

// fetched stands for a tool whose result carries a file, as reading a mail does: the real sink writes it
// under /workspace/mcp-files, and the turn that ends removes it.
type fetched struct {
	sink *tools.MCPFileSink
	path string
}

func (*fetched) Spec() tools.Spec {
	return tools.Spec{Name: "read_mail", Summary: "Read a mail.", Parameters: emptyObjectSchema}
}

func (f *fetched) Execute(ctx context.Context, _ json.RawMessage) (tools.ToolResult, error) {
	written := f.sink.Materialize(ctx, "mail", []mcp.FilePart{{Name: "foto.png", Data: pngBytes, MIMEType: "image/png"}})[0]
	f.path = written.Path
	return tools.ToolResult{Preview: fmt.Sprintf("%+v", written)}, nil
}

// A file that came with a mail is sent on in the same turn: its card waits long after that turn ended,
// and the file is still there when the person accepts.
func TestAReceivedFileIsThereWhenTheAcceptComes(t *testing.T) {
	ft := askedMail(t)
	mail := &fetched{sink: ft.box.sink()}
	ft.open(t, mail)
	first, second := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	ft.request = first
	if parked := ft.turn(t, nil, agenttest.ToolCallTurn(agenttest.MakeToolCall("R", "read_mail", `{}`)), textRound()); parked != nil {
		t.Fatal("the read was parked")
	}
	inBox := func() error {
		_, err := os.Stat(strings.Replace(mail.path, "/workspace", ft.box.root, 1))
		return err
	}
	if mail.path == "" || inBox() == nil {
		t.Fatalf("%q, read as %s, outlived a turn that ended; this test would prove nothing", mail.path, ft.read("R"))
	}

	// The path holds the turn's id, so the next one's is known before it is written.
	ft.request = second
	args := mailArgs(t, "Inoltro", strings.Replace(mail.path, first.String(), second.String(), 1))
	parked := ft.turn(t, nil, agenttest.ToolCallTurn(agenttest.MakeToolCall("R", "read_mail", `{}`)),
		agenttest.ToolCallTurn(agenttest.MakeToolCall("C1", ft.sendName, args)), textRound())
	if parked == nil || inBox() != nil {
		t.Fatalf("parked %v, file %v; want a card and the file still there", parked, inBox())
	}
	ft.turn(t, []tools.ApprovedCall{ft.accepted(parked.Pauses[0])}, textRound())
	if len(ft.calls) != 1 || !strings.Contains(string(ft.calls[0]), base64.StdEncoding.EncodeToString(pngBytes)) {
		t.Errorf("the server got %d calls, want the received file sent on", len(ft.calls))
	}
}

// The card's picture is read alone, by its number, whoever holds the slot; the number of no file, and a
// file that is gone, are no fault of the box.
func TestReadCallFileReadsOne(t *testing.T) {
	ft := askedMail(t)
	ft.open(t)
	sender, _ := ft.registry.Get(ft.sendName)
	binder := sender.(tools.FileBinder)
	raw := json.RawMessage(mailArgs(t, "Foto", ft.box.write(t, "a.png", pngBytes), ft.box.write(t, "b.pdf", []byte("%PDF-")), "/workspace/gone"))
	fileSlot <- struct{}{}
	defer func() { <-fileSlot }()
	if data, err := binder.ReadCallFile(t.Context(), raw, 1); err != nil || string(data) != "%PDF-" || ft.box.execs != 1 {
		t.Errorf("read %q, %v in %d commands; want the second alone", data, err, ft.box.execs)
	}
	for _, n := range []int{-1, 2, 3} {
		if data, err := binder.ReadCallFile(t.Context(), raw, n); data != nil {
			t.Errorf("file %d: %q", n, data)
		} else if _, wrong := errors.AsType[tools.WrongFileError](err); !wrong {
			t.Errorf("file %d: %v, want a wrong file", n, err)
		}
	}
	ft.box.execErr = errors.New("daemon gone")
	_, err := binder.ReadCallFile(t.Context(), raw, 0)
	if _, wrong := errors.AsType[tools.WrongFileError](err); wrong || err == nil {
		t.Errorf("a box that does not answer: %v, want a fault of the box", err)
	}
	// A card of before a restart, whose server is then mounted on a host with no workspace.
	sender.(*bridgedTool).srv.files = nil
	_, err = binder.ReadCallFile(t.Context(), raw, 0)
	if _, wrong := errors.AsType[tools.WrongFileError](err); wrong || err == nil || !strings.Contains(err.Error(), noFileSink) {
		t.Errorf("no workspace: %v, want a fault of the host", err)
	}
}
