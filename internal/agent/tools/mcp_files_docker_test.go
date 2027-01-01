//go:build docker_integration

// mcp_files_docker_test.go is the docker_integration proof for MCPFileSink: against a
// live box, a file an MCP result carried lands at the path the model is told, with the
// bytes it came with, and is gone once the turn's cleanup has run; and a call directory
// an unclean exit left behind is gone after the next write, while a younger sibling and the
// writing call's own directory are not.

package tools

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
	"github.com/chetto1983/aura/internal/testenv"
)

func TestMCPFileSink_AFileLivesForItsTurnInARealBox(t *testing.T) {
	testenv.Dockerd(t)
	router := newDockerRouter(t, nil)
	ctx, cleanup := WithTurnCleanup(WithRequestID(ctxWith(t, "sess-dk-mcp", "call-dk-mcp"), "req-dk-mcp"))
	// A failure midway must not leave the file in the volume: the next run would name its
	// file "Fattura è-2.pdf". Run forgets its steps, so this does nothing after the asserted Run.
	t.Cleanup(func() { _ = cleanup.Run(context.Background()) })

	out := (&MCPFileSink{Router: router}).Materialize(ctx, "aura-pim", []mcp.FilePart{
		{Name: "Fattura è.pdf", MIMEType: "application/pdf", Data: []byte("%PDF-1.7 docker")},
	})
	if out[0].Path != "/workspace/mcp-files/req-dk-mcp-call-dk-mcp/aura-pim/Fattura è.pdf" {
		t.Fatalf("outcome = %+v", out[0])
	}

	handle, err := router.Route(ctx)
	if err != nil {
		t.Fatalf("Route: %v", err)
	}
	read, err := router.Exec(ctx, handle, usersandbox.ExecRequest{Command: "cat -- " + ShellQuoteArg(out[0].Path)})
	if err != nil || string(read.Stdout) != "%PDF-1.7 docker" {
		t.Fatalf("the box holds %q (err %v), want the file's bytes", read.Stdout, err)
	}

	if err := cleanup.Run(context.Background()); err != nil {
		t.Fatalf("turn cleanup: %v", err)
	}
	gone, err := router.Exec(ctx, handle, usersandbox.ExecRequest{Command: "test -e /workspace/mcp-files/req-dk-mcp-call-dk-mcp && echo LEFT || echo GONE"})
	if err != nil || strings.TrimSpace(string(gone.Stdout)) != "GONE" {
		t.Fatalf("after cleanup the call directory is %q (err %v), want GONE", gone.Stdout, err)
	}
}

// A process that died mid-turn never ran its turn's removal, so its directory stays in the
// volume: the next call's write, of any turn, sweeps it once it is older than any card that may
// still send its files on, which waits two days. The sweep runs before the write, so the
// writing call's own directory is seeded as old as the orphan: only the sweep's exclusion of
// it keeps what the call already holds.
func TestMCPFileSink_SweepsACallDirectoryAnUncleanExitLeftBehind(t *testing.T) {
	testenv.Dockerd(t)
	router := newDockerRouter(t, nil)
	ctx, cleanup := WithTurnCleanup(WithRequestID(ctxWith(t, "sess-dk-sweep", "call-dk-sweep"), "req-dk-sweep"))
	// Run forgets its steps, so this removes the new call's directory once and only once.
	t.Cleanup(func() { _ = cleanup.Run(context.Background()) })
	handle, err := router.Route(ctx)
	if err != nil {
		t.Fatalf("Route: %v", err)
	}

	const (
		orphan  = "/workspace/mcp-files/req-old-orphan"
		sibling = "/workspace/mcp-files/req-waiting-sibling"
		callDir = "/workspace/mcp-files/req-dk-sweep-call-dk-sweep"
	)
	for _, seed := range []struct{ dir, file, content, age string }{
		{orphan, "left.pdf", "orphan", "4 days ago"},
		{sibling, "live.pdf", "sibling", "2 days ago"},
		{callDir, "prior.pdf", "prior", "4 days ago"},
	} {
		t.Cleanup(func() {
			_, _ = router.Exec(context.Background(), handle, usersandbox.ExecRequest{Command: "rm -rf -- " + ShellQuoteArg(seed.dir)})
		})
		// touch goes last: writing into the directory would give it a fresh mtime.
		command := "mkdir -p " + ShellQuoteArg(seed.dir+"/aura-pim") + " && printf %s " + ShellQuoteArg(seed.content) + " > " + ShellQuoteArg(seed.dir+"/aura-pim/"+seed.file)
		command += " && touch -d " + ShellQuoteArg(seed.age) + " " + ShellQuoteArg(seed.dir)
		if res, err := router.Exec(ctx, handle, usersandbox.ExecRequest{Command: command}); err != nil || res.ExitCode != 0 {
			t.Fatalf("seeding %s: exit %d, stderr %q (err %v)", seed.dir, res.ExitCode, res.Stderr, err)
		}
	}

	out := (&MCPFileSink{Router: router}).Materialize(ctx, "aura-pim", []mcp.FilePart{
		{Name: "new.pdf", MIMEType: "application/pdf", Data: []byte("%PDF-1.7 sweep")},
	})
	if out[0].Path != "/workspace/mcp-files/req-dk-sweep-call-dk-sweep/aura-pim/new.pdf" {
		t.Fatalf("outcome = %+v", out[0])
	}

	if left := boxRead(ctx, t, router, handle, orphan+"/aura-pim/left.pdf"); left != "" {
		t.Errorf("the four-day-old orphan still holds %q after a materialize, want it swept", left)
	}
	if got := boxRead(ctx, t, router, handle, sibling+"/aura-pim/live.pdf"); got != "sibling" {
		t.Errorf("the two-day-old sibling holds %q, want %q: a card that sends its file on may still wait", got, "sibling")
	}
	if got := boxRead(ctx, t, router, handle, callDir+"/aura-pim/prior.pdf"); got != "prior" {
		t.Errorf("the call's own four-day-old directory holds %q, want %q: the sweep must exclude it", got, "prior")
	}
	if got := boxRead(ctx, t, router, handle, out[0].Path); got != "%PDF-1.7 sweep" {
		t.Errorf("the box holds %q at %s, want the file's bytes", got, out[0].Path)
	}
}

