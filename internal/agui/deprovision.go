package agui

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/chetto1983/aura/internal/identity"
)

// deprovision.go is the symmetric de-provisioning saga (Phase 36 D-27), the reverse of the
// provisioning saga in onboarding_provision.go. Soft-delete is two-phase: Deactivate is
// IMMEDIATE (block login by killing the Authula sessions, pause the identity's scheduled
// tasks, stamp deactivated_at + a grace-window purge_after) and retains the data for a grace
// window; Purge runs AFTER the grace window and tears down every plane the provisioning saga
// built, in reverse order — the OpenRouter key (plan 02-06, CRED-08), the scheduled tasks, the
// sandbox box, the Gofer user with its mailboxes, conversations, memory, the Garage bucket/key,
// the per-identity dirs, then the aura identity row and the Authula user. Every step is journaled on
// aura.provisioning_saga with kind='deprovision' (migration 0028) and is idempotent
// (Delete/Deny by-id 404=success, RemoveAll, FK-cascade delete), so an interrupted purge
// re-runs and converges to a fully-removed identity with NO orphaned Authula user, Garage
// bucket, :User graph edge, per-identity directory, Gofer user, or live OpenRouter key
// (T-36-08-I).
//
// Like the provisioning saga, every teardown is a narrow consumer-side port so the agui
// package stays free of the concrete stores; the composition root wires the adapters and
// unit tests inject fakes. A nil port skips its plane (an unwired plane is a no-op) — used
// by the pre-cutover path and the unit tests.
//
// Phase 2 (D-03/RBAC-07): Deactivate and Purge/PurgeOne each call
// identity.CanDeactivateIdentity/CanRemoveIdentity before any journal write or mutating port
// call, so the last-administrator-cannot-remove-itself refusal lives in the saga ONCE and
// covers the CLI (aura identity deactivate|purge) and the HTTP route (plan 02-07) with one
// check rather than two. The caller identity comes from the context principal
// (principalFrom); the grace-window cron sweep and the CLI run headless with no principal on
// the context, so deprovisionCaller substitutes a sentinel that can never equal a real
// identity id — the caller is not the subject by construction, and the sweep is unaffected.

// defaultDeprovisionGrace is the soft-delete retention window (D-27): after Deactivate the
// identity's data is retained this long before Purge may hard-delete it. Overridable via
// DeprovisionDeps.GraceWindow.
const defaultDeprovisionGrace = 7 * 24 * time.Hour

// DeprovisionTarget identifies one identity to tear down. IdentityID keys every per-identity
// plane; IdentityName is what the aura identity delete cascades on; AuthulaUserID is the
// Authula user to remove + whose sessions to kill. The grace-window scan (ListPurgeable)
// returns fully-populated targets.
type DeprovisionTarget struct {
	IdentityID    string
	IdentityName  string
	AuthulaUserID string
	// IsAdministrative reports whether this identity holds an administrative capability
	// (identity.create or identity.delete) at resolution time — the input
	// CanDeactivateIdentity/CanRemoveIdentity need to refuse an administrative identity's
	// self-removal (D-03, RBAC-07). Populated by IdentityDeactivator.ResolveTarget/
	// ListPurgeable; zero value (false) for a target built without a live lookup.
	IsAdministrative bool
}

// headlessDeprovisionCaller stands in for the caller identity when there is no principal on
// the context — the grace-window cron sweep and the CLI both run headless. It is not an
// identity: it exists only so CanDeactivateIdentity/CanRemoveIdentity's non-empty-id
// deny-by-default check (RBAC-09) does not conflate "no principal" with "empty id", while
// guaranteeing "caller equals subject" can never be true for a headless call (real identity
// ids are UUIDs, this is not one) — the predicate returns nil and the sweep/CLI converge
// exactly as they did before this phase.
const headlessDeprovisionCaller = "system:headless-deprovision"

// deprovisionCaller resolves the acting identity for the authorization check: the
// authenticated context principal when one is set, else the headless sentinel.
func deprovisionCaller(ctx context.Context) string {
	if id := principalFrom(ctx); id != "" {
		return id
	}
	return headlessDeprovisionCaller
}

