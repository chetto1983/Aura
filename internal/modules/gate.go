package modules

import (
	"context"
	"crypto/ed25519"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
)

var (
	// ErrUnknown reports a name that is no module.
	ErrUnknown = errors.New("modules: no such module")
	// ErrNotAllowed reports a module neither the licence nor the trial lets be on.
	ErrNotAllowed = errors.New("modules: the module is not allowed here")
)

// readTimeout bounds one read: a database that hangs must not hold a turn, a page or the
// container loop, and the last answer is there to use.
const readTimeout = 2 * time.Second

// Row is aura.installation.
type Row struct {
	InstallationID string
	CreatedAt      time.Time
	Licence        string
	// Off names the modules an administrator turned off.
	Off []string
}

// Reader reads the installation's row.
type Reader interface {
	Installation(ctx context.Context) (Row, error)
}

// Gate answers whether a module is on. A nil Gate answers yes for every module: a process
// without a database has nothing to turn off.
type Gate struct {
	rows Reader
	key  ed25519.PublicKey
	now  func() time.Time

	mu   sync.Mutex
	last *Row
	lost bool
}

// NewGate builds the gate over the installation's row, whose licence key checks.
func NewGate(rows Reader, key ed25519.PublicKey, now func() time.Time) *Gate {
	return &Gate{rows: rows, key: key, now: now}
}

// On reports whether name is a module that is on. When the row cannot be read the last answer
// holds, and before any answer a module is on: a customer's data must not vanish from the
// cockpit because Postgres is restarting.
func (g *Gate) On(ctx context.Context, name string) bool {
	if _, known := ByName(name); !known {
		return false
	}
	if g == nil {
		return true
	}
	row := g.row(ctx)
	return row == nil || g.state(*row, name).On
}

// State is one module, with why it may or may not be on.
type State struct {
	Name        string
	On, Allowed bool
	Reason      Reason
	// Until is when Reason ends; zero when it does not.
	Until time.Time
}

func (g *Gate) state(row Row, name string) State {
	allowed, reason, until := Allowed(row, g.key, name, g.now())
	return State{
		Name: name, On: allowed && !slices.Contains(row.Off, name), Allowed: allowed, Reason: reason, Until: until,
	}
}

// Installation is what an administrator sees: the code a licence is made out to, who the one in
// place was made for, and every module.
type Installation struct {
	ID, Customer string
	Modules      []State
}

// Installation reads the row and answers for every module. Unlike On it reports a failed read:
// the page must not show a guess.
func (g *Gate) Installation(ctx context.Context) (Installation, error) {
	row, err := g.rows.Installation(ctx)
	if err != nil {
		return Installation{}, err
	}
	out := Installation{ID: row.InstallationID}
	if l, err := Parse(row.Licence, g.key); err == nil {
		out.Customer = l.Customer
	}
	for _, m := range all {
		out.Modules = append(out.Modules, g.state(row, m.Name))
	}
	return out, nil
}

// Accept checks a licence for this installation before it is stored.
func (g *Gate) Accept(ctx context.Context, text string) error {
	row, err := g.rows.Installation(ctx)
	if err != nil {
		return err
	}
	return Accept(text, g.key, row.InstallationID, g.now())
}

// Names is every module that is on, and never nil.
func (g *Gate) Names(ctx context.Context) []string {
	on := make([]string, 0, len(all))
	for _, m := range all {
		if g.On(ctx, m.Name) {
			on = append(on, m.Name)
		}
	}
	return on
}

// RecipeOff reports whether source is the MCP recipe of a module that is off.
func (g *Gate) RecipeOff(ctx context.Context, source string) bool {
	source = strings.TrimSpace(source)
	m, ok := find(func(m Module) bool { return m.Recipe == source })
	return ok && !g.On(ctx, m.Name)
}

// SkillOff reports whether skill belongs to a module that is off.
func (g *Gate) SkillOff(ctx context.Context, skill string) bool {
	m, ok := find(func(m Module) bool { return m.Skill == skill })
	return ok && !g.On(ctx, m.Name)
}

// row is the current row, the last one read when it cannot be read now, or nil before any.
func (g *Gate) row(ctx context.Context) *Row {
	// The read outlives a caller that gave up, so an aborted request is not a lost database.
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), readTimeout)
	defer cancel()
	row, err := g.rows.Installation(readCtx)

	g.mu.Lock()
	defer g.mu.Unlock()
	if err != nil {
		if !g.lost {
			slog.Warn("modules: the installation cannot be read; every module stays as it was", "err", err)
		}
		g.lost = true
		return g.last
	}
	g.lost = false
	g.last = &row
	return g.last
}
