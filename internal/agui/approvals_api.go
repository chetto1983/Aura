package agui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/chetto1983/aura/internal/approvalgrants"
	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/messagedrafts"
	"github.com/chetto1983/aura/internal/runner"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/google/uuid"
)

// approvals_api.go is the APRV-01/02/03 thin adapter for the cross-thread approval
// center (Phase 25 plan 25-02). It closes the two backend gaps the center needs:
//
//  1. GET /api/approvals — the cross-thread pending read. askuser.Store.ListPending
//     is per-conversation; ListPendingAll (Task 1) aggregates every still-pending
//     ask_user pause across ALL conversations so the operator sees a single queue.
//     The surfaced question/answer strings are run through SanitizeString (Security
//     V7 / T-25-06) so a pending question echoing a secret never leaks on the wire;
//     the gateway's card, masked by its tool's schema, travels as written (gatewayCard).
//
//  2. POST /api/approvals/{token}/resolve — the three-action resume bridge. The
//     AG-UI Resume[] path (server.go:resumeAnswers) maps only resolved→accept and
//     cancelled→cancel; there is NO path to askuser.ActionDecline over POST
//     /agent/run (Pitfall 4). This adapter maps the verb (accept|decline|cancel) to
//     askuser.Action* and calls Runner.SubmitAnswer, which also hands back the
//     ResolveDirective the cockpit renders — reaching the FULL three-action model the Runner
//     already implements
//     end-to-end (RESEARCH Open Question 1, Option A). The Runner owns decline →
//     declinedContent ("user declined to answer", so the agent continues INFORMED of
//     the refusal, NOT killed) and cancel → AutoResolveForConversation; this handler
//     re-implements none of that.
//
// Every handler is a thin shell: parse, uuid.Parse-guard the token to a clean 404
// BEFORE the store/runner round-trip (T-25-09), map the verb, call exactly one
// store/runner method, project to JSON / status. Errors are redacted with sanitizeErr.
// Routes are registered on the agui Server.Mux; the PARENT-mux mount behind RequireAuth
// (+ RequireCapability on resolve) is cmd/aura/serve_webui.go's job.

// defaultApprovalsLimit caps the cross-thread pending read when ?limit= is absent or
// unparseable (the store further clamps a non-positive value to 100).
const defaultApprovalsLimit = 100

// registerApprovalRoutes mounts the approval-center routes using Go 1.22 method-pattern
// routing. The read is a non-{token} GET; the resolve is a method- and path-specific
// POST so a malformed verb 404s cleanly and the read never collides with it.
func (s *Server) registerApprovalRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/approvals", s.handleListApprovals)
	mux.HandleFunc("POST /api/approvals/{token}/resolve", s.handleResolveApproval)
	mux.HandleFunc(approvalMessageRoute, s.handleApprovalMessage)
	mux.HandleFunc(approvalFileRoute, s.handleApprovalFile)
	mux.HandleFunc("GET /api/approvals/grants", s.handleListApprovalGrants)
	mux.HandleFunc("POST /api/approvals/grants/revoke", s.handleRevokeApprovalGrant)
	s.registerApprovalPolicyRoutes(mux)
}

// approvalGrantStore is the narrow seam over the durable "always approve" rows
// (*approvalgrants.Store). It is declared here, at the consumer, per D-A2-02.
type approvalGrantStore interface {
	List(ctx context.Context, identityID string) ([]approvalgrants.Grant, error)
	Revoke(ctx context.Context, identityID, tool, action string) (bool, error)
}

// SetApprovalGrantStore wires the durable grant store. Until set, the grant routes answer
// 503 — the same optional-wiring posture as the pending read.
func (s *Server) SetApprovalGrantStore(store approvalGrantStore) { s.approvalGrants = store }

// approvalGrantItem is the JSON projection of one standing grant. `subject` is the same
// string the approval option named when the operator granted it, so what they revoke reads
// exactly like what they approved. `title` is the tool's declared title on that card, absent for
// a grant made without one.
type approvalGrantItem struct {
	Tool      string `json:"tool"`
	Action    string `json:"action"`
	Subject   string `json:"subject"`
	Title     string `json:"title,omitempty"`
	GrantedAt string `json:"granted_at"`
	GrantedBy string `json:"granted_by,omitempty"`
}

