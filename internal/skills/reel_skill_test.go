package skills

import (
	"io/fs"
	"slices"
	"strings"
	"testing"
)

// The reel's script reads the storyboard the guide teaches, so a key renamed in one of them and
// not in the other breaks every reel with nothing else to notice it.
func TestReelSkillAndItsScriptAgreeOnTheStoryboard(t *testing.T) {
	t.Parallel()
	guide, script := readBuiltin(t, "embed/reel-aura/SKILL.md"), readBuiltin(t, "embed/reel-aura/scripts/reel.py")
	for _, key := range []string{"out", "speaker", "language", "music", "scenes", "html", "clip", "from", "say", "seconds", "sound", "voice"} {
		quoted := `"` + key + `"`
		if !strings.Contains(guide, quoted) {
			t.Errorf("the guide does not show %s", quoted)
		}
		if !strings.Contains(script, quoted) {
			t.Errorf("reel.py does not read %s", quoted)
		}
	}
}

func TestReelSkillShipsTheScriptsItRuns(t *testing.T) {
	t.Parallel()
	entries, err := fs.ReadDir(builtinFS, "embed/reel-aura/scripts")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if want := []string{"music.py", "reel.py", "voice.py"}; !slices.Equal(names, want) {
		t.Fatalf("scripts = %v, want %v", names, want)
	}
}

func readBuiltin(t *testing.T, path string) string {
	t.Helper()
	raw, err := builtinFS.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
