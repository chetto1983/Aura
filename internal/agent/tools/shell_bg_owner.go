package tools

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/identityctx"
)

// Background-job identity & authority (MUSR-03 / D-17/D-18). Pre-Phase-36 the
// registry minted sequential sh_%d ids with no owner, so any caller could poll or
// kill any shell_id (trivially guessable → cross-session takeover). This file mints
// unguessable crypto-random ids, binds each job to its (identity, session) owner at
// start, and gates poll/kill on owner-match OR an explicit admin capability.

// localOwnerID is the seeded `local` identity (migration 0004) — the CLI /
// no-principal fallback owner. The CLI always runs as `local` (D-25); a background
// job started without an authenticated principal is owned by, and reachable by, `local`.
const localOwnerID = identityctx.LocalOperatorIdentity

// adminShellCapability grants cross-session poll/kill recovery (D-18). It reuses the
// existing capability_grants seam — governance.write — per the RESEARCH OQ resolution
// (no net-new settings.model.write). RBAC-02: alias of internal/identity.CapGovernanceWrite,
// the single declaration point — never a re-declared literal.
const adminShellCapability = identity.CapGovernanceWrite

// capabilityChecker is the narrow consumer-side seam (D-A2-02 "accept interfaces")
// used by tool-level administrator checks; *identity.Store satisfies it structurally.
// Shell poll/kill treat nil as owner-only, while deployment-global catalog mutations
// such as skill_manage treat nil as a complete denial.
type capabilityChecker interface {
	HasCapability(ctx context.Context, identityID, capability string) (bool, error)
}

