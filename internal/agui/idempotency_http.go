package agui

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/identityctx"
)

var errInvalidIdempotencyKey = errors.New("invalid Idempotency-Key")

// mutationKeyPolicy documents where an adapter obtains its caller-stable key.
type mutationKeyPolicy string

const keyPolicyRequiredHeader mutationKeyPolicy = "required_header"

// mutationRouteMeta is the fail-closed inventory consumed by coverage tests and
// the HTTP adapter. Normalize names a typed normalizer; it is deliberately Aura-
// owned metadata, never accepted from a request body.
type mutationRouteMeta struct {
	Scope     idempotency.Scope
	Normalize string
	KeyPolicy mutationKeyPolicy
	// HidesPIMSecrets selects normalizePIMSecretMutation: the body carries a mailbox password.
	HidesPIMSecrets bool
	// HidesPasswords selects normalizePasswordMutation: the body carries a sign-in password.
	HidesPasswords bool
}

// httpMutationRoutes inventories every state-changing AG-UI route. POST endpoints
// that are explicitly read/transform-only (graph query, TTS, STT, availability
// probes) are excluded because HTTP method alone is not mutation classification.
var httpMutationRoutes = map[string]mutationRouteMeta{
	"POST /api/governance/sign-in/image":                 httpMutationMeta("sign_in_image_download"),
	"DELETE /api/sign-in/{session}":                      httpMutationMeta("sign_in_cancel"),
	"PUT /api/settings/remote-access":                    httpMutationMeta("remote_access_configure"),
	"DELETE /api/settings/remote-access":                 httpMutationMeta("remote_access_delete"),
	"POST /api/settings/remote-access/reconcile":         httpMutationMeta("remote_access_reconcile"),
	"POST /api/settings/remote-access/abandoned/dismiss": httpMutationMeta("remote_access_dismiss_abandoned"),
	"POST /api/settings/remote-access/token/refresh":     httpMutationMeta("remote_access_token_refresh"),
	"POST /api/settings/remote-access/disable":           httpMutationMeta("remote_access_disable"),
	"POST /api/settings/remote-access/accept-external":   httpMutationMeta("remote_access_accept_external"),
	"POST /agent/run":                                    httpMutationMeta("agent_run"),
	// The sibling GET /agent/runs/{runID}/events resume route is deliberately NOT
	// inventoried: it is read-only by construction (zero write seams — no
	// SubmitAnswers, no lock, no turn start; server_run_resume.go), the same
	// method-based exclusion rationale as the graph-query/TTS/STT reads.
	"POST /agent/runs/{runID}/cancel": httpMutationMeta("agent_run_cancel"),
	// The cockpit mid-turn redirect (amendment #132 D-02, T-52-12): a replayed
	// POST with the same Idempotency-Key must not enqueue a second steer.
	"POST /agent/runs/{runID}/steer": httpMutationMeta("agent_run_steer"),
	// Only the response is retained; it carries no operator answer values.
	"POST /agent/runs/{runID}/elicitations/{id}":                  httpMutationMeta("agent_run_elicitation_answer"),
	"POST /api/conversations/{conv}/swarm/{child}/steer":          httpMutationMeta("worker_steer"),
	"POST /api/conversations/{conv}/swarm/{child}/cancel":         httpMutationMeta("worker_cancel"),
	"POST /api/admin/identities/{id}/capabilities":                httpMutationMeta("capability_grant"),
	"DELETE /api/admin/identities/{id}/capabilities/{capability}": httpMutationMeta("capability_revoke"),
	// Phase 2 plan 07 (RBAC-05/CRED-03, 02-RESEARCH.md Q5's explicit callout): both
	// new mutating admin routes registered here so a replayed cap change or a
	// replayed identity removal cannot enqueue a second mutation.
	"POST /api/admin/identities/{id}/credit": httpMutationMeta("identity_credit_set"),
	"POST /api/admin/openrouter/reconcile":   httpMutationMeta("openrouter_reconcile"),
	"DELETE /api/admin/identities/{id}":      httpMutationMeta("identity_remove"),
	"POST /api/approvals/{token}/resolve":    httpMutationMeta("approval_resolve"),
	"POST /api/message-drafts/{id}/resolve":  httpMutationMeta("message_draft_resolve"),
	"POST /api/approvals/grants/revoke":      httpMutationMeta("approval_grant_revoke"),
	// A replayed policy write answers its stored result instead of revoking a grant twice.
	"PUT /api/approvals/policies":        httpMutationMeta("approval_policy_set"),
	"POST /api/approvals/policies/clear": httpMutationMeta("approval_policy_clear"),
	// The work board (board_api.go). A replayed add or duplicate answers its stored card
	// instead of making a second one; the cockpit's fetch wrapper supplies the key.
	"PUT /api/board/columns":               httpMutationMeta("board_columns_set"),
	"POST /api/board/cards":                httpMutationMeta("board_card_add"),
	"PUT /api/board/cards/{id}":            httpMutationMeta("board_card_update"),
	"PUT /api/board/cards/{id}/move":       httpMutationMeta("board_card_move"),
	"POST /api/board/cards/{id}/duplicate": httpMutationMeta("board_card_duplicate"),
	"DELETE /api/board/cards/{id}":         httpMutationMeta("board_card_delete"),
	"PUT /api/board/views":                 httpMutationMeta("board_view_save"),
	"DELETE /api/board/views/{id}":         httpMutationMeta("board_view_delete"),
	// The switches of the memory tidy and the mail alerts (switch_api.go).
	"PUT /api/memory-tidy": httpMutationMeta("memory_tidy_put"),
	"PUT /api/mail-alert":  httpMutationMeta("mail_alert_put"),
	// The person's "Non disturbare" (quiet_hours_api.go).
	"PUT /api/quiet-hours": httpMutationMeta("quiet_hours_put"),
	// The mail and calendar watch (pim_watch_api.go). A replayed enable, correction or rule
	// answers the stored response: a correction applied twice would teach a rule from one click.
	"PUT /api/mail-watch/settings":                         httpMutationMeta("mail_watch_settings"),
	"POST /api/mail-watch/accounts/{id}/enable":            httpMutationMeta("mail_watch_enable"),
	"POST /api/mail-watch/accounts/{id}/disable":           httpMutationMeta("mail_watch_disable"),
	"PUT /api/mail-watch/accounts/{id}/cloud-decide":       httpMutationMeta("mail_watch_cloud_decide"),
	"POST /api/mail-watch/accounts/{id}/decisions/correct": httpMutationMeta("mail_watch_correct"),
	"POST /api/mail-watch/rules":                           httpMutationMeta("mail_watch_rule_add"),
	"DELETE /api/mail-watch/rules/{id}":                    httpMutationMeta("mail_watch_rule_remove"),
	"POST /api/mail-watch/labels":                          httpMutationMeta("mail_watch_label_add"),
	"PUT /api/mail-watch/labels/{id}":                      httpMutationMeta("mail_watch_label_update"),
	"DELETE /api/mail-watch/labels/{id}":                   httpMutationMeta("mail_watch_label_remove"),
	// A replayed restart answers its stored 202 instead of stopping the daemon again.
	"POST /api/admin/restart": httpMutationMeta("daemon_restart"),
	// A replayed decision answers its stored 202 instead of writing a second request with
	// a new id, which the host updater would act on again.
	"POST /api/system/update/apply": httpMutationMeta("system_update_apply"),
	"POST /api/system/update/defer": httpMutationMeta("system_update_defer"),
	// Starting an authorization is replay-SAFE by construction — a second start returns
	// the flow already in progress rather than opening a second one — but it is
	// inventoried anyway: the rule here is that every unsafe method carries a key, and
	// an exemption argued from a handler's internals is one refactor away from being
	// false.
	"POST /api/governance/mcp/{name}/authorization":          httpMutationMeta("mcp_authorization_start"),
	"POST /api/governance/mcp/authorization/flow/{id}/paste": httpMutationMeta("mcp_authorization_paste"),
	"DELETE /api/governance/mcp/{name}/authorization":        httpMutationMeta("mcp_authorization_revoke"),
	"POST /api/assets/presign":                               httpMutationMeta("asset_presign"),
	"POST /api/assets/{id}/finalize":                         httpMutationMeta("asset_finalize"),
	"POST /api/assets/{id}/promote":                          httpMutationMeta("asset_promote"),
	"POST /api/assets/{id}/retry":                            httpMutationMeta("asset_retry"),
	"DELETE /api/assets/{id}":                                httpMutationMeta("asset_delete"),
	"POST /api/studio/videos":                                httpMutationMeta("studio_video_create"),
	"POST /api/studio/images":                                httpMutationMeta("studio_image_create"),
	"POST /api/studio/uploads/{id}/finalize":                 httpMutationMeta("studio_upload_finalize"),
	"POST /api/auth/bootstrap/operator":                      httpMutationMeta("bootstrap_operator"),
	"POST /api/auth/password-reset/start":                    httpMutationMeta("password_reset_start"),
	"POST /api/auth/password-reset/question":                 httpMutationMeta("password_reset_question"),
	"POST /api/auth/password-reset/verify":                   httpMutationMeta("password_reset_verify"),
	"POST /api/auth/password-reset/complete":                 passwordMutationMeta("password_reset_complete"),
	"POST /api/me/password":                                  passwordMutationMeta("me_password_change"),
	"POST /api/connect/pim/accounts":                         pimSecretMutationMeta("pim_account_create"),
	"DELETE /api/connect/pim/accounts/{id}":                  httpMutationMeta("pim_account_delete"),
	"POST /api/connect/pim/accounts/{id}/verify":             httpMutationMeta("pim_account_verify"),
	"POST /api/connect/pim/accounts/{id}/auth/cancel":        httpMutationMeta("pim_auth_cancel"),
	"POST /api/connect/pim/accounts/{id}/auth/start":         httpMutationMeta("pim_auth_start"),
	"POST /api/connect/pim/accounts/{id}/logout":             httpMutationMeta("pim_logout"),
	"PUT /api/connect/pim/providers/{provider}":              httpMutationMeta("pim_provider_app_put"),
	"POST /api/connect/whatsapp/logout":                      httpMutationMeta("whatsapp_logout"),
	"POST /api/conversations":                                httpMutationMeta("conversation_create"),
	"POST /api/conversations/{id}/archive":                   httpMutationMeta("conversation_archive"),
	"POST /api/conversations/{id}/compact":                   httpMutationMeta("conversation_compact"),
	"DELETE /api/conversations/{id}":                         httpMutationMeta("conversation_delete"),
	"POST /api/conversations/{id}/edit":                      httpMutationMeta("conversation_edit"),
	"POST /api/conversations/{id}/export-delete":             httpMutationMeta("conversation_export_delete"),
	"POST /api/conversations/{id}/rename":                    httpMutationMeta("conversation_rename"),
	"POST /api/conversations/{id}/unarchive":                 httpMutationMeta("conversation_unarchive"),
	"POST /api/governance/mcp":                               httpMutationMeta("mcp_install"),
	"PATCH /api/governance/mcp/{name}/env":                   httpMutationMeta("mcp_env_edit"),
	"POST /api/governance/mcp/{name}/trust":                  httpMutationMeta("mcp_trust"),
	"POST /api/governance/mcp/{name}/enable":                 httpMutationMeta("mcp_enable"),
	"POST /api/governance/mcp/{name}/disable":                httpMutationMeta("mcp_disable"),
	"DELETE /api/governance/mcp/{name}":                      httpMutationMeta("mcp_remove"),
	"POST /api/governance/plugins":                           httpMutationMeta("plugin_install"),
	"POST /api/governance/plugins/{name}/upgrade":            httpMutationMeta("plugin_upgrade"),
	"DELETE /api/governance/plugins/{name}":                  httpMutationMeta("plugin_remove"),
	"POST /api/governance/scheduler/{id}/run":                httpMutationMeta("scheduler_run"),
	"POST /api/governance/scheduler/{id}/pause":              httpMutationMeta("scheduler_pause"),
	"POST /api/governance/scheduler/{id}/resume":             httpMutationMeta("scheduler_resume"),
	"DELETE /api/governance/scheduler/{id}":                  httpMutationMeta("scheduler_cancel"),
	"PATCH /api/governance/scheduler/{id}":                   httpMutationMeta("scheduler_edit"),
	"POST /api/governance/skills":                            httpMutationMeta("skill_create"),
	"POST /api/governance/skills/install":                    httpMutationMeta("skill_install"),
	"POST /api/governance/skills/{name}/archive":             httpMutationMeta("skill_archive"),
	"POST /api/governance/skills/{name}/restore":             httpMutationMeta("skill_restore"),
	"PATCH /api/governance/skills/{name}":                    httpMutationMeta("skill_update"),
	"DELETE /api/governance/skills/{name}":                   httpMutationMeta("skill_delete"),
	"PUT /api/profile":                                       httpMutationMeta("profile_put"),
	"POST /api/onboarding/profile":                           httpMutationMeta("onboarding_profile"),
	"POST /api/onboarding/start":                             httpMutationMeta("onboarding_start"),
	"POST /api/onboarding/{sessionToken}/provision":          httpMutationMeta("onboarding_provision"),
	"POST /api/settings/telegram/link":                       httpMutationMeta("settings_telegram_link"),
	"POST /api/settings/chatgpt/login":                       httpMutationMeta("chatgpt_login"),
	"DELETE /api/settings/chatgpt/login":                     httpMutationMeta("chatgpt_login_cancel"),
	"DELETE /api/settings/chatgpt":                           httpMutationMeta("chatgpt_disconnect"),
	"PUT /api/settings/{key}":                                httpMutationMeta("setting_put"),
	"POST /api/settings/embedding-route":                     httpMutationMeta("embedding_route_apply"),
	"PUT /api/settings/llm-profile":                          httpMutationMeta("llm_profile_put"),
	"DELETE /api/settings/{key}":                             httpMutationMeta("setting_delete"),
	"POST /api/shares":                                       httpMutationMeta("share_create"),
	"PATCH /api/shares/{id}/snapshot":                        httpMutationMeta("share_snapshot"),
	"DELETE /api/shares/{id}":                                httpMutationMeta("share_revoke"),

	// The owner's unlink of one linked Telegram account; a replay of its 204 is a 204.
	"DELETE /api/settings/telegram/accounts/{telegramUserId}": httpMutationMeta("settings_telegram_unlink"),

	// The partial change of a PIM account carries the new password, hidden like create's.
	"PATCH /api/connect/pim/accounts/{id}/provider-config": pimSecretMutationMeta("pim_account_provider_config"),
}