// handleListApprovalGrants returns the AUTHENTICATED principal's standing grants. It is
// owner-scoped like the pending read: a grant is a statement by one principal about their
// own agent, and no request parameter selects whose grants are meant.
func (s *Server) handleListApprovalGrants(w http.ResponseWriter, r *http.Request) {
	writeOwnList(w, r, ownLister[approvalgrants.Grant](s.approvalGrants), "approval grants not available", grantItem)
}

func grantItem(g approvalgrants.Grant) approvalGrantItem {
	return approvalGrantItem{
		Tool:      g.Tool,
		Action:    g.Action,
		Subject:   g.Subject(),
		Title:     SanitizeString(g.Title),
		GrantedAt: g.GrantedAt.UTC().Format(time.RFC3339),
		GrantedBy: g.GrantedBy,
	}
}

// ownLister is the list half of an owner-scoped store.
type ownLister[R any] interface {
	List(ctx context.Context, identityID string) ([]R, error)
}

// writeOwnList answers a read of the AUTHENTICATED principal's own rows, projected for the wire:
// 503 while the store is unwired, a sanitized 500 on a store error.
func writeOwnList[R, I any](w http.ResponseWriter, r *http.Request, store ownLister[R], unwired string, project func(R) I) {
	if store == nil {
		http.Error(w, unwired, http.StatusServiceUnavailable)
		return
	}
	rows, err := store.List(r.Context(), scopedIdentityID(r.Context()))
	if err != nil {
		http.Error(w, sanitizeErr(err), http.StatusInternalServerError)
		return
	}
	items := make([]I, 0, len(rows))
	for _, row := range rows {
		items = append(items, project(row))
	}
	writeJSON(w, items)
}

// approvalSubjectBody is the payload of every grant and policy write: the subject as its two
// coordinates rather than the rendered string, so the server never has to parse a label back
// into a key, plus the policy word for a policy PUT.
type approvalSubjectBody struct {
	Tool   string `json:"tool"`
	Action string `json:"action"`
	Policy string `json:"policy"`
}

// decodeApprovalSubject reads the body and refuses one with no tool, writing the 400 itself.
func decodeApprovalSubject(w http.ResponseWriter, r *http.Request) (approvalSubjectBody, bool) {
	var body approvalSubjectBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return body, false
	}
	if body.Tool == "" {
		http.Error(w, "tool is required", http.StatusBadRequest)
		return body, false
	}
	return body, true
}

// handleRevokeApprovalGrant drops one standing grant of the authenticated principal and
// reports whether a row was actually removed, so the cockpit can distinguish "revoked" from
// "it was already gone" instead of showing success over a stale list.
func (s *Server) handleRevokeApprovalGrant(w http.ResponseWriter, r *http.Request) {
	if s.approvalGrants == nil {
		http.Error(w, "approval grants not available", http.StatusServiceUnavailable)
		return
	}
	removeApprovalSubject(w, r, "revoked", s.approvalGrants.Revoke)
}

// removeApprovalSubject is the shared body of every "drop one row by its subject" route: the
// grant revoke and the policy clear. It decodes the subject, removes it for the authenticated
// principal only, and answers {<key>: whether a row went}.
func removeApprovalSubject(
	w http.ResponseWriter, r *http.Request, key string,
	remove func(ctx context.Context, identityID, tool, action string) (bool, error),
) {
	body, ok := decodeApprovalSubject(w, r)
	if !ok {
		return
	}
	removed, err := remove(r.Context(), scopedIdentityID(r.Context()), body.Tool, body.Action)
	if err != nil {
		http.Error(w, sanitizeErr(err), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]bool{key: removed})
}

