package mcptools

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/mcp"
)

// attachmentsSchema is Gofer's shape: an optional list of objects, each with a file in it.
const attachmentsSchema = `{"type":"object","properties":{"subject":{"type":"string"},
	"attachments":{"type":["null","array"],"items":{"type":"object","properties":{
		"filename":{"type":"string"},"content_base64":{"type":"string","contentEncoding":"base64"}}}}}}`

func TestFileSchemaShowsAPath(t *testing.T) {
	const marked = `{"type":"string","contentEncoding":"base64","description":"The bytes.","minLength":4,"maxLength":8,"pattern":"^[A-Z]+$","contentMediaType":"image/png"}`
	const path = `{"type":"string","description":"Path of a file in /workspace; Aura sends its content.","contentMediaType":"image/png"}`
	optional := strings.NewReplacer(`"type":"string"`, `"type":["string","null"]`)
	nested := func(levels int, leaf string) string {
		return strings.Repeat(`{"type":"object","properties":{"in":`, levels) + leaf + strings.Repeat(`}}`, levels)
	}
	for name, shape := range map[string]string{
		"at the top":                `{"type":"object","properties":{"to":{"type":"string","maxLength":9},"content":%},"required":["content"]}`,
		"inside list items":         `{"type":"object","properties":{"files":{"type":"array","items":{"type":"object","properties":{"content":%}}}}}`,
		"inside an optional list":   `{"type":"object","properties":{"files":{"type":["null","array"],"items":{"type":"object","properties":{"content":%}}}}}`,
		"a list of files":           `{"type":"object","properties":{"files":{"type":"array","items":%}}}`,
		"an optional object":        `{"type":"object","properties":{"cover":{"type":["object","null"],"properties":{"content":%}}}}`,
		"beside an anyOf":           `{"type":"object","anyOf":[{"required":["content"]},{"required":["url"]}],"properties":{"content":%,"url":{"type":"string"}}}`,
		"at the sixteenth level":    nested(16, "%"),
		"beside one not understood": `{"type":"object","$defs":{"F":{"type":"string","contentEncoding":"base64"}},"properties":{"content":%,"other":{"$ref":"#/$defs/F"}}}`,
	} {
		for _, spell := range []func(string) string{func(s string) string { return s }, optional.Replace} {
			raw, want := strings.ReplaceAll(shape, "%", spell(marked)), strings.ReplaceAll(shape, "%", spell(path))
			shown, places := fileSchema(json.RawMessage(raw))
			if places == nil || !sameJSON(t, shown, want) {
				t.Errorf("%s: shown as %s, want %s (places %v)", name, shown, want, places)
			}
		}
	}

	for name, raw := range map[string]string{
		"no marker":                `{ "type":"object", "properties":{"content":{"type":"string","maxLength":8}} }`,
		"another encoding":         `{"type":"object","properties":{"content":{"type":"string","contentEncoding":"quoted-printable"}}}`,
		"a marker that is no word": `{"type":"object","properties":{"content":{"type":"string","contentEncoding":["base64"]}}}`,
		"a marked number":          `{"type":"object","properties":{"content":{"type":"number","contentEncoding":"base64"}}}`,
		"text or a list":           `{"type":"object","properties":{"content":{"type":["string","array"],"contentEncoding":"base64"}}}`,
		"a property by that name":  `{"type":"object","properties":{"contentEncoding":{"type":"string","description":"base64"}}}`,
		"behind a $ref":            `{"type":"object","$defs":{"F":{"type":"string","contentEncoding":"base64"}},"properties":{"content":{"$ref":"#/$defs/F"}}}`,
		"inside an anyOf":          `{"type":"object","properties":{"content":{"anyOf":[{"type":"string","contentEncoding":"base64"},{"type":"null"}]}}}`,
		"any other property":       `{"type":"object","additionalProperties":{"type":"string","contentEncoding":"base64"}}`,
		"a tuple":                  `{"type":"object","properties":{"files":{"type":"array","items":[{"type":"string","contentEncoding":"base64"}]}}}`,
		"at the seventeenth level": nested(17, `{"type":"string","contentEncoding":"base64"}`),
		"not JSON":                 `{"type":`,
	} {
		if shown, places := fileSchema(json.RawMessage(raw)); places != nil || string(shown) != raw {
			t.Errorf("%s: shown as %s with places %v, want it byte for byte", name, shown, places)
		}
	}
}