func httpMutationMeta(normalizer string) mutationRouteMeta {
	return mutationRouteMeta{Scope: idempotency.ScopeHTTPMutation, Normalize: normalizer, KeyPolicy: keyPolicyRequiredHeader}
}

func parseIdempotencyKey(r *http.Request) (string, error) {
	values, present := r.Header[http.CanonicalHeaderKey("Idempotency-Key")]
	if !present || len(values) != 1 {
		return "", errInvalidIdempotencyKey
	}
	key := values[0]
	if strings.TrimSpace(key) == "" || len(key) > idempotency.MaxOperationKeyBytes || strings.IndexFunc(key, unicode.IsControl) >= 0 {
		return "", errInvalidIdempotencyKey
	}
	return key, nil
}

type httpMutationIntent struct {
	Normalizer  string          `json:"normalizer"`
	Method      string          `json:"method"`
	Path        string          `json:"path"`
	Query       string          `json:"query,omitempty"`
	ContentType string          `json:"content_type,omitempty"`
	Body        json.RawMessage `json:"body,omitempty"`
}

func normalizeHTTPMutation(r *http.Request, meta mutationRouteMeta) (httpMutationIntent, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxRunBodyBytes+1))
	if err != nil {
		return httpMutationIntent{}, errors.New("read mutation body")
	}
	if len(body) > maxRunBodyBytes {
		return httpMutationIntent{}, errors.New("mutation body too large")
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) != 0 && !json.Valid(trimmed) {
		return httpMutationIntent{}, errors.New("mutation body is not valid JSON")
	}
	return httpMutationIntent{
		Normalizer: meta.Normalize, Method: r.Method, Path: r.URL.EscapedPath(),
		Query: r.URL.Query().Encode(), ContentType: r.Header.Get("Content-Type"),
		Body: append(json.RawMessage(nil), trimmed...),
	}, nil
}