// approvalItem is the JSON projection of one cross-thread pending pause (APRV-01). It
// carries everything the operator needs to triage and jump to the source thread:
// the question (sanitized), the option set, priority, kind, the owning conversation,
// and the source-thread id (the flat swarm-worker id, "" for a direct call) — read via
// askuser.Pending.WorkerID(), never ProxiedFromChildID/OwningWorkerID directly (D-13,
// 51-06a): that accessor is the one place "which worker owns this pause" is answered.
type approvalItem struct {
	Token          string                     `json:"token"`
	ConversationID string                     `json:"conversation_id"`
	Kind           string                     `json:"kind"`
	Question       string                     `json:"question"`
	Presentation   *approvaltext.Presentation `json:"presentation,omitempty"`
	Options        json.RawMessage            `json:"options,omitempty"`
	Priority       int                        `json:"priority"`
	Source         string                     `json:"source,omitempty"`
	// ToolCallID names the call a tool approval parked, so the cockpit that declines it can mark
	// that call refused at once (spec 2026-10-12). Only a tool_approval pause names one: any other
	// pause's own call is the question, which a decline answers and never refuses.
	ToolCallID string `json:"tool_call_id,omitempty"`
	// Title and Recipients name a tool approval as its history row will (toolapprovals.Heading),
	// sanitized as the activity read sanitizes them; writeOnly recipients were masked at park time.
	Title      string `json:"title,omitempty"`
	Recipients string `json:"recipients,omitempty"`
	// Message is set when the parked call is a message that leaves (gateway.MessageFields).
	Message *approvalMessage `json:"message,omitempty"`
}

// approvalMessage is what the card of a message needs beyond its values: the arguments the operator
// may correct, an empty list when there are none, and the start of the first, which tells its closed
// line from another's. The subject is a value the gateway's card shows, so it is not sanitized
// (gatewayCard).
type approvalMessage struct {
	Fields  []string `json:"fields"`
	Subject string   `json:"subject"`
}

// handleListApprovals returns ListPendingAll(ctx, limit) projected to JSON — the
// cross-thread pending queue (APRV-01). question is run through SanitizeString (V7), but for
// the gateway's card (gatewayCard). A tool approval carries its record's heading; a failed read of
// the headings fails the list, as a failed pending read does.
// A Server with no ApprovalStore wired answers 503 (the read is optional wiring).
func (s *Server) handleListApprovals(w http.ResponseWriter, r *http.Request) {
	if s.approvals == nil {
		http.Error(w, "approvals read not available", http.StatusServiceUnavailable)
		return
	}
	limit := parseApprovalsLimit(r.URL.Query().Get("limit"))
	// Owner-scoped cross-thread pending read (MUSR-01 / APRV-01): only the principal's own
	// pending approvals. The `local` fallback keeps the loopback-dev operator's queue intact.
	pendings, err := s.approvals.ListPendingAllForIdentity(r.Context(), scopedIdentityID(r.Context()), limit)
	if err != nil {
		http.Error(w, sanitizeErr(err), http.StatusInternalServerError)
		return
	}
	headings, err := s.parkedHeadings(r.Context(), pendings)
	if err != nil {
		http.Error(w, sanitizeErr(err), http.StatusInternalServerError)
		return
	}
	items := make([]approvalItem, 0, len(pendings))
	for _, p := range pendings {
		if messagedrafts.IsReviewPause(p.ResumeContext) {
			continue
		}
		presentation, question := approvalPresentation(p), p.Question
		if !gatewayCard(presentation) {
			question = SanitizeString(question) // V7: a question may echo a secret
		}
		item := approvalItem{
			Token:          p.Token,
			ConversationID: p.ConversationID,
			Kind:           p.Kind,
			Question:       question,
			Presentation:   presentation,
			Options:        p.Options,
			Priority:       p.Priority,
			Source:         p.WorkerID(),
		}
		if approvaltext.IsToolApproval(p.ResumeContext) {
			item.ToolCallID = p.ToolCallID
			heading := headings[p.Token]
			item.Title, item.Recipients = SanitizeString(heading.Title), SanitizeString(heading.Recipients)
			if heading.MessageFields != nil {
				item.Message = &approvalMessage{Fields: heading.MessageFields, Subject: heading.Subject}
			}
		}
		items = append(items, item)
	}
	writeJSON(w, items)
}

// parkedHeadings reads the headings of the tool approvals among pendings, by pause token. With no
// record read wired, or no tool approval pending, it reads nothing.
func (s *Server) parkedHeadings(ctx context.Context, pendings []askuser.Pending) (map[string]toolapprovals.Heading, error) {
	var tokens []string
	for _, p := range pendings {
		if approvaltext.IsToolApproval(p.ResumeContext) {
			tokens = append(tokens, p.Token)
		}
	}
	if s.toolApprovalCalls == nil || len(tokens) == 0 {
		return nil, nil
	}
	return s.toolApprovalCalls.Titles(ctx, scopedIdentityID(ctx), tokens)
}