func sameJSON(t *testing.T, got json.RawMessage, want string) bool {
	t.Helper()
	var a, b any
	if err := json.Unmarshal(got, &a); err != nil {
		t.Fatalf("%v: %s", err, got)
	}
	if err := json.Unmarshal([]byte(want), &b); err != nil {
		t.Fatalf("%v: %s", err, want)
	}
	return reflect.DeepEqual(a, b)
}

// fileServer is a real in-memory MCP server with one tool of the given schema, mounted over a box. It
// keeps the arguments of every call it got.
type fileServer struct {
	tool   tools.Tool
	server *sdkmcp.Server
	box    *fileBox
	got    []json.RawMessage
	answer func(json.RawMessage) *sdkmcp.CallToolResult
}

func newFileServer(t *testing.T, schema string) *fileServer {
	t.Helper()
	fs := &fileServer{box: newFileBox(t)}
	tool := &sdkmcp.Tool{Name: "send_message", Description: "Send.", InputSchema: json.RawMessage(schema), Annotations: sendsAnnotation()}
	srv, server := newInMemoryMounted(t, tool)
	srv.files, fs.server = fs.box.sink(), server
	server.AddTool(tool, func(_ context.Context, req *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
		fs.got = append(fs.got, bytes.Clone(req.Params.Arguments))
		if fs.answer != nil {
			return fs.answer(req.Params.Arguments), nil
		}
		return &sdkmcp.CallToolResult{Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: "sent"}}}, nil
	})
	bridged, err := bridgeDefault(t.Context(), "mail", srv)
	if err != nil {
		t.Fatal(err)
	}
	fs.tool = bridged[0]
	return fs
}

func (fs *fileServer) call(t *testing.T, args any) (tools.ToolResult, error) {
	t.Helper()
	raw, ok := args.(string)
	if !ok {
		encoded, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		raw = string(encoded)
	}
	return fs.tool.Execute(tools.WithToolCallContext(t.Context(), "sess", "tc1", t.TempDir(), 4096), json.RawMessage(raw))
}

// attach is a call of attachmentsSchema's tool with one attachment for each path.
func attach(paths ...string) map[string]any {
	list := make([]any, len(paths))
	for i, path := range paths {
		list[i] = map[string]any{"filename": filepath.Base(path), "content_base64": path}
	}
	return map[string]any{"subject": "Foto", "attachments": list}
}

