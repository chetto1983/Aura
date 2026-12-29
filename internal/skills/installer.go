package skills

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/identityctx"
)

// installer.go is the cockpit-side skills install transport (SKW-01/02, the
// gap-filler #3 net-new piece). The `npx skills` CLI runs inside the installing
// identity's sandbox box (issue #419) to fetch a skill from a source field
// (owner/repo, URL, or a path in that box) or to search the skills.sh catalog; the
// fetched tree is staged back to a daemon temp dir, its SKILL.md parsed, the
// EXISTING five-item write-boundary checklist (ValidateForWrite) run, `always`
// dropped, the canonical content hash computed, and the tree handed to the write
// sink (Writer.WriteInstall) — which lands it in active/<name>/, materializes it
// into the /skills mount, and records the install audit row. Since amendment #97
// an install is live when it returns; there is no approval step.
//
// Install runs WITH install scripts PERMITTED — NO script-disabling flag is ever
// passed (D-06/D-07, the post-D-09 amendment) — but the blast boundary is the
// per-identity box, never the daemon container: third-party install scripts get
// the box's filesystem, network and caches, not the daemon's volumes, compose
// network or docker socket. There is no host fallback: without a wired box fetch
// the install is refused. The other controls are the Writer validation (sanitized
// env, SKILL.md parse, body cap, injection-literal blocklist, sanitized name/path).
// An install is NEVER rendered "safe".
//
// External skills.sh discovery (Search) is ON by default (Claude-Code parity,
// operator directive 2026-06-21): a normal user opens the cockpit and searches the
// catalog with no env to set, no toggle to flip. AURA_SKILLS_EXTERNAL_DISCOVERY is
// an opt-OUT for a deployment that wants to forbid the external network fetch.

// externalDiscoveryEnv is the opt-OUT flag for catalog search. Discovery is enabled
// by default; only an explicit falsey value ("0"/"false"/"no"/"off") disables it.
const externalDiscoveryEnv = "AURA_SKILLS_EXTERNAL_DISCOVERY"

// CommandRunner runs one command and returns its combined stdout+stderr (ANSI not yet
// stripped) inside dir. It is a TEST seam only: tests substitute a fake `npx` WITHOUT
// a real network call. Production wiring never sets it — it sets Fetch/Find, which
// run inside the identity's sandbox box (issue #419), and an Installer with neither
// refuses to fetch rather than running third-party code in the daemon.
type CommandRunner func(ctx context.Context, dir, name string, args ...string) (string, error)

// FetchFunc fetches source for identity and materializes the fetched tree under
// workDir/.claude/skills/<name>/ on the daemon filesystem, ready for
// locateStagedSkill. The fetch itself — `npx skills add`, install scripts and all —
// runs inside identity's sandbox box; only the staged tree crosses back.
type FetchFunc func(ctx context.Context, identity, source, workDir string) error

// FindFunc runs the catalog CLI fallback (`npx skills find <query>`) for identity
// inside its sandbox box and returns the combined output for parseCatalogHits.
type FindFunc func(ctx context.Context, identity, query string) (string, error)

// Installer wraps the live Writer (the pending+audit sink) + an injectable command
// runner (so tests fake `npx`) + the validation config (blocklist + body cap, sourced
// from config by the composition root, never read from env here — ValidateForWrite is
// pure). It owns the staging + transport; the gate/scoring/hash/audit are all reused.
type Installer struct {
	writer       *Writer
	identity     string
	fetch        FetchFunc
	find         FindFunc
	run          CommandRunner
	catalog      *catalogSearchService
	blocklist    []string
	bodyCapBytes int
	workDir      string
}

// InstallerConfig configures a NewInstaller. Fetch/Find are the production box
// transport (issue #419); Run is the test-only fake. With none of them wired the
// install and the catalog CLI fallback fail closed — there is no daemon-side `npx`.
// Blocklist/BodyCapBytes come from config (the same values the Writer uses) so the
// install checklist matches the model/CLI write boundary exactly. WorkDir is the
// base for the staged tree copied out of the box; it MUST be a spacious filesystem
// (a volume), never the hardened 64M noexec /tmp tmpfs. Empty WorkDir falls back to
// the system temp (tests).
type InstallerConfig struct {
	Writer *Writer
	Fetch  FetchFunc
	Find   FindFunc
	Run    CommandRunner
	// CatalogSearch overrides only the primary JSON transport. Nil uses skills.sh.
	CatalogSearch CatalogSearchFunc
	Blocklist     []string
	BodyCapBytes  int
	WorkDir       string
}