// approvalPresentation exposes the card a tool_approval context stores, when it is valid
// (approvaltext.FromContext); any other pause renders its canonical question. It is display-only,
// never authoritative. Every parameter is sanitized independently because renderers interpolate
// it instead of the canonical question, except on the gateway's card (gatewayCard).
func approvalPresentation(p askuser.Pending) *approvaltext.Presentation {
	if p.Kind != "approval" {
		return nil
	}
	presentation, ok := approvaltext.FromContext(p.ResumeContext)
	if !ok {
		return nil
	}
	if gatewayCard(&presentation) {
		return &presentation
	}
	params := make(map[string]string, len(presentation.Params))
	for key, value := range presentation.Params {
		params[key] = SanitizeString(value)
	}
	presentation.Params = params
	return &presentation
}

// resolveBody is the POST /resolve request payload. action is accept|decline|cancel;
// content is the operator's answer text, used ONLY for accept (the Runner overrides it
// with declinedContent for decline and the auto-terminated marker for cancel). edits are the texts
// the operator changed in the message they accept, by field; it stays raw because its reading must
// refuse what a Go map would hide (toolapprovals.ParseEdits). continue asks the server to start the
// conversation's run after the last answer, for a page that does not have it open.
type resolveBody struct {
	Action   string          `json:"action"`
	Content  string          `json:"content"`
	Edits    json.RawMessage `json:"edits"`
	Continue bool            `json:"continue"`
}

// handleResolveApproval bridges the HTTP verb to the Runner's three-action resume
// (APRV-02 / D-05). It uuid.Parse-guards the token (→ 404), parses {action, content},
// maps the verb to askuser.Action* (rejecting any other value with 400), and calls
// Runner.SubmitAnswer. The Runner handles decline → declinedContent (agent continues
// informed) and cancel → AutoResolveForConversation internally. An unknown /
// already-resolved token surfaces as ErrPauseNotFound → 404 (APRV-03: a terminated
// pending is never silently lost — the operator gets a clear "gone" rather than a
// false success). A refused edit is a 400 that names its field, with no decision taken
// (writeEditRefusal). Returns 200 with the ResolveDirective projection: the React layer
// re-drives the turn with a no-Resume POST /agent/run only for outcome "continue"
// (continue-after-resume, plan 25-06) — a scheduled approval is already complete when its
// resume transaction commits, so re-driving it would resume a turn that no longer exists. With
// `continue` the server does that re-drive itself and says "continued" (continueAnswered); without
// it, only when the page has not done it after pageGoesFirst. The decision is committed by then, and
// nothing about the run can make the resolve fail.
func (s *Server) handleResolveApproval(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	if _, err := uuid.Parse(token); err != nil {
		http.Error(w, "approval not found", http.StatusNotFound)
		return
	}
	body, err := decodeResolveBody(w, r)
	if err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	action, ok := resolveAction(body.Action)
	if !ok {
		http.Error(w, "action must be accept, decline, or cancel", http.StatusBadRequest)
		return
	}
	// Owner gate (MUSR-01 / D-06): resolve only the caller's own approval. The atomic
	// resume itself stays the Runner's job (SubmitAnswer → MarkResumedFencedTx, never forked);
	// this gate authorizes it. Skipped only when the approval store is unwired (tests); the
	// daemon always wires it via SetApprovalStore.
	var pending askuser.Pending
	if s.approvals != nil {
		if pending, ok = s.ownedPendingApproval(w, r, token); !ok {
			return
		}
	}
	edits, err := toolapprovals.ParseEdits(body.Edits)
	if err != nil {
		writeEditRefusal(w, err)
		return
	}
	directive, err := s.run.SubmitAnswer(r.Context(), token, runner.ResponseInput{Action: action, Content: body.Content, Edits: edits})
	if err != nil {
		if writeEditRefusal(w, err) {
			return
		}
		if errors.Is(err, askuser.ErrPauseExpired) {
			http.Error(w, "approval expired", http.StatusGone)
			return
		}
		if errors.Is(err, askuser.ErrPauseNotFound) {
			http.Error(w, "approval not found or already resolved", http.StatusNotFound)
			return
		}
		if errors.Is(err, runner.ErrResumeDecisionNotAllowed) {
			http.Error(w, "approval decision not allowed", http.StatusForbidden)
			return
		}
		// A card of a park round can be listed while its round still runs, and the resolve takes
		// the thread lock (D2): the card stays open and the operator tries again, as with a draft.
		if errors.Is(err, runner.ErrThreadBusy) {
			http.Error(w, "conversation busy", http.StatusConflict)
			return
		}
		// RESUME-01 (52-08, live-discovered): a malformed answer (e.g. an accept
		// carrying no content) is a caller-input error, not a server fault — the
		// AG-UI-native POST /agent/run resume path already maps the same
		// askuser.ErrInvalidAnswer sentinel to 400 (resumeAnswers/validateResumeEntries);
		// this route fell through to the generic 500 below instead, observed live
		// while exercising this exact defect against the running stack.
		if errors.Is(err, askuser.ErrInvalidAnswer) {
			http.Error(w, "invalid resume answer: "+sanitizeErr(err), http.StatusBadRequest)
			return
		}
		http.Error(w, sanitizeErr(err), http.StatusInternalServerError)
		return
	}
	outcome := outcomeString(directive.Outcome)
	if directive.Outcome == runner.OutcomeContinue && pending.ConversationID != "" {
		delay := pageGoesFirst
		if body.Continue {
			delay = 0
		}
		if s.continueAnswered(r.Context(), pending.ConversationID, delay) && body.Continue {
			outcome = outcomeContinued
		}
	}
	writeJSON(w, resolveResponse{Outcome: outcome, Remaining: directive.Remaining})
}