// IdentityDeactivator owns the aura.identities soft-delete columns (0029): MarkDeactivated
// stamps deactivated_at=now + purge_after=graceEnd (idempotent); ListPurgeable returns the
// targets whose purge_after has elapsed (deactivated AND past grace); ResolveTarget hydrates
// one target (name + authula user) for an identity id.
type IdentityDeactivator interface {
	MarkDeactivated(ctx context.Context, identityID string, purgeAfter time.Time) error
	ListPurgeable(ctx context.Context, now time.Time) ([]DeprovisionTarget, error)
	ResolveTarget(ctx context.Context, identityID string) (DeprovisionTarget, error)
}

// SessionTerminator blocks login immediately by deleting every Authula session for the
// user (Authula SessionService.DeleteAllByUserID). Idempotent.
type SessionTerminator interface {
	KillSessions(ctx context.Context, authulaUserID string) error
}

// JobTerminator stops an identity's scheduled tasks from firing. It kills no in-flight job: a
// run already in progress still finishes. Idempotent.
type JobTerminator interface {
	TerminateJobs(ctx context.Context, identityID string) error
}

// ScheduledTaskPurger deletes every scheduled task of the identity, whatever its status, and
// with them their runs and those runs' notifications. Nothing else does: the tasks name the
// identity in a text column with no foreign key, so they outlive its row, keep firing, and keep
// what the notifications told the person. Idempotent: an identity with no tasks is a success.
type ScheduledTaskPurger interface {
	PurgeScheduledTasks(ctx context.Context, identityID string) error
}

// OpenRouterKeyRevoker revokes one identity's OpenRouter key (plan 02-06, CRED-08). It
// takes the identity id rather than the key hash, so the composition-root adapter owns
// the identitykey.Store lookup and this package stays free of that concrete store, as
// this file's own header requires. Idempotent: an identity with no stored key, or one
// already revoked, converges to success rather than failing — the adapter distinguishes
// "no key row" (nothing to do) from "revoke failed" (a real error), and RevokeKey's own
// DELETE-then-verifying-GET pair (internal/openrouterprovision, CRED-08) is what proves
// the second case rather than assuming it.
type OpenRouterKeyRevoker interface {
	RevokeKey(ctx context.Context, identityID string) error
}

// OpenRouterKeyDisabler switches off a deactivated identity's OpenRouter key at the provider,
// so it cannot spend through the grace window before the purge revokes it. An identity with no
// key is a success.
type OpenRouterKeyDisabler interface {
	DisableKey(ctx context.Context, identityID string) error
}

// ConversationPurger deletes the identity's conversations + turns (owner-scoped). Idempotent.
type ConversationPurger interface {
	PurgeConversations(ctx context.Context, identityID string) error
}

// MemoryPurger erases the identity's long-term memory, which is one ArcadeDB database and
// one server user (internal/arcadedb/tenant.go). Idempotent: it asserts the postcondition
// (the database is gone, the credential is refused) rather than the drop's exit code, so a
// re-run over an already-purged identity converges instead of failing forever.
type MemoryPurger interface {
	PurgeMemory(ctx context.Context, identityID string) error
}

// SandboxPurger destroys the identity's per-identity box: the container, its egress
// sidecar, and the workspace volume. Idempotent -- destroying an absent box converges,
// because the backend does not raise removing something that is already gone.
//
// It is the box's ONLY teardown. Nothing else sweeps one: the idle reaper suspends and
// retains by design, and the container name is derived from the identity id, so a box
// outliving its identity is an orphan no later run can attribute to anyone.
type SandboxPurger interface {
	DestroySandbox(ctx context.Context, identityID string) error
}

// IdentityDeleter hard-deletes the aura identity by name, cascading capability_grants, the
// identity_auth_link, and the identity_object_store row via FK ON DELETE CASCADE. Idempotent
// (deleting an absent identity affects zero rows). It is the AuraLegWriter.DeleteIdentity
// leg reused as the reverse of Leg A.
type IdentityDeleter interface {
	DeleteIdentity(ctx context.Context, identityName string) error
}

// MailboxPurger deletes the identity's Gofer user: its mailboxes, its per-user store and its
// sealed provider credentials, and keeps Gofer from importing that identity's accounts again.
// Gofer answers once the deletion is durable and finishes it on its own, after a restart too, so
// a success means "under way", not "gone". Idempotent: an identity with no Gofer user is a
// success. The provider-side grants are untouched: the PIM still holds the same ones.
type MailboxPurger interface {
	PurgeMailboxes(ctx context.Context, identityID string) error
}