// idempotencyMutation owns the HTTP parent operation before the real handler is
// invoked. JSON responses are held until their replay envelope is durable. The
// streaming agent route cannot be replayed as bounded JSON, so its parent is
// terminally indeterminate after streaming; mutating tools derive replayable
// child operations in the agent dispatch path.
func (s *Server) idempotencyMutation(next http.Handler, meta mutationRouteMeta) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key, err := parseIdempotencyKey(r)
		if err != nil {
			writeIdempotencyError(w, http.StatusBadRequest, "a single valid Idempotency-Key header is required")
			return
		}
		normalize := normalizeHTTPMutation
		switch {
		case meta.HidesPIMSecrets:
			normalize = normalizePIMSecretMutation(s.idempotencySecretKey)
		case meta.HidesPasswords:
			normalize = normalizePasswordMutation(s.idempotencySecretKey)
		}
		intent, err := normalize(r, meta)
		if errors.Is(err, errNoIdempotencySecretKey) {
			writeIdempotencyError(w, http.StatusServiceUnavailable, "operation registry unavailable")
			return
		}
		if err != nil {
			status := http.StatusBadRequest
			if strings.Contains(err.Error(), "too large") {
				status = http.StatusRequestEntityTooLarge
			}
			writeIdempotencyError(w, status, "invalid mutation request body")
			return
		}
		fingerprint, err := idempotency.FingerprintTyped(intent)
		if err != nil {
			writeIdempotencyError(w, http.StatusBadRequest, "invalid mutation request body")
			return
		}
		identityID := identityctx.IdentityID(r.Context())
		if identityID == "" {
			// Public bootstrap/recovery mutations have no authenticated principal, so the
			// key is owned by the SERVICE identity — the one that survives.
			//
			// It used to be LocalOperatorIdentity, which identityctx's own doc warns is "a
			// seed, not a fallback": serve_auth.go's retireLegacyLocalIdentityForAuthulaUser
			// migrates every reference onto the first enrolled operator and DELETES that row.
			// idempotency_operations.identity_id is FK'd to identities ON DELETE CASCADE, so
			// from the moment a deployment gains its first operator every public mutation
			// wrote a foreign key to a row that no longer existed, Begin failed, and the
			// endpoint answered 503 "operation registry unavailable" forever.
			//
			// Measured live 2026-08-31: an operator locked out of a fresh appliance hit
			// POST /api/auth/password-reset/start three times and got 503 every time, on the
			// one screen that exists to let them back in. The bootstrap route fails the same
			// way, which is worse — it is how the FIRST operator is created, so a deployment
			// that retired its seed and lost its operator could never make another.
			//
			// CLIServiceIdentity is seeded by migration 0049 as kind=service, carries no user
			// capabilities, and is documented as surviving exactly this retirement. Owning
			// these records by a service principal is also the right answer on its own terms:
			// an unauthenticated stranger's reset attempt has no business being attributed to
			// the operator, and the RLS owner-isolation policy keys off this column.
			identityID = identityctx.CLIServiceIdentity
		}
		operation := idempotency.Operation{
			Key:         idempotency.OperationKey{IdentityID: identityID, Scope: meta.Scope, Key: key},
			Fingerprint: fingerprint,
		}
		decision, beginErr := s.operations.Begin(r.Context(), idempotency.BeginRequest{
			Operation: operation.Key, Fingerprint: operation.Fingerprint,
		})
		if beginErr != nil && !errors.Is(beginErr, idempotency.ErrConflict) {
			writeIdempotencyError(w, http.StatusServiceUnavailable, "operation registry unavailable")
			return
		}
		if writeIdempotencyDecision(w, decision) {
			return
		}
		operation.ClaimToken = decision.ClaimToken
		if operation.ClaimToken <= 0 {
			writeIdempotencyError(w, http.StatusServiceUnavailable, "operation registry unavailable")
			return
		}
		ctx := r.Context()
		if identityctx.IdentityID(ctx) == "" {
			ctx = identityctx.WithIdentityID(ctx, identityID)
		}
		ctx, err = idempotency.WithOperation(ctx, operation)
		if err != nil {
			_ = s.operations.MarkIndeterminate(
				r.Context(), operation.Key, operation.Fingerprint,
				operation.ClaimToken,
			)
			writeIdempotencyError(w, http.StatusServiceUnavailable, "operation context unavailable")
			return
		}
		r = r.WithContext(ctx)

		// Reauthorization URLs contain an OIDC id_token_hint. Deliver them directly
		// and retain only operation metadata, never credentials in the replay journal.
		if meta.Normalize == "agent_run" || meta.Normalize == "chatgpt_login" {
			defer func() {
				if recovered := recover(); recovered != nil {
					_ = s.operations.MarkIndeterminate(
						r.Context(), operation.Key, operation.Fingerprint,
						operation.ClaimToken,
					)
					panic(recovered)
				}
			}()
			next.ServeHTTP(w, r)
			if err := s.operations.MarkIndeterminate(
				r.Context(), operation.Key, operation.Fingerprint,
				operation.ClaimToken,
			); err != nil {
				slog.Error("agui: mark non-replayable mutation indeterminate", "err", err)
			}
			return
		}

		captured := newBoundedMutationResponse()
		defer func() {
			if recovered := recover(); recovered != nil {
				_ = s.operations.MarkIndeterminate(
					r.Context(), operation.Key, operation.Fingerprint,
					operation.ClaimToken,
				)
				panic(recovered)
			}
		}()
		next.ServeHTTP(captured, r)
		if captured.overflow || (captured.body.Len() != 0 && !json.Valid(captured.body.Bytes())) {
			_ = s.operations.MarkIndeterminate(
				r.Context(), operation.Key, operation.Fingerprint,
				operation.ClaimToken,
			)
			if captured.overflow {
				writeIdempotencyError(w, http.StatusInternalServerError, "mutation response exceeded replay limit")
				return
			}
			captured.copyTo(w)
			return
		}
		result := idempotency.ReplayResult{
			Body: append(json.RawMessage(nil), captured.body.Bytes()...), StatusCode: captured.status,
			Headers: replayableHeaders(captured.header), ExpiresAt: time.Now().UTC().Add(idempotency.ReplayRetention),
		}
		if err := s.operations.Complete(r.Context(), idempotency.CompleteRequest{
			Operation: operation.Key, Fingerprint: operation.Fingerprint,
			ClaimToken: operation.ClaimToken, Result: result,
		}); err != nil {
			_ = s.operations.MarkIndeterminate(
				r.Context(), operation.Key, operation.Fingerprint,
				operation.ClaimToken,
			)
			writeIdempotencyError(w, http.StatusServiceUnavailable, "operation completion unavailable")
			return
		}
		captured.copyTo(w)
	})
}

