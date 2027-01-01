package main

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/chetto1983/aura/internal/agent/mcptools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
	"github.com/chetto1983/aura/internal/mcpregistry"
	"github.com/jackc/pgx/v5/pgxpool"
)

// mcp_registry.go is how every path in this binary — the daemon's board, the daemon's
// mount, and every `aura mcp` verb — reaches the ONE MCP server registry.
//
// It replaces a JSON file that had become impossible to reason about. The file was read in
// two places and written in one, so a board could list a server no write path could see;
// it was root-owned inside a container volume, so nothing outside that container could
// inspect it when it went wrong; and it went wrong — twice in one afternoon it was found
// truncated to an empty server map, taking every configured server with it, with no audit
// row and no way to tell what had written it. The registry is in Postgres now, next to the
// MCP audit trail (migration 0022) and the per-identity OAuth grants (0100).

var (
	mcpDBOnce sync.Once
	mcpDBPool *pgxpool.Pool
	mcpDBCfg  *config.Config
	mcpDBErr  error

	registryOnce sync.Once
	registry     *mcpregistry.Store
	registryErr  error
)

// mcpDB opens the ONE pool this binary's MCP paths share — the registry here and the
// OAuth grant store in mcp_tools.go.
//
// One pool for the process, not one per call: the daemon's board reads the registry on
// every request, and a pool per request is a connection storm. One pool for BOTH, not one
// each: they are the same database, read by the same process, under the same config, and a
// daemon holding two private pools spends twice the `max_conns` to learn that.
//
// Every other verb in this binary opens a pool, uses it and closes it. These two cannot —
// they are read on the request path — so the pool lives as long as the process, and
// closeMCPDB is how anything that outlives a single command gets it back.
func mcpDB(ctx context.Context) (*pgxpool.Pool, *config.Config, error) {
	mcpDBOnce.Do(func() {
		mcpDBCfg = config.LoadDB()
		mcpDBPool, mcpDBErr = db.Open(ctx, &mcpDBCfg.DB)
	})
	return mcpDBPool, mcpDBCfg, mcpDBErr
}

// mcpRegistry returns the process-wide registry store.
func mcpRegistry(ctx context.Context) (*mcpregistry.Store, error) {
	registryOnce.Do(func() {
		pool, cfg, err := mcpDB(ctx)
		if err != nil {
			registryErr = fmt.Errorf("mcp registry: open database: %w", err)
			return
		}
		registry, registryErr = mcpregistry.NewStore(pool, cfg.AuthulaSecret)
	})
	return registry, registryErr
}

// loadManagedMCPConfig reads the whole registry as the ManagedConfig shape the rest of the
// binary already speaks.
//
// It takes no context and returns none of the plumbing on purpose: it is called from
// nineteen places that only ever wanted "the current servers", and every one of them used
// to also carry a filesystem path so it could write the file back. There is no path any
// more, which is the point — a caller can no longer hold a stale copy of a file and save it
// over somebody else's change.
//
// The read is not bounded. The late mount, which reads under a server lock that Close must not
// wait on, uses loadManagedMCPConfigContext instead.
func loadManagedMCPConfig() (mcp.ManagedConfig, error) {
	return loadManagedMCPConfigContext(context.Background())
}

// loadManagedMCPConfigContext is loadManagedMCPConfig bounded by ctx. It is a var so tests can
// swap in an in-memory registry. That is the same seam LibreChat draws between its Mongo-backed
// ServerConfigsDB and its in-memory ServerConfigsCache: one interface, more than one storage.
// Without it every `aura mcp` unit test would need a live Postgres to assert its own argument
// parsing.
var loadManagedMCPConfigContext = func(ctx context.Context) (mcp.ManagedConfig, error) {
	store, err := mcpRegistry(ctx)
	if err != nil {
		return mcp.ManagedConfig{}, err
	}
	return store.List(ctx)
}

// saveManagedMCPConfig applies doc and records one audit row, in a single transaction.
//
// Both halves commit or neither does. The file-based registry bought that with a
// temp→tx→rename dance (D-04); with the servers in Postgres beside the ledger it is just a
// transaction, and there is no half-written file to clean up when a process dies mid-write.
//
// A nil pool is the pool-free caller (a unit test driving a mutating function directly,
// never the real dispatch): the servers still land, unaudited, which mcpWriteManagedConfig
// has already refused under server_production before calling here.
var saveManagedMCPConfig = func(ctx context.Context, pool *pgxpool.Pool, doc mcp.ManagedConfig, in mcpmanager.MCPAuditInsert) error {
	store, err := mcpRegistry(ctx)
	if err != nil {
		return err
	}
	if pool == nil {
		return applyManagedMCPConfig(ctx, store, doc, in.ActorIdentityID)
	}
	return db.WithTx(ctx, pool, func(q *sqlc.Queries) error {
		if err := mcpmanager.InsertMCPAuditTx(ctx, q, in); err != nil {
			return err
		}
		return applyManagedMCPConfig(ctx, store.Tx(q), doc, in.ActorIdentityID)
	})
}