// AuthulaUserDeleter removes the Authula user (the account cascades) — the reverse of Leg B.
// Idempotent.
type AuthulaUserDeleter interface {
	DeleteUser(ctx context.Context, authulaUserID string) error
}

// DeprovisionDeps bundles the reverse-leg ports + the journal + the grace window. Every
// port is optional (nil skips that plane) so the composition root can wire the planes it
// has and unit tests inject a subset.
type DeprovisionDeps struct {
	Journal        SagaJournal
	Deactivator    IdentityDeactivator
	Sessions       SessionTerminator
	Jobs           JobTerminator
	ScheduledTasks ScheduledTaskPurger
	Conversations  ConversationPurger
	Memory         MemoryPurger
	ObjectStore    ObjectStoreProvisioner
	Filesystem     FilesystemProvisioner
	Sandbox        SandboxPurger
	Mailboxes      MailboxPurger
	OpenRouterKey  OpenRouterKeyRevoker
	KeyDisabler    OpenRouterKeyDisabler
	IdentityDelete IdentityDeleter
	AuthulaDelete  AuthulaUserDeleter
	GraceWindow    time.Duration
}

// Deprovisioner runs the two-phase soft-delete + purge saga. It is safe for concurrent use
// across identities (each call is keyed on its own identity id / saga id).
type Deprovisioner struct {
	deps DeprovisionDeps
	// authula guards the two ports the daemon can only supply after this saga is built.
	// `aura serve` wires the cron dispatch and the AG-UI server before buildAuthDeps, so
	// both consumers hold the saga while the Authula provider still does not exist; the
	// write happens once, on the boot goroutine, and the reads happen on many afterwards.
	authula sync.RWMutex
}

// NewDeprovisioner assembles the saga over the supplied reverse-leg ports.
func NewDeprovisioner(d DeprovisionDeps) *Deprovisioner {
	return &Deprovisioner{deps: d}
}

// SetAuthulaTeardown supplies the two reverse legs whose provider is assembled after this
// saga is built: the session kill that blocks login on Deactivate, and the user delete that
// keeps a removed identity from outliving its account on Purge. Until it is called each leg
// nil-skips — which is what left six Authula users behind identities the cockpit had already
// removed (measured on the live stack 2026-09-12; every other plane was clean). Call it
// during boot, before the daemon serves: the ports are read under the same lock afterwards.
func (d *Deprovisioner) SetAuthulaTeardown(sessions SessionTerminator, deleter AuthulaUserDeleter) {
	if d == nil {
		return
	}
	d.authula.Lock()
	defer d.authula.Unlock()
	d.deps.Sessions, d.deps.AuthulaDelete = sessions, deleter
}

func (d *Deprovisioner) sessionTerminator() SessionTerminator {
	d.authula.RLock()
	defer d.authula.RUnlock()
	return d.deps.Sessions
}

func (d *Deprovisioner) authulaDeleter() AuthulaUserDeleter {
	d.authula.RLock()
	defer d.authula.RUnlock()
	return d.deps.AuthulaDelete
}

func (d *Deprovisioner) graceWindow() time.Duration {
	if d.deps.GraceWindow > 0 {
		return d.deps.GraceWindow
	}
	return defaultDeprovisionGrace
}

// Deactivate is the IMMEDIATE soft-delete step (D-27): it stamps deactivated_at + a
// grace-window purge_after, kills the Authula sessions (blocking login), pauses the identity's
// scheduled tasks and disables its OpenRouter key. A run already in progress still finishes.
// Journaled (kind=deprovision, step=deactivate) and idempotent.
// It resolves the target (for the Authula user id) from the identity id.
func (d *Deprovisioner) Deactivate(ctx context.Context, identityID string) error {
	target, err := d.resolve(ctx, identityID)
	if err != nil {
		return err
	}
	if err := identity.CanDeactivateIdentity(deprovisionCaller(ctx), identityID, target.IsAdministrative); err != nil {
		return err
	}
	run := newSagaRun(ctx, d.deps.Journal, sagaKindDeprovision, identityID)
	purgeAfter := time.Now().UTC().Add(d.graceWindow())
	return run.step(ctx, sagaStepDeactivate, func(ctx context.Context) error {
		if d.deps.Deactivator != nil {
			if err := d.deps.Deactivator.MarkDeactivated(ctx, identityID, purgeAfter); err != nil {
				return err
			}
		}
		if sessions := d.sessionTerminator(); sessions != nil && target.AuthulaUserID != "" {
			if err := sessions.KillSessions(ctx, target.AuthulaUserID); err != nil {
				return err
			}
		}
		if d.deps.Jobs != nil {
			if err := d.deps.Jobs.TerminateJobs(ctx, identityID); err != nil {
				return err
			}
		}
		if d.deps.KeyDisabler != nil {
			if err := d.deps.KeyDisabler.DisableKey(ctx, identityID); err != nil {
				return err
			}
		}
		return nil
	})
}