type boundedMutationResponse struct {
	header      http.Header
	status      int
	body        bytes.Buffer
	overflow    bool
	wroteHeader bool
}

func newBoundedMutationResponse() *boundedMutationResponse {
	return &boundedMutationResponse{header: make(http.Header), status: http.StatusOK}
}

func (w *boundedMutationResponse) Header() http.Header { return w.header }

func (w *boundedMutationResponse) WriteHeader(status int) {
	if w.wroteHeader || status < 100 {
		return
	}
	w.status = status
	w.wroteHeader = true
}

func (w *boundedMutationResponse) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.wroteHeader = true
	}
	if w.body.Len()+len(p) > idempotency.MaxReplayBodyBytes {
		w.overflow = true
		return len(p), nil
	}
	return w.body.Write(p)
}

func (w *boundedMutationResponse) Flush() {}

func (w *boundedMutationResponse) copyTo(dst http.ResponseWriter) {
	for name, values := range w.header {
		for _, value := range values {
			dst.Header().Add(name, value)
		}
	}
	dst.Header().Set("X-Content-Type-Options", "nosniff")
	if w.body.Len() != 0 && dst.Header().Get("Content-Type") == "" {
		contentType := "text/plain; charset=utf-8"
		if json.Valid(w.body.Bytes()) {
			contentType = "application/json"
		}
		dst.Header().Set("Content-Type", contentType)
	}
	dst.WriteHeader(w.status)
	if w.body.Len() != 0 {
		_, _ = dst.Write(w.body.Bytes())
	}
}

