package agui

import (
	"context"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
	"github.com/chetto1983/aura/internal/secret"
	"github.com/chetto1983/aura/internal/skills"
)

// governance_api.go is the Phase-28 thin REST adapter over the Wave-0 governance seams
// (GOV-01/02/03). Six read-only GET routes project the MCP registry, the skills
// lifecycle + audit ledger, and the scheduler tasks + run history onto flat JSON. There
// is NO business logic here: each handler nil-checks its provider (503 when unwired),
// makes ONE provider call, and projects to JSON — mirroring graph_api.go. The static MCP
// list always renders; the live per-server probe is a SEPARATE per-row request so a hung
// server isolates to its own row (28-RESEARCH Hard Problem 3).
//
// The routes are registered on the agui Server.Mux under the /api/ carve-out; the
// PARENT-mux mount behind RequireAuth is cmd/aura/serve_webui.go's job (the whole-origin
// gate is inherited, no second auth check here — never a bare /api/). Every wire error
// passes through sanitizeErr (no DSN/token/host leak); env VALUES are NEVER serialized —
// only IsSecretEnvKey-flagged env KEY names appear as redacted chips (T-28-02-01).

// defaultProbeTimeout bounds a single live MCP probe. It was 3 s (28-RESEARCH Hard Problem 3,
// sized for a local stdio spawn); a remote server behind a slow gateway -- Shotstack, ~1 s a
// request and several requests to open a session -- failed it and showed "dial failed" while
// mounted and working (VM, 2026-09-23), so it is the 15 s a request-path mount gets. A hung or
// dead server fails ONLY its own row because each probe is its own request under this
// per-request deadline. Tests override s.probeTimeout to keep the deadline-honoring path
// fast; a zero value falls back here.
const defaultProbeTimeout = 15 * time.Second

// defaultRunHistoryLimit / defaultRunHistoryOffset are the GOV-03 run-history pagination
// defaults (28-RESEARCH §REST Endpoint Shapes: limit 25, offset 0) applied when the query
// params are absent or unparseable. The store clamps both to a safe int32 range.
const (
	defaultRunHistoryLimit  = 25
	defaultRunHistoryOffset = 0
)

// mcpEnvChip is one MCP env entry rendered for the board: the KEY name plus a redacted
// flag when the key looks sensitive (secret.IsSecretEnvKey). The VALUE is NEVER carried —
// an env value can hold a token/DSN, so it never crosses to the wire (T-28-02-01).
type mcpEnvChip struct {
	Key      string `json:"key"`
	Redacted bool   `json:"redacted"`
}

// mcpServerRow is one GOV-01 MCP-governance row: the static status snapshot fields plus
// the configured source/profile/risk-policy fields and redacted env-KEY chips. lastError is
// RedactSecrets-cleaned before it reaches here.
type mcpServerRow struct {
	Name         string       `json:"name"`
	Source       string       `json:"source"`
	Trust        string       `json:"trust"`
	RiskPolicy   string       `json:"riskPolicy"`
	Runtime      string       `json:"runtime"`
	StartupState string       `json:"startupState"`
	AuthStatus   string       `json:"authStatus"`
	Profiles     []string     `json:"profiles"`
	EnvKeys      []mcpEnvChip `json:"envKeys"`
	Removable    bool         `json:"removable"`
	LastError    string       `json:"lastError,omitempty"`
	connectorWords
}

// skillRow is one GOV-02 skills-governance row. It is the projection shared by the active
// list (from skills.Skill) and the archived list (from skills.StageSkill). A field
// with no source on a given stage renders as "" (A2: never fabricated) and the omitempty
// keys drop. CRITICALLY there is no run/activate/action field — an archived row is
// non-runnable by construction (T-28-02-04 / GOV-02 prohibition #1).
//
// Always is the frontmatter always-block flag: it costs context on EVERY turn, so the
// board marks it on the row rather than burying it one click deep in the detail.
type skillRow struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Type        string `json:"type"`
	Always      bool   `json:"always,omitempty"`
	Language    string `json:"language,omitempty"`
	ContentHash string `json:"contentHash,omitempty"`
	// Owned says the caller may write to this skill: it sits under the root
	// skills.Writer.For(identity) addresses. A house skill and one shared with the caller
	// are both listed and both false — they are theirs to READ and RUN, never to archive or
	// delete (amendment #218). It carries NO omitempty on purpose: false is the value the
	// cockpit must act on, and an absent key would render as an enabled button.
	Owned bool `json:"owned"`
}