// Purge runs the symmetric reverse saga after the grace window: the OpenRouter key, then the
// scheduled tasks with their runs and notifications, then the sandbox box, then the Gofer user
// with its mailboxes, then conversations, then the memory database, then the Garage
// bucket+key, then the per-identity dirs, then the aura identity (cascading grants + link +
// object-store row), then the Authula user. Journaled
// (kind=deprovision), idempotent, and resumable — a re-run skips the steps the journal
// marks done and re-runs the rest until the identity is fully removed with no orphans.
func (d *Deprovisioner) Purge(ctx context.Context, target DeprovisionTarget) error {
	if err := identity.CanRemoveIdentity(deprovisionCaller(ctx), target.IdentityID, target.IsAdministrative); err != nil {
		return err
	}
	if d.deps.IdentityDelete != nil && target.IdentityName != "" {
		switch {
		case d.deps.Conversations == nil:
			return fmt.Errorf("deprovision preflight: conversation purger is required before identity deletion")
		// An unwired memory purger is worse than a failing one: deleting the identity row
		// cascades the whole Postgres catalog, and the ArcadeDB database that outlives it
		// has no owner row left to find it by. Nothing would ever sweep it.
		case d.deps.Memory == nil:
			return fmt.Errorf("deprovision preflight: memory purger is required before identity deletion")
		}
	}
	run := newSagaRun(ctx, d.deps.Journal, sagaKindDeprovision, target.IdentityID)

	// VERY FIRST — reverse of the provisioning order (plan 02-06): the OpenRouter key
	// is minted LAST of every eager forward leg (after every resource plane), so it is
	// revoked FIRST here, ahead of even the sandbox teardown below. Revoking is a
	// provider-side network call independent of every local plane, so there is no
	// ordering hazard in doing it before the sandbox/data/resource legs the way there
	// would be for, say, filesystem vs. sandbox.
	//
	// What this step CANNOT do, and must not be read as claiming: the provider keeps
	// the deleted key's consumption in its own analytics
	// (.planning/phases/02-two-roles-and-a-budget/02-OPENROUTER-API.md, "Not measured —
	// do not assume"). Revoking stops future spend and access; it does not erase the
	// identity's past usage from OpenRouter's own records. The user-facing statement of
	// that limit belongs in the removal dialog's copy (plan 02-08), not here.
	if d.deps.OpenRouterKey != nil {
		if err := run.step(ctx, sagaStepOpenRouterKey, func(ctx context.Context) error {
			return d.deps.OpenRouterKey.RevokeKey(ctx, target.IdentityID)
		}); err != nil {
			return err
		}
	}

	// Ahead of the box, because a task is what starts new work: one firing after the box is
	// gone would wake another, and a purge that came straight here without a deactivation
	// still has active tasks. An id-only target reaches this step too, so a purge resumed
	// after the identity row went (`--resume-resources`) still finds what names that id.
	if d.deps.ScheduledTasks != nil {
		if err := run.step(ctx, sagaStepScheduledTasks, func(ctx context.Context) error {
			return d.deps.ScheduledTasks.PurgeScheduledTasks(ctx, target.IdentityID)
		}); err != nil {
			return err
		}
	}

	// NEXT, ahead of every data plane. The box is the only LIVE COMPUTE this identity
	// owns: it holds a shell that can still write to the workspace volume, and through the
	// materialized mounts to the very filesystem roots the dirs step removes below. Erasing
	// a plane while something can still write to it is how an orphan is made.
	if d.deps.Sandbox != nil {
		if err := run.step(ctx, sagaStepSandbox, func(ctx context.Context) error {
			return d.deps.Sandbox.DestroySandbox(ctx, target.IdentityID)
		}); err != nil {
			return err
		}
	}
	// Right after the box, the last thing that could still act as the identity: its mail goes
	// before its own data, so a refusal here stops the saga while everything is still findable.
	if d.deps.Mailboxes != nil {
		if err := run.step(ctx, sagaStepMailboxes, func(ctx context.Context) error {
			return d.deps.Mailboxes.PurgeMailboxes(ctx, target.IdentityID)
		}); err != nil {
			return err
		}
	}
	if d.deps.Conversations != nil {
		if err := run.step(ctx, sagaStepConversations, func(ctx context.Context) error {
			return d.deps.Conversations.PurgeConversations(ctx, target.IdentityID)
		}); err != nil {
			return err
		}
	}
	if d.deps.Memory != nil {
		if err := run.step(ctx, sagaStepMemory, func(ctx context.Context) error {
			return d.deps.Memory.PurgeMemory(ctx, target.IdentityID)
		}); err != nil {
			return err
		}
	}
	if d.deps.ObjectStore != nil {
		if err := run.step(ctx, sagaStepObjectStore, func(ctx context.Context) error {
			return d.deps.ObjectStore.DeprovisionObjectStore(ctx, target.IdentityID)
		}); err != nil {
			return err
		}
	}
	if d.deps.Filesystem != nil {
		if err := run.step(ctx, sagaStepDirs, func(ctx context.Context) error {
			return d.deps.Filesystem.DeprovisionIdentityDirs(ctx, target.IdentityID)
		}); err != nil {
			return err
		}
	}
	// The aura identity delete cascades capability_grants + identity_auth_link +
	// identity_object_store row (FK ON DELETE CASCADE). Skipped when the target name is
	// unknown (a target hydrated only for a resource-plane purge).
	if d.deps.IdentityDelete != nil && target.IdentityName != "" {
		if err := run.step(ctx, sagaStepIdentityRow, func(ctx context.Context) error {
			return d.deps.IdentityDelete.DeleteIdentity(ctx, target.IdentityName)
		}); err != nil {
			return err
		}
	}
	if deleter := d.authulaDeleter(); deleter != nil && target.AuthulaUserID != "" {
		if err := run.step(ctx, sagaStepAuthula, func(ctx context.Context) error {
			return deleter.DeleteUser(ctx, target.AuthulaUserID)
		}); err != nil {
			return err
		}
	}
	return nil
}

