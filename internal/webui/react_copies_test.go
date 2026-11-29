package webui

import (
	"io/fs"
	"strings"
	"testing"
)

// reactCopyMarker is a message only the `react` package's own build emits
// (React.Children.only, in react/cjs/react.production.js), so it appears once per
// bundled copy of React: react-dom, the JSX runtime and the compiler runtime never
// carry it. Every tracked dist from cd8cfa02e to 7ae9169ab holds it once.
const reactCopyMarker = "React.Children.only expected to receive a single React element child"

// TestDistBundlesOneReact fails when the tracked bundle holds more than one copy of
// React. 24602e376 held two, because a Windows build ran from a lowercase drive cwd
// (d:\Aura\web): Vite realpaths its root to D:/Aura/web but the `@` alias, built
// from vite.config.ts's import.meta.url, stayed on /d:/Aura/web/src. Rolldown keys
// modules by exact id, so every module reached through `@/` formed a second graph
// with its own React, and every route crashed reading useMemoCache off a null
// dispatcher. Zero copies fails too: it means a React upgrade renamed the marker.
func TestDistBundlesOneReact(t *testing.T) {
	sub, err := Sub()
	if err != nil {
		t.Fatalf("Sub(): %v", err)
	}
	scripts, err := fs.Glob(sub, "assets/*.js")
	if err != nil {
		t.Fatalf("glob embedded dist/assets: %v", err)
	}

	var holders []string
	copies := 0
	for _, name := range scripts {
		raw, err := fs.ReadFile(sub, name)
		if err != nil {
			t.Fatalf("read embedded %s: %v", name, err)
		}
		if n := strings.Count(string(raw), reactCopyMarker); n > 0 {
			copies += n
			holders = append(holders, name)
		}
	}

	if copies != 1 {
		t.Fatalf("dist/assets holds %d copies of React across %d scripts, want exactly 1 (in %v); rebuild internal/webui/dist from D:\\Aura\\web, never d:\\Aura\\web",
			copies, len(scripts), holders)
	}
}
