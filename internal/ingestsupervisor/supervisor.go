// Package ingestsupervisor runs the identity-scoped CocoIndex ingest, as one-shot runs, for
// every active user that already owns a provisioned Garage credential: a full pass over the
// bucket now and then, and between full passes a changes run over the rows Aura recorded.
package ingestsupervisor

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/objectstore"
)

const (
	defaultPollInterval = 15 * time.Second
	defaultStateRoot    = "/state"
	defaultFullPass     = 30 * time.Minute
	// wakeBuffer holds notifications between two turns of Run's loop; one past it is dropped.
	wakeBuffer = 1024
)

// IdentityLister is the existing identity-store surface used to discover active users.
type IdentityLister interface {
	ListIdentities(context.Context) ([]identity.Identity, error)
}

// CredentialResolver is the existing RLS-scoped Garage credential resolver.
type CredentialResolver interface {
	Resolve(context.Context) (objectstore.Credentials, error)
}

// ChangeSource says which identities have recorded changes: their highest seq, read under
// their RLS, and a hint each time a change commits (objectstore.PgChangeLog).
type ChangeSource interface {
	MaxSeq(ctx context.Context, identityID string) (int64, error)
	Listen(ctx context.Context, wake func(identityID string)) error
}

// Process is one running identity-scoped CocoIndex child.
type Process interface {
	Done() <-chan error
	Stop(context.Context) error
}

// Launcher starts a CocoIndex process from an identity-scoped specification.
type Launcher interface {
	Start(context.Context, ProcessSpec) (Process, error)
}

// RouteSource resolves the embedding route every child embeds with (RouteResolver).
type RouteSource interface {
	Resolve(context.Context) (EmbedRoute, error)
}

// Options configure discovery cadence, the pool and the non-secret shared S3 route.
type Options struct {
	PollInterval time.Duration
	StateRoot    string
	S3Endpoint   string
	S3Region     string
	// Workers is how many runs go at once (AURA_INGEST_WORKERS); SizeHost's when unset.
	Workers int
	// FullPass is how long after its last good full pass an identity gets another, so what
	// was written from outside Aura is found (AURA_INGEST_FULL_PASS_SEC). Between full
	// passes, recorded changes run as changes runs.
	FullPass time.Duration
	Logger   *slog.Logger
}

// ProcessSpec is the complete private binding for one CocoIndex child.
type ProcessSpec struct {
	IdentityID string
	Bucket     string
	AccessKey  string
	SecretKey  string
	S3Endpoint string
	S3Region   string
	StateDB    string
	// Embed is the embedding route. It is part of the fingerprint, so a route change
	// restarts the child and CocoIndex re-embeds under the new space.
	Embed EmbedRoute
	// Changes, set on one launch, makes it a changes run over those rows. It is not part of
	// the fingerprint: it says what one run does, not what the identity is bound to.
	Changes *ChangeRange
}

// ChangeRange is the change rows a changes run applies: seq in (After, Until].
type ChangeRange struct {
	After, Until int64
}

// Environment overlays a child binding onto inherited deployment configuration.
// Existing values for the owned keys are replaced rather than duplicated.
func (s ProcessSpec) Environment(base []string) []string {
	overrides := append([]string{
		"AURA_INGEST_IDENTITY_ID=" + s.IdentityID,
		"AURA_INGEST_S3_ENDPOINT=" + s.S3Endpoint,
		"AURA_INGEST_S3_BUCKET=" + s.Bucket,
		"AURA_INGEST_S3_ACCESS_KEY_ID=" + s.AccessKey,
		"AURA_INGEST_S3_SECRET_ACCESS_KEY=" + s.SecretKey,
		"AURA_INGEST_S3_REGION=" + s.S3Region,
		"COCOINDEX_DB=" + s.StateDB,
	}, s.Embed.Environment()...)
	if s.Changes == nil {
		overrides = append(overrides, "AURA_INGEST_RUN=full")
	} else {
		overrides = append(overrides, "AURA_INGEST_RUN=changes",
			"AURA_INGEST_CHANGES_AFTER="+strconv.FormatInt(s.Changes.After, 10),
			"AURA_INGEST_CHANGES_UNTIL="+strconv.FormatInt(s.Changes.Until, 10))
	}
	owned := make(map[string]struct{}, len(overrides))
	for _, entry := range overrides {
		owned[environmentKey(entry)] = struct{}{}
	}
	env := make([]string, 0, len(base)+len(overrides))
	for _, entry := range base {
		if _, replace := owned[environmentKey(entry)]; !replace {
			env = append(env, entry)
		}
	}
	return append(env, overrides...)
}