// A file a tool call names is read whole out of a real box, whatever its name, and what is no file of
// /workspace is refused by the box's own shell, links included.
func TestMCPFileSink_ReadsAFileOutOfARealBox(t *testing.T) {
	testenv.Dockerd(t)
	router := newDockerRouter(t, nil)
	ctx := ctxWith(t, "sess-dk-read", "call-dk-read")
	handle, err := router.Route(ctx)
	if err != nil {
		t.Fatalf("Route: %v", err)
	}
	const dir = "/workspace/read-proof"
	t.Cleanup(func() { _ = removeBoxDir(context.Background(), router, handle, dir) })
	seed := "mkdir -p " + dir + "/folder && cd " + dir +
		" && head -c 26214400 /dev/urandom > full.bin && head -c 26214401 /dev/zero > over.bin && : > empty" +
		` && printf quoted > "it's \"mine\" è.txt" && printf dash > ./-n && printf 'lines' > "$(printf 'two\nlines')"` +
		" && ln -s full.bin inside && ln -s /etc/passwd outside && ln -s nowhere dangling && mkfifo pipe && sha256sum < full.bin"
	seeded, err := router.Exec(ctx, handle, usersandbox.ExecRequest{Command: seed})
	if err != nil || seeded.ExitCode != 0 {
		t.Fatalf("seeding: exit %d, stderr %q (err %v)", seeded.ExitCode, seeded.Stderr, err)
	}
	full := strings.Fields(string(seeded.Stdout))[0]

	sink := &MCPFileSink{Router: router}
	for name, want := range map[string]string{
		"full.bin": full, "inside": full, "empty": hexSum(nil), `it's "mine" è.txt`: hexSum([]byte("quoted")),
		"-n": hexSum([]byte("dash")), "two\nlines": hexSum([]byte("lines")),
	} {
		if part, err := sink.ReadFile(ctx, dir+"/"+name); err != nil || hexSum(part.Data) != want || part.Name != name {
			t.Errorf("%q: %d bytes named %q (err %v), want the file whole", name, len(part.Data), part.Name, err)
		}
	}
	for name, want := range map[string]error{
		"outside": errOutsideWorkspace, "dangling": errNoSuchFile, "gone": errNoSuchFile, "folder": errNotARegularFile, "pipe": errNotARegularFile,
	} {
		if part, err := sink.ReadFile(ctx, dir+"/"+name); !errors.Is(err, want) || part.Data != nil {
			t.Errorf("%q: %d bytes, err %v, want %v", name, len(part.Data), err, want)
		}
	}
	if part, err := sink.ReadFile(ctx, dir+"/over.bin"); err == nil || !strings.Contains(err.Error(), "over 25 MB") || part.Data != nil {
		t.Errorf("one byte over: %d bytes, err %v, want it refused", len(part.Data), err)
	}
}

// boxRead returns what the file at path holds in the box, and "" when there is none.
func boxRead(ctx context.Context, t *testing.T, router *usersandbox.SandboxRouter, handle usersandbox.BoxHandle, path string) string {
	t.Helper()
	res, err := router.Exec(ctx, handle, usersandbox.ExecRequest{Command: "cat -- " + ShellQuoteArg(path) + " 2>/dev/null"})
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(res.Stdout)
}