// skillAuditRow is the safe wire projection for one audit ledger row. It deliberately
// omits PausedStateToken and IdentityID: those are authorization/resume internals that do
// not belong in the read-only board response. The parent mux gates this route with
// governance.read, and this DTO is the second line of defense if more fields land on the
// domain row later.
type skillAuditRow struct {
	ID                string                `json:"ID"`
	CreatedAt         time.Time             `json:"CreatedAt"`
	ActorID           string                `json:"ActorID"`
	SkillName         string                `json:"SkillName"`
	Action            skills.AuditAction    `json:"Action"`
	ContentHash       string                `json:"ContentHash"`
	ApprovalSource    skills.ApprovalSource `json:"ApprovalSource"`
	GateRecommended   bool                  `json:"GateRecommended"`
	GateTaken         bool                  `json:"GateTaken"`
	BlocklistOverride bool                  `json:"BlocklistOverride"`
}

// registerGovernanceRoutes mounts the read-only governance routes on the supplied mux
// using Go 1.22 method-pattern routing. They are SPECIFIC method+path siblings under the
// /api/ carve-out — never a bare /api/. The
// parent-mux mount behind RequireAuth lives in cmd/aura/serve_webui.go.
func (s *Server) registerGovernanceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/governance/mcp", s.handleMCPList)
	mux.HandleFunc("GET /api/governance/mcp/{name}/probe", s.handleMCPProbe)
	mux.HandleFunc("GET /api/governance/mcp/{name}/tools", s.handleMCPTools)
	mux.HandleFunc("GET /api/governance/skills", s.handleSkillsList)
	mux.HandleFunc("GET /api/governance/skills/audit", s.handleSkillsAudit)
	mux.HandleFunc("GET /api/governance/skills/{name}/body", s.handleSkillBody)
	mux.HandleFunc("GET /api/governance/scheduler", s.handleSchedulerList)
	mux.HandleFunc("GET /api/governance/scheduler/{id}/runs", s.handleSchedulerRuns)
}

// handleMCPList serves GET /api/governance/mcp (GOV-01): the static, fast, always-rendering
// MCP server list. Rows come from manager.SnapshotStatus (deterministic by-name order); for
// each server the env entries are projected to redacted KEY chips (value never sent) and the
// lastError is RedactSecrets-cleaned. Zero servers → 200 {servers: []} (the board still
// renders). An unwired provider → 503.
func (s *Server) handleMCPList(w http.ResponseWriter, _ *http.Request) {
	if s.governance.MCP == nil {
		http.Error(w, "mcp board not configured", http.StatusServiceUnavailable)
		return
	}
	doc := s.governance.MCP.Servers()
	removable, leftOut := s.governance.MCP.RemovableServers(), s.governance.MCP.LeftOut()
	statuses := mcpmanager.SnapshotStatus(doc)
	rows := make([]mcpServerRow, 0, len(statuses))
	for _, st := range statuses {
		server := doc.MCPServers[st.Name]
		// A server nothing has ruled out is "unknown" until the registry is asked. Asking
		// is the difference between a board that describes the config and a board that
		// describes the process.
		switch {
		case st.StartupState != mcpmanager.StartupUnknown:
		case leftOut[st.Name]:
			st.StartupState = mcpmanager.StartupLeftOut
		case s.governance.MCP.Mounted(st.Name):
			st.StartupState = mcpmanager.StartupReady
		}
		rows = append(rows, mcpServerRow{
			connectorWords: s.wordsOf(st.Name, server),
			Name:           st.Name,
			Source:         server.Source,
			Trust:          st.Trust,
			RiskPolicy:     st.Trust,
			Runtime:        st.Runtime,
			StartupState:   st.StartupState,
			AuthStatus:     st.AuthStatus,
			Profiles:       mcpProfiles(doc, st.Name),
			EnvKeys:        envChips(server.Env),
			Removable:      removable[st.Name],
			LastError:      mcp.RedactSecrets(st.LastError),
		})
	}
	writeJSON(w, map[string]any{"servers": rows})
}

func mcpProfiles(doc mcp.ManagedConfig, server string) []string {
	profiles := make([]string, 0, len(doc.Profiles))
	for profile, cfg := range doc.Profiles {
		if slices.Contains(cfg.Servers, server) {
			profiles = append(profiles, profile)
		}
	}
	sort.Strings(profiles)
	return profiles
}

// envChips projects a server's `KEY=VALUE` env slice onto redacted KEY chips. The VALUE is
// dropped entirely — only the KEY name (split at the first '=') and an IsSecretEnvKey flag
// reach the wire, so a token/DSN value can never leak (T-28-02-01). A keyless entry is
// skipped.
func envChips(env []string) []mcpEnvChip {
	chips := make([]mcpEnvChip, 0, len(env))
	for _, entry := range env {
		key := entry
		if before, _, ok := strings.Cut(entry, "="); ok {
			key = before
		}
		if key == "" {
			continue
		}
		chips = append(chips, mcpEnvChip{Key: key, Redacted: secret.IsSecretEnvKey(key)})
	}
	return chips
}