func (s ProcessSpec) fingerprint() [sha256.Size]byte {
	fields := []string{s.IdentityID, s.Bucket, s.AccessKey, s.SecretKey, s.S3Endpoint, s.S3Region, s.StateDB}
	return sha256.Sum256([]byte(strings.Join(append(fields, s.Embed.Environment()...), "\x00")))
}

// Supervisor keeps the desired identities' specs and runs their ingest as one-shot runs, at
// most Options.Workers at a time (pool.go).
type Supervisor struct {
	lister   IdentityLister
	resolver CredentialResolver
	routes   RouteSource
	changes  ChangeSource
	launcher Launcher
	options  Options
	unbound  map[string]string
	// route is the last embedding route that resolved, routed whether one ever has, and
	// routeErr the failure last logged, so a failure that persists is logged once.
	route    EmbedRoute
	routed   bool
	routeErr string

	identities map[string]*identityState
	running    int
	// scheduledRunning counts the runs going that are scheduled full passes (pool.go).
	scheduledRunning int
	results          chan runResult
	positionErr      map[string]string
	now              func() time.Time
}

// New constructs a supervisor over Aura's existing identity and object-store seams, the
// embedding route every run embeds with and the change rows that say who has work.
func New(
	lister IdentityLister, resolver CredentialResolver, routes RouteSource, changes ChangeSource,
	launcher Launcher, options Options,
) *Supervisor {
	if options.PollInterval <= 0 {
		options.PollInterval = defaultPollInterval
	}
	if strings.TrimSpace(options.StateRoot) == "" {
		options.StateRoot = defaultStateRoot
	}
	if strings.TrimSpace(options.S3Region) == "" {
		options.S3Region = "garage"
	}
	if options.FullPass <= 0 {
		options.FullPass = defaultFullPass
	}
	if options.Logger == nil {
		options.Logger = slog.Default()
	}
	if options.Workers <= 0 {
		size := SizeHost("/")
		options.Workers = size.Workers
		options.Logger.Info("ingest pool sized from the host", "workers", size.Workers, "cores", size.Cores,
			"available_mib", size.Available>>20, "memory_measured", size.Measured)
	} else {
		options.Logger.Info("ingest pool sized by AURA_INGEST_WORKERS", "workers", options.Workers)
	}
	return &Supervisor{
		lister: lister, resolver: resolver, routes: routes, changes: changes, launcher: launcher,
		options: options, unbound: make(map[string]string),
		identities: make(map[string]*identityState), positionErr: make(map[string]string),
		// One slot per worker: a run's result is always received, even during shutdown.
		results: make(chan runResult, options.Workers), now: time.Now,
	}
}

// Run reconciles immediately, then on every tick, on every change notification and after
// every run, until shutdown stops the runs still going.
func (s *Supervisor) Run(ctx context.Context) error {
	if s.lister == nil || s.resolver == nil || s.routes == nil || s.changes == nil || s.launcher == nil {
		return errors.New("ingest supervisor requires identity, credential, embedding route, change, and process dependencies")
	}
	listenCtx, stopListening := context.WithCancel(ctx)
	wakes := make(chan string, wakeBuffer)
	listened := make(chan struct{})
	go func() {
		defer close(listened)
		// A full buffer drops the wake: the tick's MaxSeq poll finds the same rows.
		_ = s.changes.Listen(listenCtx, func(identityID string) {
			select {
			case wakes <- identityID:
			default:
			}
		})
	}()
	defer func() {
		stopListening()
		<-listened
	}()
	if err := s.Reconcile(ctx); err != nil {
		s.options.Logger.Error("initial ingest reconciliation failed", "error", err)
	}
	ticker := time.NewTicker(s.options.PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return errors.Join(ctx.Err(), s.stopAll(ctx))
		case <-ticker.C:
			if err := s.Reconcile(ctx); err != nil {
				s.options.Logger.Error("ingest reconciliation failed", "error", err)
			}
		case identityID := <-wakes:
			s.wake(identityID)
			s.dispatch(ctx)
		case result := <-s.results:
			s.finish(result)
			s.dispatch(ctx)
		}
	}
}

