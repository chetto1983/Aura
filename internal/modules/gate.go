package modules

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
)

// ErrUnknown reports a name that is no module.
var ErrUnknown = errors.New("modules: no such module")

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

	mu   sync.Mutex
	last *Row
	lost bool
}

// NewGate builds the gate over the installation's row.
func NewGate(rows Reader) *Gate { return &Gate{rows: rows} }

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
	return row == nil || !slices.Contains(row.Off, name)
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