func replayableHeaders(header http.Header) map[string]string {
	result := make(map[string]string)
	for name, values := range header {
		canonical := http.CanonicalHeaderKey(name)
		if idempotency.ReplayHeaderAllowed(canonical) && len(values) != 0 {
			result[canonical] = values[0]
		}
	}
	return result
}

// writeIdempotencyDecision handles every non-acquired registry decision. Its
// response bodies are stable, bounded JSON and never expose keys or fingerprints.
func writeIdempotencyDecision(w http.ResponseWriter, decision idempotency.BeginDecision) bool {
	switch decision.Decision {
	case idempotency.DecisionAcquired:
		return false
	case idempotency.DecisionReplay:
		if decision.Replay != nil {
			for name, value := range decision.Replay.Headers {
				w.Header().Set(name, value)
			}
		}
		hasBody := decision.Replay != nil && len(decision.Replay.Body) != 0
		if hasBody && w.Header().Get("Content-Type") == "" {
			w.Header().Set("Content-Type", "application/json")
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Idempotency-Replayed", "true")
		status := http.StatusOK
		if decision.Replay != nil && decision.Replay.StatusCode != 0 {
			status = decision.Replay.StatusCode
		}
		w.WriteHeader(status)
		if hasBody {
			_, _ = w.Write(decision.Replay.Body)
		}
	case idempotency.DecisionResultExpired:
		writeIdempotencyError(w, http.StatusGone, "operation completed but its replay result is no longer retained")
	case idempotency.DecisionConflict:
		writeIdempotencyError(w, http.StatusConflict, "operation key conflicts with a different request")
	case idempotency.DecisionInProgress:
		retry := decision.RetryAfter
		if retry <= 0 {
			retry = 1
		}
		if retry > idempotency.MaxRetryAfter {
			retry = idempotency.MaxRetryAfter
		}
		seconds := max(int(math.Ceil(retry.Seconds())), 1)
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeIdempotencyError(w, http.StatusConflict, "operation is still in progress")
	case idempotency.DecisionIndeterminate:
		writeIdempotencyError(w, http.StatusUnprocessableEntity, "operation outcome is indeterminate; do not retry automatically")
	default:
		writeIdempotencyError(w, http.StatusServiceUnavailable, "operation registry unavailable")
	}
	return true
}

func writeIdempotencyError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