// Reconcile refreshes the desired identities, their specs and their change positions, stops
// the runs of identities no longer desired, and starts the runs that are due.
func (s *Supervisor) Reconcile(ctx context.Context) error {
	route, routed := s.embedRoute(ctx)
	if !routed {
		return nil
	}
	desired, err := s.desiredSpecs(ctx, route)
	if err != nil {
		return err
	}
	stopErr := s.forgetUndesired(ctx, desired)
	for identityID, spec := range desired {
		state := s.identities[identityID]
		if state == nil {
			state = &identityState{spec: spec, waitingSince: s.now()}
			s.identities[identityID] = state
			s.loadPosition(identityID, state)
		}
		state.spec = spec
		if latest, ok := s.readPosition(ctx, identityID); ok {
			state.latest = latest
			// Below what was covered: the database came back from an older backup, whose
			// sequence hands out seqs a changes run would skip, or every row was pruned. Only a
			// full pass covers the bucket again from there.
			state.needFull = state.needFull || latest < state.covered
		}
	}
	s.dispatch(ctx)
	return stopErr
}

// desiredSpecs is one spec per provisioned, active user identity, on route.
func (s *Supervisor) desiredSpecs(ctx context.Context, route EmbedRoute) (map[string]ProcessSpec, error) {
	identities, err := s.lister.ListIdentities(ctx)
	if err != nil {
		return nil, fmt.Errorf("list identities: %w", err)
	}
	desired := make(map[string]ProcessSpec)
	seenUsers := make(map[string]struct{})
	for _, item := range identities {
		if item.Kind != "user" || item.Deactivated {
			continue
		}
		seenUsers[item.ID] = struct{}{}
		identityCtx := identityctx.WithIdentityID(ctx, item.ID)
		credentials, resolveErr := s.resolver.Resolve(identityCtx)
		if resolveErr != nil {
			if previous := s.unbound[item.ID]; previous != resolveErr.Error() {
				s.options.Logger.Warn("identity has no usable Garage binding", "identity", item.ID, "error", resolveErr)
				s.unbound[item.ID] = resolveErr.Error()
			}
			continue
		}
		delete(s.unbound, item.ID)
		desired[item.ID] = ProcessSpec{
			IdentityID: item.ID,
			Bucket:     credentials.Bucket, AccessKey: credentials.AccessKey, SecretKey: credentials.SecretKey,
			S3Endpoint: s.options.S3Endpoint, S3Region: s.options.S3Region,
			StateDB: filepath.Join(s.options.StateRoot, item.ID, "coco.db"),
			Embed:   route,
		}
	}
	for identityID := range s.unbound {
		if _, stillActive := seenUsers[identityID]; !stillActive {
			delete(s.unbound, identityID)
		}
	}
	return desired, nil
}

// readPosition is the identity's highest change seq. A failure is logged once per change of
// failure and leaves the last value read in place.
func (s *Supervisor) readPosition(ctx context.Context, identityID string) (int64, bool) {
	latest, err := s.changes.MaxSeq(ctx, identityID)
	if err != nil {
		if s.positionErr[identityID] != err.Error() {
			s.options.Logger.Warn("identity change position unread", "identity", identityID, "error", err)
			s.positionErr[identityID] = err.Error()
		}
		return 0, false
	}
	delete(s.positionErr, identityID)
	return latest, true
}

// embedRoute is the route this tick's runs embed with. A route that does not resolve keeps
// the last one that did, so identities keep their specs and runs go on with it. Before any
// route has resolved there is nothing to run. Each change of failure is logged once, as an
// unbound identity is.
func (s *Supervisor) embedRoute(ctx context.Context) (EmbedRoute, bool) {
	route, err := s.routes.Resolve(ctx)
	if err != nil {
		if s.routeErr != err.Error() {
			s.options.Logger.Warn("embedding route unresolved; runs keep the last one resolved", "error", err)
			s.routeErr = err.Error()
		}
		return s.route, s.routed
	}
	if !s.routed || s.routeErr != "" || route.Space != s.route.Space {
		s.options.Logger.Info("embedding route resolved", "space", route.Space, "model", route.Model)
	}
	s.route, s.routed, s.routeErr = route, true, ""
	return route, true
}

func environmentKey(entry string) string {
	key, _, _ := strings.Cut(entry, "=")
	return key
}