// newBackgroundJobID mints an unguessable 128-bit crypto-random hex id for a background
// shell or a background tool call, replacing the pre-MUSR-03 sequential sh_%d. A
// crypto/rand failure is fatal to the start (no guessable fallback is ever minted —
// fail closed).
func newBackgroundJobID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("background job id: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}

// ownerFromContext resolves the caller principal: the authenticated identity from
// identityctx, or the `local` identity when no principal is scoped (CLI / bare ctx).
func ownerFromContext(ctx context.Context) string {
	if id := identityctx.IdentityID(ctx); id != "" {
		return id
	}
	return localOwnerID
}

// authorize is the poll/kill decision: allow iff the caller owns the job
// ((identity, session) both match) OR the caller holds the admin capability (D-18).
func (s *bgShell) authorize(callerIdentity, callerSession string, hasAdmin bool) bool {
	if hasAdmin {
		return true
	}
	return callerIdentity == s.ownerID && callerSession == s.sessionID
}

// ownedBy reports whether the ctx caller is the (identity, session) that started the job.
func (s *bgShell) ownedBy(ctx context.Context) bool {
	return ownerFromContext(ctx) == s.ownerID && SessionIDFromContext(ctx) == s.sessionID
}

// authorizeCaller resolves the ctx caller's (identity, session) and consults the admin
// capability ONLY when the caller does not own the job (avoids an unnecessary store hit
// on the common owner path). caps == nil ⇒ owner-only (fail-closed).
func authorizeCaller(ctx context.Context, caps capabilityChecker, sh *bgShell) bool {
	if sh.ownedBy(ctx) {
		return true
	}
	callerIdentity := ownerFromContext(ctx)
	hasAdmin := false
	if caps != nil {
		if ok, err := caps.HasCapability(ctx, callerIdentity, adminShellCapability); err == nil {
			hasAdmin = ok
		}
	}
	return sh.authorize(callerIdentity, SessionIDFromContext(ctx), hasAdmin)
}

// TerminateSession kills every RUNNING background shell owned by (ownerID, sessionID) and
// drops it from the registry — the conversation-delete leg (MUSR-05 step 4). It is
// owner-scoped by the (identity, session) binding each job captured at start, so a job a
// co-tenant started under the same session id (different owner) is never touched. Killing an
// already-finished job is skipped (it is pruned by completion). Idempotent + nil-safe.
func (b *BackgroundShells) TerminateSession(ownerID, sessionID string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	var kill []*bgShell
	for id, sh := range b.shells {
		if sh.ownerID != ownerID || sh.sessionID != sessionID {
			continue
		}
		sh.mu.Lock()
		running := !sh.done
		if running {
			sh.killed = true
			sh.exitCode = nil
		}
		sh.mu.Unlock()
		if running {
			kill = append(kill, sh)
		}
		delete(b.shells, id)
	}
	b.mu.Unlock()
	// cancel() outside the registry lock: it may block on the process group teardown, and the
	// job's reaper goroutine takes sh.mu — never hold b.mu across it (deadlock-free).
	for _, sh := range kill {
		sh.cancel()
	}
}

// ShellPoll reads new output from a background shell_exec job — Claude Code's
// BashOutput. Non-mutating: it only reads accumulated output + status.
type ShellPoll struct {
	Shells *BackgroundShells
	// Caps is the optional admin-capability seam for the D-18 cross-session recovery
	// path; nil ⇒ owner-only (foreign callers get the not-found shape).
	Caps capabilityChecker
}

type shellPollArgs struct {
	ShellID string `json:"shell_id"`
	Filter  string `json:"filter"`
}

func (p *ShellPoll) Spec() Spec {
	return Spec{
		Name:    "shell_poll",
		Summary: "Read new output from a background shell_exec job.",
		Description: "Retrieve output from a running or finished background shell started by shell_exec with \"background\": true. " +
			"Returns ONLY the output produced since your last poll, plus a final [aura_shell_bg {...}] footer with the shell_id and status (running | exited:<code> | killed). " +
			"Pass an optional regex 'filter' to keep only matching lines. Poll again to follow a long job; stop it with shell_kill.",
		Parameters: json.RawMessage(`{
  "type": "object",
  "properties": {
    "shell_id": {"type": "string", "description": "The id returned by the background shell_exec call."},
    "filter": {"type": "string", "description": "Optional regular expression; only output lines matching it are returned."}
  },
  "required": ["shell_id"]
}`),
		// Not deferred, for read_tool_output's reason: a background shell_exec RESULT
		// names this tool by hand ("read its final output with shell_poll (shell_id=...)"),
		// and so does the exit notification. A pointer the model is handed at runtime must
		// be callable when it is read -- deferring it makes the runtime text instruct the
		// model to call something absent from its manifest, which is the exact footgun
		// read_tool_output is always-loaded to avoid.
		Deferred: false,
	}
}

// Evict forwards a conversation-end signal to the shared background-shell
// registry, reclaiming finished shells (SessionEvictor, AG-015). ShellPoll is a
// registry tool, so the Runner's evict loop reaches the process-scoped registry
// through it; the prune is by completion, not by session.
func (p *ShellPoll) Evict(sessionID string) {
	if p == nil || p.Shells == nil {
		return
	}
	p.Shells.Evict(sessionID)
}

// TerminateSession forwards the conversation-delete signal (MUSR-05 step 4) to the shared
// background-shell registry, killing this (identity, session)'s running jobs. ShellPoll is a
// registry tool, so the Runner's delete lifecycle reaches the process-scoped registry through
// it (SessionJobTerminator, the owner-scoped analog of the Evict SessionEvictor path).
func (p *ShellPoll) TerminateSession(ownerID, sessionID string) {
	if p == nil || p.Shells == nil {
		return
	}
	p.Shells.TerminateSession(ownerID, sessionID)
}

func (p *ShellPoll) Execute(ctx context.Context, raw json.RawMessage) (ToolResult, error) {
	if p.Shells == nil {
		return ToolResult{}, fmt.Errorf("shell_poll: background shells are not available in this context")
	}
	var a shellPollArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return ToolResult{}, fmt.Errorf("shell_poll args: %w", err)
	}
	if strings.TrimSpace(a.ShellID) == "" {
		return ToolResult{}, fmt.Errorf("shell_poll: shell_id is required")
	}
	sh, ok := p.Shells.get(a.ShellID)
	if !ok || !authorizeCaller(ctx, p.Caps, sh) {
		// D-06 read = 404: a foreign job is indistinguishable from a missing one, so a
		// caller cannot probe another session's shell_ids for existence.
		return ToolResult{}, fmt.Errorf("shell_poll: unknown shell_id %q", a.ShellID)
	}
	var filter *regexp.Regexp
	if strings.TrimSpace(a.Filter) != "" {
		re, err := regexp.Compile(a.Filter)
		if err != nil {
			return ToolResult{}, fmt.Errorf("shell_poll: invalid filter regex: %w", err)
		}
		filter = re
	}
	chunk, status := sh.snapshot(filter, sh.ownedBy(ctx))
	ageMS := sh.age(time.Now()).Milliseconds() // MUSR-04 age metric (now - startedAt)
	// AG-015: reclaim OTHER finished shells on this poll (not the one being polled —
	// the model may re-poll it for a final read), so a long-lived daemon does not
	// accumulate finished-but-unpolled buffers until the next start.
	p.Shells.pruneFinishedExcept(a.ShellID)
	body := chunk
	if strings.TrimSpace(body) == "" {
		body = "[no new output]"
	}
	body = redactModelPreview(body)
	footer, _ := json.Marshal(map[string]any{"shell_id": a.ShellID, "status": status, "age_ms": ageMS})
	rendered := body + "\n[aura_shell_bg " + string(footer) + "]"
	res, err := NewResult(ctx, rendered)
	if err != nil {
		return ToolResult{}, err
	}
	res.Meta = &ToolResultMeta{"shell_id": a.ShellID, "status": status, "age_ms": ageMS}
	return res, nil
}

