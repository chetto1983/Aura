package agui

import (
	"encoding/json"
	"expvar"
	"log/slog"
	"maps"
	"net/http"

	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Mux registers routes using Go 1.22+ method-pattern routing (no chi/gorilla).
// The cockpit and privileged APIs are same-origin only and emit no CORS grants.
func (s *Server) Mux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /readyz", s.handleReadyz)
	mux.Handle("GET /debug/vars", expvar.Handler())
	mux.Handle("GET /metrics", promhttp.Handler())
	mux.HandleFunc("POST /agent/run", s.handleRun)
	// Fix-plan 1.3 Tier B run resume + explicit-Stop (amendment #90 points 3-4).
	// Colocated with their handlers (server_run_resume.go); both answer 404 while
	// the registry is nil (flag off — the surface hides itself entirely).
	mux.HandleFunc("GET /agent/runs/{runID}/events", s.handleRunEvents)
	mux.HandleFunc("POST /agent/runs/{runID}/cancel", s.handleRunCancel)
	// Amendment #132 D-02: the cockpit mid-turn redirect. Same 404-while-nil
	// hiding posture, gated on its OWN flag (AURA_AGUI_RUN_STEER) via
	// SetSteerInbox, independent of AGUIRun.Detach.
	mux.HandleFunc("POST /agent/runs/{runID}/steer", s.handleRunSteer)
	mux.HandleFunc("POST /agent/runs/{runID}/elicitations/{id}", s.handleRunElicitation)
	mux.HandleFunc("GET /agent/runs/{runID}/elicitations", s.handleRunElicitations)
	mux.HandleFunc("GET /threads/{id}/messages", s.handleMessages)
	// DISP-05/D-09 image-proxy: a same-origin SSRF-safe relay for web_result
	// thumbnails/favicons. Mounted under /api/ so it inherits the parent-mux
	// RequireAuth whole-origin gate (cmd/aura/serve_webui.go); never an open relay.
	mux.HandleFunc("GET /api/image-proxy", s.handleImageProxy)
	// The general case of image-proxy: any allowlisted data content type, so a new
	// source costs a URL rather than a new endpoint. Cockpit-only — see handleDataProxy.
	mux.HandleFunc("GET /api/fetch", s.handleDataProxy)
	// CHAT-02 conversation-management subtree (Phase 25). The parent-mux mount
	// behind RequireAuth lives in cmd/aura/serve_webui.go; here the routes are
	// colocated with their handlers so the agui Server.Mux answers them.
	s.registerConversationRoutes(mux)
	// APRV-01/02/03 approval-center routes (Phase 25 plan 25-02). Colocated with their
	// handlers; the parent-mux mount behind RequireAuth (+ RequireCapability on the
	// mutating resolve) lives in cmd/aura/serve_webui.go.
	s.registerApprovalRoutes(mux)
	s.registerMessageDraftRoutes(mux)
	s.registerAssetRoutes(mux)
	s.registerStudioRoutes(mux)
	// WEBSHARE-02/03 (Phase 37F plan 37F-10): the eight share-lifecycle routes across three
	// trust boundaries — owner-scoped CRUD (POST/GET /api/shares, PATCH .../snapshot, DELETE),
	// the D-10 bearer-within-auth internal reads (GET .../data, .../asset/{assetID} —
	// RequireAuth ONLY, no capability, no owner predicate), and the unauthenticated public
	// token routes (GET /s/{token}/data, /s/{token}/asset/{id} — the ONLY unauthenticated
	// handlers in this package). Colocated with their handlers (share_api.go/
	// share_api_internal.go/share_api_public.go); the parent-mux mount (RequireAuth
	// whole-origin + the isPublicShareRoute allowlist admitting /s/... unauthenticated) lives
	// in cmd/aura/serve_webui_share.go (plan 37F-12) — none of that wiring is in this file.
	// share.public is NOT a mount-level RequireCapability wrap (a single POST /api/shares
	// entry answers both the internal and public tier via the JSON body, and Go's ServeMux
	// cannot dispatch on body content) — it is an IN-HANDLER check inside
	// handleShareCreate itself (share_api.go, 37F-13/WEBSHARE-04 SC4 row 8), over the same
	// idAdmin.HasCapability seam RequireCapability would call.
	s.registerShareRoutes(mux)
	// WEBVOICE-01/02/03 web-voice routes (37C-03): POST /api/tts (audio/mpeg + soft
	// char cap), POST /api/stt (transcribe-and-discard, D-08 — no asset/DB row), GET
	// /api/voice/capabilities (SELF-scoped presence probe, never 503). Colocated with
	// their handlers (voice_api.go); the parent-mux mounts (the two POSTs behind
	// agentRunCapability, capabilities RequireAuth-only) live in serve_webui_voice.go.
	s.registerVoiceRoutes(mux)
	// Live view of an agent-browser session (browser_live.go); parent mounts in
	// cmd/aura/serve_webui_browser.go, both behind agentRunCapability.
	s.registerBrowserLiveRoutes(mux)
	s.registerSignInRoutes(mux)
	// WEBSKILL-01 composer skill-picker read route (37D-02): GET /api/composer/skills, the
	// global active-skills snapshot behind plain RequireAuth (D-03/D-04). Colocated with its
	// handler (composer_api.go); the parent-mux mount (bare aguiHandler, RequireAuth-only —
	// NOT governance.read) lives in cmd/aura/serve_webui_composer.go.
	s.registerComposerRoutes(mux)
	// MCP Apps view read route: GET /api/mcp/view, the `ui://` document a mounted
	// server declared, behind the same plain RequireAuth the composer routes inherit.
	// Colocated with its handler (mcp_views_api.go).
	s.registerMCPViewRoutes(mux)
	s.registerFileRoutes(mux)
	s.registerBoardRoutes(mux)
	s.registerCRMRoutes(mux)
	s.registerMailWatchRoutes(mux)
	s.registerMemoryTidyRoutes(mux)
	s.registerMailAlertRoutes(mux)
	s.registerQuietHoursRoutes(mux)
	s.registerDocumentRoutes(mux)
	// GRAPH-01 read-only graph-explorer routes (Phase 27 plan 27-02): GET /api/graph/schema
	// + POST /api/graph/query. Colocated with their handlers; the parent-mux mount behind
	// RequireAuth (no RequireCapability — read-only milestone) lives in
	// cmd/aura/serve_webui.go.
	s.registerGraphRoutes(mux)
	// GOV-01/02/03 read-only governance-board routes (Phase 28 plan 28-02): the six
	// /api/governance/* GETs (MCP list + per-row probe, skills list + audit, scheduler
	// tasks + run history). Colocated with their handlers; the parent-mux mount behind
	// RequireAuth (no RequireCapability — read-only) lives in cmd/aura/serve_webui.go.
	s.registerGovernanceRoutes(mux)
	// The per-identity MCP authorization routes (start/poll/callback/revoke) sit beside
	// the board's reads: same prefix, same capability mounts in cmd/aura.
	s.registerMCPAuthorizationRoutes(mux)
	// MCPW-01/02/03 governance WRITE routes (Phase 29 plan 29-02): POST /api/governance/mcp
	// (install) + PATCH .../{name}/env + POST .../{name}/{trust,enable,disable} + DELETE
	// .../{name}. Colocated with their handlers; the parent-mux mount behind
	// RequireCapability(governance.write) lives in cmd/aura/serve_webui.go.
	s.registerGovernanceWriteRoutes(mux)
	// SETTINGS-01 cockpit Settings page: GET /api/settings (effective model-backend
	// knobs, secrets redacted) + atomic PUT /api/settings/llm-profile +
	// PUT/DELETE /api/settings/{key}. Colocated with their
	// handlers; the parent-mux mount (RequireCapability(governance.read) on GET,
	// governance.write on PUT/DELETE) lives in cmd/aura/serve_webui.go.
	s.registerRemoteAccessRoutes(mux)
	s.registerSettingsRoutes(mux)
	// The appliance update prompt (system_update_api.go); the POSTs are mounted behind
	// identity.create in cmd/aura/serve_webui_musr.go.
	s.registerSystemUpdateRoutes(mux)
	// MUSR-01 admin/user distinction (Phase 36 plan 10, D-03/D-26/D-28): GET /api/me
	// (self-scoped capabilities the SPA reads to hide admin surfaces) + the
	// /api/admin/{identities,audit} + capability grant/revoke surface. Colocated with
	// their handlers; the parent-mux mount (RequireAuth on /api/me, RequireCapability(
	// governance.write) on the admin routes) lives in cmd/aura/serve_webui_musr.go.
	s.registerAuditRoutes(mux)
	// POST /api/me/password: the caller's own password change, self-scoped like GET /api/me
	// and mounted beside it in cmd/aura/serve_webui_musr.go.
	s.registerMePasswordRoutes(mux)
	// Phase 2 plan 07 (RBAC-05/CRED-03/CRED-06/CRED-09): the credit-cap read/write +
	// identity-removal admin routes. Colocated with their handlers
	// (credit_api.go/deprovision_route.go); the parent-mux mount (RequireCapability
	// (governance.write) on the credit routes, RequireCapability(identity.delete) on
	// the removal route -- a DIFFERENT capability, per the checkpoint that gate
	// asymmetry exists to avoid) lives in cmd/aura/serve_webui_musr.go.
	s.registerCreditRoutes(mux)
	s.registerIdentityRemovalRoutes(mux)
	// Phase 2 plan 09 (RBAC-11/CRED-06): GET /api/admin/spend/overview, the account-wide
	// reconciliation surface (five KPI tiles, Top-Identities-by-spend, the over-allocation
	// advisory). A read, deliberately NOT in httpMutationRoutes (idempotency_http.go); the
	// parent-mux mount lives in cmd/aura/serve_webui_musr.go.
	s.registerSpendOverviewRoutes(mux)
	// GET /api/admin/sidecars, the local model sidecars' state; mounted behind identity.create
	// in cmd/aura/serve_webui_musr.go.
	s.registerSidecarRoutes(mux)
	// POST /api/admin/openrouter/reconcile mints the keys the deployment is missing; the
	// parent-mux mount (identity.create) lives in cmd/aura/serve_webui_musr.go.
	s.registerOpenRouterKeysRoutes(mux)
	// ONBD-01/02 onboarding routes: POST /api/onboarding/start + /{token}/provision (the
	// identity-provisioning saga) and GET /api/onboarding/status + POST /api/onboarding/
	// profile + GET /{token}/telegram-status (self-scoped). Colocated with their handlers;
	// the parent-mux mount lives in cmd/aura/serve_webui.go and gates ONLY start + provision
	// with RequireCapability(identity.create) — status, the Amendment #95 seed-form submit
	// and telegram-status carry NO capability gate and inherit RequireAuth from the whole-mux
	// wrap, because each acts only on the caller's own identity.
	s.registerOnboardingRoutes(mux)
	// The operator profile editor: GET/PUT /api/profile, self-scoped like the onboarding
	// status read (no id in the path), so RequireAuth from the whole-mux wrap is the gate.
	s.registerProfileRoutes(mux)
	// Authula password-reset routes: public credential-recovery JSON endpoints. These
	// handlers intentionally do not read a principal; Authula/session auth happens after
	// the reset completes.
	s.registerBootstrapRoutes(mux)
	s.registerPasswordResetRoutes(mux)
	// Cockpit "Connect" device-linking proxy (connect_api.go): the three
	// /api/connect/whatsapp/{status,qr.png,logout} routes forward to the aura-whatsapp
	// bridge management REST. Colocated with their handlers; the parent-mux mount behind
	// RequireCapability(governance.write) (operator write-class actions) lives in
	// cmd/aura/serve_webui.go.
	s.registerConnectRoutes(mux)
	// Cockpit "Connect" calendar account-linking proxy (connect_pim_api.go): the five
	// /api/connect/pim/* routes forward to the aura-pim-mcp sidecar's token-gated /admin REST
	// API, injecting the admin Bearer token server-side. Colocated with their handlers; the
	// parent-mux mount behind RequireCapability(governance.write) (operator write-class actions
	// — an operator enters their own Google OAuth client and links an account) lives in
	// cmd/aura/serve_webui.go.
	s.registerConnectPIMRoutes(mux)
	// The worker streams read a backgrounded worker's live transcript over SSE. They inherit
	// RequireAuth from the parent-mux mount and owner-scope via s.conv.GetForIdentity before
	// touching disk.
	s.registerSwarmWorkerEventRoutes(mux)
	s.registerWorkerControlRoutes(mux)
	if s.operations == nil {
		return mux
	}
	guarded := http.NewServeMux()
	for pattern, meta := range httpMutationRoutes {
		guarded.Handle(pattern, s.idempotencyMutation(mux, meta))
	}
	guarded.Handle("/", mux)
	return guarded
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	status := http.StatusOK
	body := map[string]any{"ok": true}
	if s.cfg.HealthDetails != nil {
		maps.Copy(body, s.cfg.HealthDetails())
	}
	if s.cfg.HealthCheck != nil {
		if err := s.cfg.HealthCheck(r.Context()); err != nil {
			status = http.StatusServiceUnavailable
			body["ok"] = false
			body["error"] = SanitizeString(err.Error())
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Warn("agui: encode healthz response", "err", err)
	}
}