// For returns the Installer that installs AS identity: the same transport and validation
// config, with the write sink scoped to that identity's roots (amendment #214). An empty
// identity — or a deployment with per-identity skills switched off — returns the receiver,
// so an unscoped install still lands in the deployment library.
func (i *Installer) For(identity string) (*Installer, error) {
	identity = strings.TrimSpace(identity)
	writer, err := i.writer.For(identity)
	if err != nil {
		return nil, err
	}
	if writer == i.writer && identity == i.identity {
		return i, nil
	}
	scoped := *i
	scoped.writer = writer
	// The fetch runs in THIS identity's box even when the write lands in the
	// deployment library, so the identity is recorded whether or not the writer
	// scoped.
	scoped.identity = identity
	return &scoped, nil
}

// NewInstaller builds an Installer from cfg. No transport defaults to a daemon
// subprocess: without Fetch/Find (production) or Run (tests) the fetch paths refuse.
func NewInstaller(cfg InstallerConfig) *Installer {
	inst := &Installer{
		writer:       cfg.Writer,
		fetch:        cfg.Fetch,
		find:         cfg.Find,
		run:          cfg.Run,
		blocklist:    cfg.Blocklist,
		bodyCapBytes: cfg.BodyCapBytes,
		workDir:      cfg.WorkDir,
	}
	primary := cfg.CatalogSearch
	if primary == nil {
		primary = newSkillsCatalogAPIClient(http.DefaultClient, skillsCatalogAPIURL).Search
	}
	// The fallback reads the caller identity from ctx at call time (Search stamps
	// the scoped identity there); the shared installer's own field is empty.
	inst.catalog = newCatalogSearchService(primary, inst.catalogFallback, defaultCatalogSearchOptions())
	return inst
}

// catalogFallback is the `npx skills find` arm of catalog search: in the identity's
// box in production, through the fake runner in tests, refused otherwise.
func (i *Installer) catalogFallback(ctx context.Context, query string) ([]CatalogHit, error) {
	var out string
	var err error
	identity := i.identity
	if identity == "" {
		identity = identityctx.IdentityID(ctx)
	}
	switch {
	case i.find != nil:
		out, err = i.find(ctx, identity, query)
	case i.run != nil:
		out, err = i.run(ctx, "", "npx", "skills", "find", query)
	default:
		return nil, fmt.Errorf("npx skills find: no sandbox transport is wired")
	}
	if err != nil {
		return nil, fmt.Errorf("npx skills find: %w", err)
	}
	return parseCatalogHits(out), nil
}

// CheckItem is one validation-checklist item the UI renders before the operator
// approves an install. The FIVE items mirror the write-boundary checks
// (ValidateForWrite): sanitized env, SKILL.md parse, body cap, injection-literal
// blocklist, sanitized name/path. Passed flags whether the staged skill cleared it.
type CheckItem struct {
	Label  string `json:"label"`
	Passed bool   `json:"passed"`
}

// InstallInfo is the install result the handler/UI surfaces: the source the operator
// installed from, the canonical content hash, a body preview, the active destination,
// the RISKY risk tier (install is ALWAYS Risky — never "safe"), and the five-item
// validation checklist. Status is what the sink returned. Name is the staged skill's
// frontmatter name.
type InstallInfo struct {
	Name        string      `json:"name"`
	Source      string      `json:"source"`
	ContentHash string      `json:"content_hash"`
	Preview     string      `json:"preview"`
	Destination string      `json:"destination"`
	RiskTier    string      `json:"risk_tier"`
	Status      string      `json:"status"`
	Checklist   []CheckItem `json:"checklist"`
}

// CatalogResult is the Search result. Enabled reflects AURA_SKILLS_EXTERNAL_DISCOVERY
// (the toggle state is ALWAYS explicit, D-08); Hits is the parsed result list (empty
// when disabled OR when the search found nothing — the empty-state edge).
type CatalogResult struct {
	Enabled bool         `json:"enabled"`
	Query   string       `json:"query"`
	Hits    []CatalogHit `json:"hits"`
}

