//go:build db_integration

package crm_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/crm"
)

// logged collects what is logged until the test ends.
func logged(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buffer bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buffer, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	return &buffer
}

// Every call of a person whose new email another holds goes the way of a change: the warning does not.
func TestAHeldEmailIsSaidOnce(t *testing.T) {
	store, _ := openStore(t)
	log := logged(t)
	other := gina
	other.Subject, other.Email = "b1", "altra@aura-misura.test"
	third := gina
	third.Subject, third.Email = "b2", "terza@aura-misura.test"
	for _, claims := range []crm.Claims{gina, other, third} {
		signIn(t, store, claims, crm.RoleMember)
	}
	warnings := func() int { return strings.Count(log.String(), "belongs to another account") }

	moved := gina
	for _, step := range []struct {
		email string
		want  int
	}{{other.Email, 1}, {other.Email, 1}, {strings.ToUpper(other.Email), 1}, {third.Email, 2}, {third.Email, 2}} {
		moved.Email = step.email
		if caller := signIn(t, store, moved, crm.RoleMember); caller.Email != gina.Email {
			t.Fatalf("%s was taken: %+v", step.email, caller)
		}
		if got := warnings(); got != step.want {
			t.Errorf("after %s: %d warnings, want %d", step.email, got, step.want)
		}
	}
}

func TestALongNameIsCutToWhatTheColumnHolds(t *testing.T) {
	t.Parallel()
	store, pool := openStore(t)
	long := gina
	long.Name = strings.Repeat("è🙂", 200)
	want := strings.Repeat("è🙂", 127) + "è"
	caller := signIn(t, store, long, crm.RoleMember)
	if caller.Name != want || utf8.RuneCountInString(caller.Name) != 255 {
		t.Fatalf("the name has %d characters", utf8.RuneCountInString(caller.Name))
	}
	if stored := value[string](t, pool, "SELECT name FROM users WHERE id = $1", caller.UserID); stored != want {
		t.Errorf("stored %q", stored)
	}
	row := func() string {
		return value[string](t, pool, "SELECT xmin::text FROM users WHERE id = $1", caller.UserID)
	}
	before := row()
	signIn(t, store, long, crm.RoleMember)
	if after := row(); after != before {
		t.Error("the cut name is written again at every call")
	}
}

// Options of one rank come the first made first, in the settings' list as in the schema.
func TestOptionsOfOneRankInTheOrderTheyWereMade(t *testing.T) {
	t.Parallel()
	store, caller, pool, _ := recorded(t)
	caller.Role = crm.RoleAdmin
	exec(t, pool, `UPDATE custom_field_options o SET sort_order = 1 FROM custom_fields f
		WHERE f.id = o.custom_field_id AND f.code = 'stage'`)
	choices, err := store.Stages(t.Context(), caller)
	if err != nil || len(choices.Options) < 2 {
		t.Fatal(choices, err)
	}
	for i := 1; i < len(choices.Options); i++ {
		if choices.Options[i-1].ID >= choices.Options[i].ID {
			t.Fatalf("option %q comes before %q, made earlier", choices.Options[i-1].Name, choices.Options[i].Name)
		}
	}
}