// ShellKill terminates a background shell_exec job — Claude Code's KillBash.
type ShellKill struct {
	Shells *BackgroundShells
	// Caps is the optional admin-capability seam for the D-18 cross-session recovery
	// path; nil ⇒ owner-only (a foreign kill is refused).
	Caps capabilityChecker
}

type shellKillArgs struct {
	ShellID string `json:"shell_id"`
}

func (k *ShellKill) Spec() Spec {
	return Spec{
		Name:    "shell_kill",
		Summary: "Terminate a background shell_exec job.",
		Description: "Kill a running background shell started by shell_exec (Claude Code's KillBash). " +
			"Takes the shell_id; returns success even if the job already finished (idempotent).",
		Parameters: json.RawMessage(`{
  "type": "object",
  "properties": {
    "shell_id": {"type": "string", "description": "The id of the background shell to terminate."}
  },
  "required": ["shell_id"]
}`),
		// Not deferred, for the same reason as shell_poll above: shell_exec's own
		// background result tells the model to "Stop it with shell_kill".
		Deferred:       false,
		Mutating:       true,
		OperationScope: OperationScopeAgent, OperationNormalizer: OperationNormalizerCanonical,
		ReplayPolicy: ReplayToolResult,
	}
}

func (k *ShellKill) Execute(ctx context.Context, raw json.RawMessage) (ToolResult, error) {
	if k.Shells == nil {
		return ToolResult{}, fmt.Errorf("shell_kill: background shells are not available in this context")
	}
	var a shellKillArgs
	if err := json.Unmarshal(raw, &a); err != nil {
		return ToolResult{}, fmt.Errorf("shell_kill args: %w", err)
	}
	if strings.TrimSpace(a.ShellID) == "" {
		return ToolResult{}, fmt.Errorf("shell_kill: shell_id is required")
	}
	sh, ok := k.Shells.get(a.ShellID)
	if !ok {
		return ToolResult{}, fmt.Errorf("shell_kill: unknown shell_id %q", a.ShellID)
	}
	if !authorizeCaller(ctx, k.Caps, sh) {
		// D-06 mutate = 403: a known-foreign kill is refused (not hidden) — the caller
		// is told it is not authorized rather than that the job is missing.
		return ToolResult{}, fmt.Errorf("shell_kill: not authorized to terminate shell_id %q", a.ShellID)
	}
	if err := k.Shells.kill(a.ShellID); err != nil {
		return ToolResult{}, err
	}
	return NewResult(ctx, fmt.Sprintf("shell %s terminated", a.ShellID))
}