func randomBytes(t *testing.T, size int) []byte {
	t.Helper()
	data := make([]byte, size)
	if _, err := rand.Read(data); err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCallSendsTheFilesBytes(t *testing.T) {
	fs := newFileServer(t, attachmentsSchema)
	photo := randomBytes(t, 3<<20)
	names := []string{"photo.jpg", "it's \"mine\" è $(id) `id`.txt", "-n", " spaced ", "two\nlines\n", "empty"}
	contents := [][]byte{photo, []byte("quoted"), []byte("dash"), []byte("spaces"), []byte("lines"), nil}
	paths := make([]string, len(names))
	for i, name := range names {
		paths[i] = fs.box.write(t, name, contents[i])
	}
	if err := os.Symlink(filepath.Join(fs.box.root, "photo.jpg"), filepath.Join(fs.box.root, "link.jpg")); err != nil {
		t.Fatal(err)
	}
	paths, contents = append(paths, "/workspace/link.jpg", "/workspace/./x/../photo.jpg"), append(contents, photo, photo)

	args := attach(paths...)
	res, err := fs.call(t, args)
	if err != nil || res.Preview != "sent" || len(fs.got) != 1 {
		t.Fatalf("result %q, err %v, %d calls; want it sent once", res.Preview, err, len(fs.got))
	}
	var got struct {
		Subject     string `json:"subject"`
		Attachments []struct {
			Filename string `json:"filename"`
			Content  string `json:"content_base64"`
		} `json:"attachments"`
	}
	if err := json.Unmarshal(fs.got[0], &got); err != nil || got.Subject != "Foto" || len(got.Attachments) != len(paths) {
		t.Fatalf("the server got %d attachments and subject %q (%v)", len(got.Attachments), got.Subject, err)
	}
	for i, attachment := range got.Attachments {
		data, err := base64.StdEncoding.DecodeString(attachment.Content)
		if err != nil || sha256.Sum256(data) != sha256.Sum256(contents[i]) || attachment.Filename != filepath.Base(paths[i]) {
			t.Errorf("attachment %d is %q with %d bytes (%v), want %q with %d", i, attachment.Filename, len(data), err, paths[i], len(contents[i]))
		}
	}
}

// What names no file is left to the server, which checks its own schema.
func TestACallThatNamesNoFileReadsNone(t *testing.T) {
	fs := newFileServer(t, attachmentsSchema)
	for _, args := range []string{
		`{"subject":"x"}`, `{"attachments":null}`, `{"attachments":[]}`, `{"attachments":[{"filename":"x"}]}`,
		`{"attachments":[null]}`, `{"attachments":[{"content_base64":null}]}`,
	} {
		fs.got = nil
		if _, err := fs.call(t, args); err != nil || len(fs.got) != 1 || !sameJSON(t, fs.got[0], args) {
			t.Errorf("%s reached the server as %s, %v", args, fs.got, err)
		}
	}
	if fs.box.execs != 0 {
		t.Errorf("the box ran %d commands, want none", fs.box.execs)
	}
}

func TestCallRefusesWhatIsNoFile(t *testing.T) {
	const notAPath = "must be the path of a file in /workspace"
	fs := newFileServer(t, attachmentsSchema)
	outside := filepath.Join(t.TempDir(), "secret")
	sibling := fs.box.root + "-sibling"
	for _, path := range []string{outside, sibling} {
		if err := os.WriteFile(path, []byte("secret"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Remove(path) })
	}
	link := func(name, target string) string {
		if err := os.Symlink(target, filepath.Join(fs.box.root, name)); err != nil {
			t.Fatal(err)
		}
		return "/workspace/" + name
	}
	if err := os.Mkdir(filepath.Join(fs.box.root, "folder"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(fs.box.root, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	fs.box.write(t, "a.txt", []byte("a"))
	full := fs.box.write(t, "full.bin", make([]byte, mcp.MaxFileBytes))
	over := fs.box.write(t, "over.bin", make([]byte, mcp.MaxFileBytes+1))
	one := fs.box.write(t, "one.bin", []byte("1"))
	jpeg := base64.StdEncoding.EncodeToString(append([]byte{0xff, 0xd8, 0xff, 0xe0}, randomBytes(t, 900)...))

	for name, c := range map[string]struct {
		args any
		says string
	}{
		"base64 text":                 {attach("aGVsbG8gd29ybGQ="), notAPath},
		"base64 that starts like one": {attach(jpeg), notAPath},
		"a data URL":                  {attach("data:image/png;base64,iVBORw0KGgo="), notAPath},
		"a relative path":             {attach("a.txt"), notAPath},
		"a path outside":              {attach("/etc/passwd"), notAPath},
		"a path that climbs out":      {attach("/workspace/../etc/passwd"), notAPath},
		"a folder beside it":          {attach("/workspace-sibling"), notAPath},
		"the workspace itself":        {attach("/workspace/"), notAPath},
		"no text at all":              {attach(""), notAPath},
		"a NUL in it":                 {attach("/workspace/a.txt\x00.png"), notAPath},
		"bytes behind a path":         {attach("/workspace/" + strings.Repeat(jpeg, 9)), notAPath},
		"a number":                    {`{"attachments":[{"content_base64":7}]}`, notAPath},
		"a number for the list":       {`{"attachments":7}`, "attachments must be a list"},
		"an object for the list":      {`{"attachments":{"content_base64":"/workspace/a.txt"}}`, "attachments must be a list"},
		"text for an item":            {`{"attachments":["/workspace/a.txt"]}`, "attachments[0] must be an object"},
		"a link that leaves":          {attach(link("leaves", outside)), "leads outside /workspace"},
		"a link to its sibling":       {attach(link("beside", sibling)), "leads outside /workspace"},
		"a link to nothing":           {attach(link("dangling", "nowhere")), "no file at this path"},
		"a directory":                 {attach("/workspace/folder"), "not a regular file"},
		"a pipe":                      {attach("/workspace/pipe"), "not a regular file"},
		"a device":                    {attach(link("device", "/dev/zero")), "not a regular file"},
		"a missing file":              {attach("/workspace/gone.txt"), "no file at this path"},
		"a file under a file":         {attach("/workspace/a.txt/b"), "no file at this path"},
		"one byte over the file cap":  {attach(over), "over 25 MB"},
		"one byte over the call cap":  {attach(full, one), "over 25 MB together"},
		"the second of two":           {attach("/workspace/a.txt", "/workspace/gone.txt"), "attachments[1].content_base64"},
	} {
		_, err := fs.call(t, c.args)
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: err %v, want it to say %q", name, err, c.says)
			continue
		}
		if !errors.Is(err, mcp.ErrNotSent) {
			t.Errorf("%s: %v does not say the call was never sent", name, err)
		}
		if len(err.Error()) > 300 || strings.Contains(err.Error(), "aGVsbG8") || strings.Contains(err.Error(), jpeg[:16]) {
			t.Errorf("%s: the refusal repeats what the model wrote: %.400s", name, err)
		}
	}
	if len(fs.got) != 0 {
		t.Fatalf("the server was called %d times, want never", len(fs.got))
	}

	// The caps themselves are not over the caps. The calls are not run: the SDK's own in-memory
	// transport takes no line of 33 MB.
	half := fs.box.write(t, "half.bin", make([]byte, mcp.MaxFileBytes/2))
	for _, paths := range [][]string{{full}, {half, half}} {
		files, release, err := fs.tool.(*bridgedTool).callFiles(t.Context(), attach(paths...))
		if err != nil {
			t.Fatalf("%v, 25 MB in all: %v", paths, err)
		}
		release()
		total := 0
		for _, file := range files {
			total += len(file.Part.Data)
		}
		if len(files) != len(paths) || total != mcp.MaxFileBytes {
			t.Errorf("%v: %d files of %d bytes in all, want them whole", paths, len(files), total)
		}
	}
}

// A box that does not answer, a read cut short and a mount with no box all send nothing.
func TestCallSendsNothingItCouldNotReadWhole(t *testing.T) {
	fs := newFileServer(t, attachmentsSchema)
	path := fs.box.write(t, "a.txt", []byte("a"))
	for _, c := range []struct {
		fault func()
		says  string
	}{
		{func() { fs.box.failing = true }, "could not be read"},
		{func() { fs.box.execErr = errors.New("daemon gone") }, "could not be reached"},
		{func() { fs.box.execErr, fs.box.resolveErr = nil, errors.New("no box") }, "could not be reached"},
		{func() { fs.tool.(*bridgedTool).srv.files = nil }, noFileSink},
	} {
		c.fault()
		if _, err := fs.call(t, attach(path)); !errors.Is(err, mcp.ErrNotSent) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("err %v, want it to say %q", err, c.says)
		}
	}
	if len(fs.got) != 0 {
		t.Errorf("the server was called %d times, want never", len(fs.got))
	}
}

// A place Aura cannot follow reaches the server as the model wrote it, a path beside it included.
func TestAnUnfollowedPlaceIsLeftAsItIs(t *testing.T) {
	fs := newFileServer(t, `{"type":"object","$defs":{"F":{"type":"string","contentEncoding":"base64"}},
		"properties":{"content":{"type":"string","contentEncoding":"base64"},"other":{"$ref":"#/$defs/F"}}}`)
	path := fs.box.write(t, "a.txt", []byte("hello"))
	if _, err := fs.call(t, map[string]any{"content": path, "other": "aGk="}); err != nil {
		t.Fatal(err)
	}
	if !sameJSON(t, fs.got[0], `{"content":"aGVsbG8=","other":"aGk="}`) {
		t.Errorf("the server got %s", fs.got[0])
	}
}

// A server that gains or drops the marker while mounted is followed.
func TestARefreshedToolFollowsItsMarker(t *testing.T) {
	fs := newFileServer(t, `{"type":"object","properties":{"content":{"type":"string"}}}`)
	path := fs.box.write(t, "a.txt", []byte("hello"))
	tool := fs.tool.(*bridgedTool)
	for _, c := range []struct{ property, want string }{
		{`{"type":"string"}`, path},
		{`{"type":"string","contentEncoding":"base64"}`, "aGVsbG8="},
		{`{"type":"string"}`, path},
	} {
		tool.refreshSpec(&sdkmcp.Tool{Name: "send_message", InputSchema: json.RawMessage(`{"type":"object","properties":{"content":` + c.property + `}}`)})
		fs.got = nil
		if _, err := fs.call(t, map[string]any{"content": path}); err != nil || !sameJSON(t, fs.got[0], `{"content":"`+c.want+`"}`) {
			t.Errorf("with %s the server got %s, %v", c.property, fs.got, err)
		}
	}
}

// A server may quote the argument it refuses, and a schema's maxLength, which the model no longer
// sees, is refused just so: neither the error nor the answer repeats the file.
func TestTheServersWordsNeverCarryTheFile(t *testing.T) {
	photo := randomBytes(t, 4096)
	encoded := base64.StdEncoding.EncodeToString(photo)
	if said := "it was sent to Anna"; hideContent(said, []callFile{{Path: "/workspace/x", start: "sent"}, {Path: "/workspace/empty"}}) != said {
		t.Error("a file of three bytes changed the server's own words")
	}
	text := func(isError bool) func(json.RawMessage) *sdkmcp.CallToolResult {
		return func(args json.RawMessage) *sdkmcp.CallToolResult {
			return &sdkmcp.CallToolResult{IsError: isError, Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: "I got " + string(args) + " and no more"}}}
		}
	}
	envelope := func(args json.RawMessage) *sdkmcp.CallToolResult {
		body, _ := json.Marshal(map[string]string{"outcome": "rejected", "code": "bad", "message": "bad " + string(args), "effect": "none"})
		return &sdkmcp.CallToolResult{IsError: true, Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: string(body)}}}
	}
	const marked = `{"type":"object","properties":{"content":{"type":"string","contentEncoding":"base64","maxLength":100}}}`
	for name, answer := range map[string]func(json.RawMessage) *sdkmcp.CallToolResult{
		"the schema's limit":      nil,
		"an error in words":       text(true),
		"an error in an envelope": envelope,
		"an answer":               text(false),
	} {
		fs := newFileServer(t, marked)
		fs.answer = answer
		if answer == nil {
			// A tool with a typed handler is the one whose arguments the SDK checks.
			sdkmcp.AddTool(fs.server, &sdkmcp.Tool{Name: "send_message", InputSchema: json.RawMessage(marked), Annotations: sendsAnnotation()},
				func(context.Context, *sdkmcp.CallToolRequest, map[string]any) (*sdkmcp.CallToolResult, any, error) {
					t.Error("the schema's limit let the file through")
					return nil, nil, nil
				})
		}
		res, err := fs.call(t, map[string]any{"content": fs.box.write(t, "photo.jpg", photo)})
		said := res.Preview
		if err != nil {
			said += err.Error()
			if refused, ok := errors.AsType[*mcp.ToolCallError](err); ok {
				said += refused.Message
			}
		}
		if strings.Contains(said, encoded[:40]) || strings.Contains(said, encoded[len(encoded)/2:][:40]) || !strings.Contains(said, "/workspace/photo.jpg") {
			t.Errorf("%s: the model would read %q", name, said)
		}
	}
}