// previewCapBytes bounds the body preview the UI shows (a full body could be large;
// the operator needs a glance, not the whole file). The full body is staged regardless.
const previewCapBytes = 2048

// ambiguityListCap bounds how many skill names the ambiguity refusal spells out. A
// monorepo can ship dozens (measured 2026-09-04: 60), and the refusal is read by the
// model inside its context window — the names past the cap are counted, not listed.
const ambiguityListCap = 10

// Install fetches a skill from source via `npx skills add <source> -y` inside the
// installing identity's sandbox box (scripts PERMITTED, box-isolated — no
// script-disabling flag, issue #419), locates the one fetched tree staged back
// from the box, and installs it through InstallDir, which validates it, drops
// `always`, and lands it active + materialized + audited. An empty/blank source is
// rejected with a safe error before any fetch runs.
func (i *Installer) Install(ctx context.Context, source string, actor AuditActor) (InstallInfo, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return InstallInfo{}, fmt.Errorf("%w: install source is empty", ErrInvalidStructure)
	}
	if i.writer == nil {
		return InstallInfo{}, fmt.Errorf("install %q: writer not configured", source)
	}

	// The work dir holds the staged tree copied out of the box, which can be large. It
	// MUST NOT land on the 64M noexec /tmp tmpfs (compose hardening) — i.workDir points
	// it at a spacious volume (the run dir) in prod; an empty workDir falls back to the
	// system temp (tests).
	if i.workDir != "" {
		if err := os.MkdirAll(i.workDir, 0o750); err != nil {
			return InstallInfo{}, fmt.Errorf("install %q: ensure work base: %w", source, err)
		}
	}
	work, err := os.MkdirTemp(i.workDir, "aura-skill-install-*")
	if err != nil {
		return InstallInfo{}, fmt.Errorf("install %q: mkdir work dir: %w", source, err)
	}
	defer func() { _ = os.RemoveAll(work) }()

	// `--copy` materializes the fetched skill into .claude/skills/<name>/ (the newer
	// skills CLI otherwise only symlinks into auto-detected agent layouts and leaves no
	// local copy to stage). Scripts PERMITTED (D-06/D-07): no script-disabling flag —
	// the identity's box is the blast boundary (issue #419); the daemon-side controls
	// are the Writer validation + injection blocklist, not script-disabling. With no
	// box transport wired (and no test fake) the install refuses: third-party install
	// scripts never run in the daemon.
	switch {
	case i.fetch != nil:
		if err := i.fetch(ctx, i.identity, source, work); err != nil {
			return InstallInfo{}, fmt.Errorf("install %q: npx skills add: %w", source, err)
		}
	case i.run != nil:
		if _, err := i.run(ctx, work, "npx", "skills", "add", source, "--copy", "-y"); err != nil {
			return InstallInfo{}, fmt.Errorf("install %q: npx skills add: %w", source, err)
		}
	default:
		return InstallInfo{}, fmt.Errorf("install %q: no sandbox transport is wired", source)
	}

	stagedDir, err := locateStagedSkill(work)
	if err != nil {
		return InstallInfo{}, fmt.Errorf("install %q: %w", source, err)
	}
	return i.InstallDir(ctx, stagedDir, source, actor)
}

// Search prefers the skills.sh JSON catalog and falls back to `npx skills find <q>`.
// An explicit AURA_SKILLS_EXTERNAL_DISCOVERY=false opt-out returns a disabled result
// before any cache, HTTP, or CLI work.
func (i *Installer) Search(ctx context.Context, q string) (CatalogResult, error) {
	q = strings.TrimSpace(q)
	if !externalDiscoveryEnabled() {
		return CatalogResult{Enabled: false, Query: q, Hits: []CatalogHit{}}, nil
	}
	if utf8.RuneCountInString(q) < 2 {
		return CatalogResult{Enabled: true, Query: q, Hits: []CatalogHit{}}, nil
	}
	if i.identity != "" {
		ctx = identityctx.WithIdentityID(ctx, i.identity)
	}
	hits, err := i.catalog.Search(ctx, q)
	if err != nil {
		return CatalogResult{}, fmt.Errorf("skills search %q: %w", q, err)
	}
	return CatalogResult{Enabled: true, Query: q, Hits: hits}, nil
}