// resolveResponse is the projection of runner.ResolveDirective the cockpit renders: a semantic
// outcome code (never user prose — the runner is not locale-aware) plus how many pauses remain.
type resolveResponse struct {
	Outcome   string `json:"outcome"`
	Remaining int    `json:"remaining"`
}

// outcomeString names a ResolveOutcome for the wire. The default is "continue" so an outcome
// added runner-side degrades to "the turn goes on" — the behavior the cockpit had before this
// endpoint returned anything at all.
func outcomeString(o runner.ResolveOutcome) string {
	switch o {
	case runner.OutcomeApproved:
		return "approved"
	case runner.OutcomeRejected:
		return "rejected"
	case runner.OutcomePending:
		return "pending"
	case runner.OutcomeTerminated:
		return "terminated"
	case runner.OutcomeContinue:
		return "continue"
	default:
		return "continue"
	}
}

func decodeResolveBody(w http.ResponseWriter, r *http.Request) (resolveBody, error) {
	var body resolveBody
	err := strictDecodeJSON(w, r, &body, decodeOpts{})
	return body, err
}

// resolveAction maps the HTTP verb to the askuser three-action model, returning false
// for any unrecognized value (Tampering guard: deny ≠ accept, T-25-08 — decline is its
// own distinct action the Runner answers with declinedContent, never the operator text).
func resolveAction(verb string) (string, bool) {
	switch verb {
	case askuser.ActionAccept, askuser.ActionDecline, askuser.ActionCancel:
		return verb, true
	default:
		return "", false
	}
}

// parseApprovalsLimit reads ?limit=, falling back to defaultApprovalsLimit when absent,
// non-numeric, or non-positive. The store further clamps a non-positive value to 100.
func parseApprovalsLimit(raw string) int {
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return defaultApprovalsLimit
	}
	return n
}

// gatewayCard reports whether the card is the gateway's, which shows its arguments as the
// operator approves them (spec 2026-12-16): one rendering on every surface, a writeOnly value
// already masked by the tool's schema, nothing else altered. Its question and params reach the
// cockpit as the gateway wrote them, because the redactor's patterns would rewrite a mail body
// that mentions a token and show a mask the schema never set.
func gatewayCard(p *approvaltext.Presentation) bool {
	return p != nil && p.Key == approvaltext.GatewayKey
}
