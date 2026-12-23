package webauth

import (
	"log/slog"
	"strings"
	"testing"
)

// Authula sets its logger up before it opens the database, so a refused connection is enough
// to run that code without Postgres.
func TestNewKeepsTheProcessLogger(t *testing.T) {
	captureSlog(t)
	before := slog.Default()

	provider, err := New(Config{DSN: "postgres://aura@127.0.0.1:1/aura?sslmode=disable", Secret: goldenSecret})
	if err == nil {
		_ = provider.Close()
		t.Fatal("New reached a database on port 1")
	}
	if !strings.Contains(err.Error(), "authula init") {
		t.Fatalf("New failed before Authula started: %v", err)
	}

	if slog.Default() != before {
		t.Error("New replaced the process logger")
	}
}

// aura serve builds Authula before obs.InitRuntime installs the logger its lines must reach.
func TestAuthulaLogsThroughTheProcessLoggerOfTheMoment(t *testing.T) {
	logger := processLogger{}
	logged := captureSlog(t)

	logger.Debug("hidden below info")
	logger.Info("a", "k", 1)
	logger.Warn("b", "k", 2)
	logger.Error("c", "k", 3)

	var lines []string
	for line := range strings.Lines(logged.String()) {
		_, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		lines = append(lines, rest)
	}
	if got, want := strings.Join(lines, "\n"), "level=INFO msg=a k=1\nlevel=WARN msg=b k=2\nlevel=ERROR msg=c k=3"; got != want {
		t.Errorf("logged:\n%s\nwant:\n%s", got, want)
	}
}