// handleMCPProbe serves GET /api/governance/mcp/{name}/probe (GOV-01): how one connector stands,
// with a bounded LIVE doctor + tool-count probe where one can be made without starting a box. The {name} is looked up in the LOADED config (404 if
// absent — Prohibition #5: configured-servers-only, never a body-supplied URL/command); the
// probe then runs under context.WithTimeout(r.Context(), 15s) so a hung/dead server resolves
// to a sanitized error result for ITS row only (200, isolated) and never stalls siblings.
func (s *Server) handleMCPProbe(w http.ResponseWriter, r *http.Request) {
	if s.governance.MCP == nil {
		http.Error(w, "mcp board not configured", http.StatusServiceUnavailable)
		return
	}
	name := r.PathValue("name")
	doc := s.governance.MCP.Servers()
	server, ok := doc.MCPServers[name]
	if !ok {
		// Configured-servers-only: an unknown name never dials anything (T-28-02-02).
		http.Error(w, "mcp server not found", http.StatusNotFound)
		return
	}
	ctx, cancel := context.WithTimeout(scopedCtx(r.Context()), s.probeDeadline())
	defer cancel()
	// Aura uses nothing of a server switched off, blocked or left out of the profile.
	off := (server.Enabled != nil && !*server.Enabled) || doc.NormalizedTrust(name) == mcp.TrustBlocked ||
		s.governance.MCP.LeftOut()[name]
	res, facts := s.lookAtConnector(ctx, name, server, off)
	// The probe already redacts its own Detail/Err; sanitizeErr is the belt-and-suspenders
	// over the wire string. A timeout/dial failure is OK=false (200, isolated), not a 5xx.
	res.Detail = SanitizeString(res.Detail)
	res.Err = SanitizeString(res.Err)
	writeJSON(w, connectorProbe{ProbeResult: res, State: connectorState(facts)})
}

// probeDeadline resolves the per-probe timeout, falling back to defaultProbeTimeout when
// the test override is unset (zero). Kept off the constructor so production uses 3s and
// tests can shrink it to exercise the deadline-honoring path quickly.
func (s *Server) probeDeadline() time.Duration {
	if s.probeTimeout > 0 {
		return s.probeTimeout
	}
	return defaultProbeTimeout
}

// handleSkillsList serves GET /api/governance/skills?stage=active|archived (GOV-02): the
// active tab reads the Loader snapshot; archived reads the metadata reader (never a
// mounted body — GOV-02 prohibition #1). Archived rows carry NO action/run field by
// construction (the projection has none). An unknown stage → 400, which now includes the
// retired "pending"; an empty stage → active. An unwired provider → 503; a backend error
// → sanitized 502.
func (s *Server) handleSkillsList(w http.ResponseWriter, r *http.Request) {
	if s.governance.Skills == nil {
		http.Error(w, "skills board not configured", http.StatusServiceUnavailable)
		return
	}
	stage := r.URL.Query().Get("stage")
	if stage == "" {
		stage = stageActive
	}
	// scopedCtx, not r.Context(): the board answers for the authenticated principal's own
	// library (amendment #214), falling back to the seeded `local` identity on the
	// no-principal dev path exactly as every other owner-scoped read here does.
	ctx := scopedCtx(r.Context())
	switch stage {
	case stageActive:
		writeJSON(w, map[string]any{"skills": activeSkillRows(s.governance.Skills.ActiveSkills(ctx), s.governance.Skills.WritableRoot(ctx), s.governance.Skills.WritableHouseRoot(ctx))})
	case skills.StageArchived:
		staged, err := s.governance.Skills.ArchivedSkills(ctx)
		if err != nil {
			writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": sanitizeErr(err)})
			return
		}
		writeJSON(w, map[string]any{"skills": stageSkillRows(staged)})
	default:
		http.Error(w, "unknown skills stage", http.StatusBadRequest)
	}
}

// handleSkillBody serves GET /api/governance/skills/{name}/body (GOV-02): the markdown
// body of ONE active skill, so the cockpit detail can show what the skill actually tells
// the agent to do — the one thing you open that pane for, and the one thing the metadata
// projection never carried.
//
// It resolves through SkillBody, which reads the SAME loader snapshot ActiveSkills lists,
// so the answerable set is exactly the active set: an archived (or unknown) name → 404,
// never a path read. That keeps GOV-02 prohibition #1 intact — an out-of-manifest body
// stays unreadable — while an ACTIVE body is already in the model's context every turn,
// so showing it to an authenticated governance.read operator exposes nothing new.
func (s *Server) handleSkillBody(w http.ResponseWriter, r *http.Request) {
	if s.governance.Skills == nil {
		http.Error(w, "skills board not configured", http.StatusServiceUnavailable)
		return
	}
	name := r.PathValue("name")
	body, ok := s.governance.Skills.SkillBody(scopedCtx(r.Context()), name)
	if !ok {
		http.Error(w, "skill not found", http.StatusNotFound)
		return
	}
	writeJSON(w, map[string]string{"name": name, "body": body})
}