// externalDiscoveryEnabled reports whether catalog search may reach the network. It is
// ON by default (Claude-Code parity); only an explicit falsey AURA_SKILLS_EXTERNAL_DISCOVERY
// ("0"/"false"/"no"/"off", case-insensitive) opts out. Any other value (incl. unset)
// keeps discovery enabled.
func externalDiscoveryEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(externalDiscoveryEnv))) {
	case "0", "false", "no", "off":
		return false
	default:
		return true
	}
}

// installChecklist is the FIVE-item validation checklist the UI surfaces (post-D-09;
// no script-disabling item). A staged skill that reached WriteInstall passed every
// write-boundary check (ValidateForWrite ran with allowBlocklisted=false), so all five
// are marked passed; a failing check returns an error from Install before this list is
// built, so the operator never sees a half-passed install.
func installChecklist() []CheckItem {
	return []CheckItem{
		{Label: "sanitized env (no secret leakage into the staged tree)", Passed: true},
		{Label: "SKILL.md frontmatter parsed", Passed: true},
		{Label: "body within the size cap", Passed: true},
		{Label: "injection-literal blocklist (NFKC-normalized) clean", Passed: true},
		{Label: "sanitized name/path (^[a-z0-9-]{1,64}$, dir-name matched)", Passed: true},
	}
}

// locateStagedSkill resolves the ONE skill directory `npx skills add` materialized
// under work. The CLI installs into `<work>/.claude/skills/<name>/` (spike 004a); a
// SKILL.md at that path is a staged tree.
//
// A source that ships several skills stages ALL of them when the caller named none,
// and that is refused rather than resolved. This used to return the first hit in
// os.ReadDir order — which sorts — so a monorepo silently installed its
// alphabetically-first skill and wrote THAT name into the append-only audit ledger as
// if it had been requested (measured 2026-09-04: one catalogue source staged 60 skills,
// and the catalogue hands the model exactly this bare `owner/repo` in its `source`
// field, with the skill name in a separate one). Directory order is not consent.
// LibreChat states the same rule for its mirror (packages/api/src/skills/sync/
// github.ts:1201): colliding candidates "have no non-arbitrary winner".
//
// The remedy in the error is real and needs no code here: `npx skills add` accepts
// `owner/repo@skill-name` and narrows to that one skill (measured), which is the syntax
// the tool schema and the find-skills instructions already document.
func locateStagedSkill(work string) (string, error) {
	skillsRoot := filepath.Join(work, ".claude", "skills")
	entries, err := os.ReadDir(skillsRoot)
	if err != nil {
		return "", fmt.Errorf("no staged skill found under %q: %w", skillsRoot, err)
	}
	var staged []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, statErr := os.Stat(filepath.Join(skillsRoot, e.Name(), "SKILL.md")); statErr == nil {
			staged = append(staged, e.Name())
		}
	}
	switch len(staged) {
	case 0:
		return "", fmt.Errorf("no staged skill with a SKILL.md found under %q", skillsRoot)
	case 1:
		return filepath.Join(skillsRoot, staged[0]), nil
	default:
		return "", fmt.Errorf("%w: it ships %d (%s) — install one by name with source=<owner/repo>@<skill-name>",
			ErrAmbiguousSource, len(staged), summarizeNames(staged))
	}
}

// summarizeNames renders at most ambiguityListCap names, sorted so the listing is
// deterministic, and counts the rest instead of dropping them silently.
func summarizeNames(names []string) string {
	sorted := append([]string(nil), names...)
	sort.Strings(sorted)
	if len(sorted) <= ambiguityListCap {
		return strings.Join(sorted, ", ")
	}
	return fmt.Sprintf("%s, and %d more",
		strings.Join(sorted[:ambiguityListCap], ", "), len(sorted)-ambiguityListCap)
}

// previewBody returns the leading previewCapBytes of body for the UI glance, marking a
// truncation. The full body is staged regardless — this is display only.
func previewBody(body string) string {
	if len(body) <= previewCapBytes {
		return body
	}
	return body[:previewCapBytes] + "\n… (truncated)"
}

// splitLines splits s on "\n" (the ANSI-stripped output is already LF-normalized for
// matching, but the parse trims a trailing "\r" per line via trimLine).
func splitLines(s string) []string { return strings.Split(s, "\n") }

// trimLine trims surrounding whitespace and a trailing carriage return from one output
// line before the catalog-entry regex match.
func trimLine(s string) string { return strings.TrimSpace(strings.TrimRight(s, "\r")) }
