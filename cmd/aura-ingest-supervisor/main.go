package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/envutil"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/ingestsupervisor"
	"github.com/chetto1983/aura/internal/objectstore"
	"github.com/chetto1983/aura/internal/settings"
)

// routeTimeout bounds one route read's HTTP call -- the sidecar's /v1/models, a hosted
// catalogue -- well inside the supervisor's 15 s tick.
const routeTimeout = 10 * time.Second

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	printEnv := flag.Bool("print-embed-env", false,
		"print the embedding environment a child would receive, credential included, and exit")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(ctx, &db.Config{URL: strings.TrimSpace(os.Getenv("AURA_DB_URL"))})
	if err != nil {
		return fmt.Errorf("ingest supervisor database: %w", err)
	}
	defer pool.Close()
	store, err := settings.NewStore(pool, os.Getenv("AURA_AUTHULA_SECRET"))
	if err != nil {
		return fmt.Errorf("ingest supervisor settings: %w", err)
	}
	routes := &ingestsupervisor.RouteResolver{
		Store: store,
		// This process never overlays aura.settings onto its environment, so this is the
		// pre-overlay environment a deleted row must fall back to (spec §6).
		LookupEnv:  os.LookupEnv,
		Dimensions: envutil.IntDefault("AURA_EMBED_DIMENSIONS", config.DefaultEmbedDimensions),
		HTTP:       &http.Client{Timeout: routeTimeout},
	}
	if *printEnv {
		return printEmbedEnv(ctx, routes)
	}
	resolver, err := objectstore.NewIdentityStore(
		pool,
		os.Getenv("AURA_AUTHULA_SECRET"),
		objectstore.Credentials{
			Bucket:    os.Getenv("AURA_OBJECTSTORE_BUCKET"),
			AccessKey: os.Getenv("AURA_OBJECTSTORE_ACCESS_KEY"),
			SecretKey: os.Getenv("AURA_OBJECTSTORE_SECRET_KEY"),
		},
		identityctx.LocalOperatorIdentity,
	)
	if err != nil {
		return fmt.Errorf("ingest supervisor object store: %w", err)
	}
	workers, err := poolWorkers(os.Getenv("AURA_INGEST_WORKERS"))
	if err != nil {
		return err
	}
	fullPass, err := fullPassInterval(os.Getenv("AURA_INGEST_FULL_PASS_SEC"))
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	supervisor := ingestsupervisor.New(
		identity.New(pool), resolver, routes, objectstore.NewPgChangeLog(pool), ingestsupervisor.NewExecLauncher(),
		ingestsupervisor.Options{
			PollInterval: pollInterval(os.Getenv("AURA_INGEST_SUPERVISOR_INTERVAL")),
			StateRoot:    os.Getenv("AURA_INGEST_STATE_ROOT"),
			S3Endpoint:   os.Getenv("AURA_OBJECTSTORE_ENDPOINT"),
			S3Region:     os.Getenv("AURA_OBJECTSTORE_REGION"),
			Workers:      workers,
			FullPass:     fullPass,
			Logger:       logger,
		},
	)
	if err := supervisor.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

// printEmbedEnv is how a script that runs `python -m ingest.app` directly hands its child the
// route a supervised child would get: this resolution, never a space the script made up.
func printEmbedEnv(ctx context.Context, routes *ingestsupervisor.RouteResolver) error {
	route, err := routes.Resolve(ctx)
	if err != nil {
		return err
	}
	for _, entry := range route.Environment() {
		fmt.Println(entry)
	}
	return nil
}

func pollInterval(raw string) time.Duration {
	if interval, err := time.ParseDuration(strings.TrimSpace(raw)); err == nil && interval > 0 {
		return interval
	}
	return 0
}

// minFullPass keeps full passes from following each other back to back: below a minute the
// listing would run on every tick. maxFullPass is a week: change rows are pruned after one,
// and a longer value is a typo.
const (
	minFullPass = 60 * time.Second
	maxFullPass = 7 * 24 * time.Hour
)

// maxWorkers refuses a typo that would size the pool past any host: each run holds about
// 140-280 MiB (docs/superpowers/verification/2026-12-26-ingestion-pool-and-queues.md).
const maxWorkers = 64

// poolWorkers is AURA_INGEST_WORKERS, how many runs go at once: 0 when unset, which sizes the
// pool from the host (ingestsupervisor.SizeHost), refused when it is not a whole number from 1
// to maxWorkers.
func poolWorkers(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	workers, err := strconv.Atoi(raw)
	if err != nil || workers < 1 || workers > maxWorkers {
		return 0, fmt.Errorf("AURA_INGEST_WORKERS must be a whole number of runs from 1 to %d: %q", maxWorkers, raw)
	}
	return workers, nil
}

// fullPassInterval is AURA_INGEST_FULL_PASS_SEC: 0 (the default) when unset, refused outside
// minFullPass..maxFullPass rather than clamped, as the ingest itself refuses a low one.
func fullPassInterval(raw string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	seconds, err := strconv.ParseFloat(raw, 64)
	if err != nil || !(seconds >= minFullPass.Seconds() && seconds <= maxFullPass.Seconds()) {
		return 0, fmt.Errorf("AURA_INGEST_FULL_PASS_SEC must be a number of seconds from %g to %g: %q",
			minFullPass.Seconds(), maxFullPass.Seconds(), raw)
	}
	return time.Duration(seconds * float64(time.Second)), nil
}
