package webauth

import "log/slog"

// processLogger is Authula's logger: slog's default at the moment of each line. Without a
// logger of its own, authula.New installs a console one as the process default, and what is
// built next keeps it, past Aura's redaction (internal/bootstrap/logger.go, v1.52.0).
// The default is not read once because aura serve starts Authula before obs.InitRuntime: a
// boot logger kept from then reaches Aura's handler with every line at level INFO.
type processLogger struct{}

func (processLogger) Debug(msg string, args ...any) { slog.Debug(msg, args...) }
func (processLogger) Info(msg string, args ...any)  { slog.Info(msg, args...) }
func (processLogger) Warn(msg string, args ...any)  { slog.Warn(msg, args...) }
func (processLogger) Error(msg string, args ...any) { slog.Error(msg, args...) }