// applyManagedMCPConfig makes the registry match doc: every server in it is upserted, any
// server no longer in it is removed with what people answered for it, and its profiles and active
// profile are saved.
//
// The callers all follow the same shape — read the whole config, change one thing, save it
// back — which is only safe because the whole document round-trips. actor is recorded on
// the rows it creates.
//
// PrepareForWrite runs first, so a malformed server or a backdoor-shaped launch declaration
// is refused here rather than persisted and discovered at the next mount.
func applyManagedMCPConfig(ctx context.Context, store *mcpregistry.Store, doc mcp.ManagedConfig, actor string) error {
	if err := mcp.PrepareForWrite(&doc); err != nil {
		return err
	}
	current, err := store.List(ctx)
	if err != nil {
		return err
	}
	for name, server := range doc.MCPServers {
		if err := store.Upsert(ctx, mcpregistry.Entry{
			Name:     name,
			Server:   server,
			Profiles: profilesFor(doc, name),
		}, actor); err != nil {
			return err
		}
	}
	for name := range current.MCPServers {
		if _, kept := doc.MCPServers[name]; kept {
			continue
		}
		if err := store.Remove(ctx, name); err != nil {
			return err
		}
	}
	names, err := changedHands(current, doc)
	if err != nil {
		return err
	}
	for _, name := range names {
		if err := store.ForgetConsents(ctx, name, mcptools.NamePrefix(name)); err != nil {
			return err
		}
	}
	return store.SaveProfiles(ctx, doc)
}

// changedHands names the servers that come or go between current and next: what people answered for
// a name must not pass to the next server called that. A name that comes is cleaned too, for the
// answers left by the removals that happened before removals cleaned up (2027-01-01).
//
// A recipe that is on by default is there without a row, and its row is only an override of it. So
// a name whose row comes or goes, as at the first disable, is still the same server when the source
// behind it is the same.
func changedHands(current, next mcp.ManagedConfig) ([]string, error) {
	_, before, err := mcpmanager.RuntimeSet(current)
	if err != nil {
		return nil, err
	}
	_, after, err := mcpmanager.RuntimeSet(next)
	if err != nil {
		return nil, err
	}
	before, after = withRows(before, current), withRows(after, next)
	var names []string
	for name := range before {
		if _, stays := after[name]; !stays {
			names = append(names, name)
		}
	}
	for name, server := range after {
		if old, was := before[name]; !was || old.Source != server.Source {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names, nil
}

func withRows(runnable map[string]mcp.ManagedServer, doc mcp.ManagedConfig) map[string]mcp.ManagedServer {
	all := make(map[string]mcp.ManagedServer, len(runnable)+len(doc.MCPServers))
	maps.Copy(all, runnable)
	maps.Copy(all, doc.MCPServers)
	return all
}

// profilesFor collects the profiles a server belongs to. Membership rides the server's own
// row, so it is rebuilt from the document rather than stored apart from it — which is what
// used to let an install write the server and forget the profile.
func profilesFor(doc mcp.ManagedConfig, name string) []string {
	var out []string
	for profile, cfg := range doc.Profiles {
		if slices.Contains(cfg.Servers, name) {
			out = append(out, profile)
		}
	}
	return out
}

// mcpRuntimeSet resolves what this host will actually mount: the registry's servers plus
// the catalog recipes that are on by default (D-08), without those of a module that is off,
// split into runnable configs and the policy map.
//
// It is read live rather than snapshotted at boot. The snapshot is what broke: config.Load
// took a copy of the registry at process start, the cockpit board served that copy, and
// every write path went to the real registry — so an operator could remove a server, get a
// success, and watch it stay on the board until a restart.
func mcpRuntimeSet() (map[string]mcp.ServerConfig, map[string]mcp.ManagedServer, error) {
	return mcpRuntimeSetContext(context.Background())
}

// mcpRuntimeSetContext is mcpRuntimeSet with its registry read bounded by ctx.
func mcpRuntimeSetContext(ctx context.Context) (map[string]mcp.ServerConfig, map[string]mcp.ManagedServer, error) {
	doc, err := loadManagedMCPConfigContext(ctx)
	if err != nil {
		return nil, nil, err
	}
	servers, policies, err := mcpmanager.RuntimeSet(doc)
	if err != nil {
		return nil, nil, err
	}
	// Only policies: servers holds the stdio ones, and a module's recipe is an HTTP sidecar.
	dropModulesOff(ctx, policies)
	return servers, policies, nil
}