// PurgeOne resolves an identity id to a full target and purges it. It is the forced-purge
// entry (an admin "purge now" or a test) that bypasses the grace-window scan.
func (d *Deprovisioner) PurgeOne(ctx context.Context, identityID string) error {
	target, err := d.resolve(ctx, identityID)
	if err != nil {
		return err
	}
	return d.Purge(ctx, target)
}

// PurgeExpired scans for identities past their grace window and purges each. It is the
// scheduled entry the cron identity-purge handler drives. A per-identity failure is logged
// and skipped (the batch continues); the next scan retries it (resumable). It returns the
// number successfully purged.
func (d *Deprovisioner) PurgeExpired(ctx context.Context, now time.Time) (int, error) {
	if d.deps.Deactivator == nil {
		return 0, nil
	}
	targets, err := d.deps.Deactivator.ListPurgeable(ctx, now)
	if err != nil {
		return 0, err
	}
	purged := 0
	for _, t := range targets {
		if err := d.Purge(ctx, t); err != nil {
			slog.Error("deprovision: purge identity failed (will retry next scan)", "step", "purge")
			continue
		}
		purged++
	}
	return purged, nil
}

// resolve hydrates a full target from an identity id via the Deactivator, falling back to
// an id-only target when no Deactivator is wired (the resource-plane-only path).
func (d *Deprovisioner) resolve(ctx context.Context, identityID string) (DeprovisionTarget, error) {
	if d.deps.Deactivator == nil {
		return DeprovisionTarget{IdentityID: identityID}, nil
	}
	return d.deps.Deactivator.ResolveTarget(ctx, identityID)
}