// stageActive names the active lifecycle stage (the Loader snapshot), the default stage when
// ?stage is absent. The archived stage name lives in the skills package
// (skills.StageArchived) so the reader and the board agree on one vocabulary.
const stageActive = "active"

// activeSkillRows projects the loaded active skills onto the board row shape — the body is
// NEVER carried (the manifest-visible metadata only). No action field: read-only board.
// houseRoot is the deployment root when this caller may write it and "" when they may not, so
// an operator's board offers the verbs on house policy and a tenant's does not. DirWithin("")
// is false by construction, which is why no boolean is threaded beside it.
func activeSkillRows(loaded []skills.Skill, writableRoot, houseRoot string) []skillRow {
	rows := make([]skillRow, 0, len(loaded))
	for _, sk := range loaded {
		rows = append(rows, skillRow{
			Name:        sk.Name,
			Description: sk.Description,
			Type:        sk.Type,
			Always:      sk.Always,
			Language:    sk.Language,
			// A builtin is never owned, by anybody. It is product code rather than house
			// policy — MaterializeBuiltins rewrites it at the next boot whenever the on-disk
			// bytes differ — so Archive and Delete are changes that undo themselves one
			// restart later, and a button that lies is worse than no button.
			Owned: !skills.IsBuiltin(sk.Name) &&
				(skills.DirWithin(writableRoot, sk.Dir) || skills.DirWithin(houseRoot, sk.Dir)),
		})
	}
	return rows
}

// stageSkillRows projects pending/archived StageSkills onto the board row shape. StageSkill
// already excludes the body (GOV-02 prohibition #1); the row adds no action field, so a
// pending row is non-runnable by construction (T-28-02-04).
func stageSkillRows(staged []skills.StageSkill) []skillRow {
	rows := make([]skillRow, 0, len(staged))
	for _, sk := range staged {
		rows = append(rows, skillRow{
			Name:        sk.Name,
			Description: sk.Description,
			Type:        sk.Type,
			Language:    sk.Language,
			ContentHash: sk.ContentHash,
			// The archive listing is read from the caller's OWN stage root
			// (skillsBoardAdapter.archiveDir == Roots.WritableRoot()/archived), so every row
			// that reaches here is by construction one this caller can restore. There is no
			// house-archived row to confuse it with: the board never lists one.
			Owned: true,
		})
	}
	return rows
}

// handleSkillsAudit serves GET /api/governance/skills/audit (GOV-02): the append-only
// ledger rows newest-first via AuditStore.List. ?limit (store default 100 when absent) and
// ?since (RFC3339, optional lower bound) narrow the page. An unwired provider → 503; a
// backend error → sanitized 502; an empty ledger → 200 {rows: []}.
func (s *Server) handleSkillsAudit(w http.ResponseWriter, r *http.Request) {
	if s.governance.Skills == nil {
		http.Error(w, "skills board not configured", http.StatusServiceUnavailable)
		return
	}
	filter := skills.AuditFilter{}
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n := parseLimit(raw); n > 0 {
			filter.Limit = n
		}
	}
	if raw := r.URL.Query().Get("since"); raw != "" {
		if t, err := time.Parse(time.RFC3339, raw); err == nil {
			filter.Since = t
		}
	}
	rows, err := s.governance.Skills.AuditLog(r.Context(), filter)
	if err != nil {
		writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": sanitizeErr(err)})
		return
	}
	if rows == nil {
		rows = []skills.AuditRow{}
	}
	writeJSON(w, map[string]any{"rows": skillAuditRows(rows)})
}

func skillAuditRows(rows []skills.AuditRow) []skillAuditRow {
	out := make([]skillAuditRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, skillAuditRow{
			ID:                row.ID,
			CreatedAt:         row.CreatedAt,
			ActorID:           row.ActorID,
			SkillName:         row.SkillName,
			Action:            row.Action,
			ContentHash:       row.ContentHash,
			ApprovalSource:    row.ApprovalSource,
			GateRecommended:   row.GateRecommended,
			GateTaken:         row.GateTaken,
			BlocklistOverride: row.BlocklistOverride,
		})
	}
	return out
}
