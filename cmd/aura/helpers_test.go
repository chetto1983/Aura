package main

import (
	"bytes"
	"os"
	"testing"
)

// captureStdout runs fn with os.Stdout redirected to a pipe and returns whatever
// it wrote. Used to assert on commands that print to stdout and return normally
// (they os.Exit only on error).
func captureStdout(t *testing.T, fn func()) string { return captureFile(t, &os.Stdout, fn) }

// captureStderr is captureStdout for os.Stderr, where commands print their warnings.
func captureStderr(t *testing.T, fn func()) string { return captureFile(t, &os.Stderr, fn) }

func captureFile(t *testing.T, target **os.File, fn func()) string {
	t.Helper()
	orig := *target
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	*target = w
	defer func() { *target = orig }()

	fn()

	_ = w.Close()
	var out bytes.Buffer
	_, _ = out.ReadFrom(r)
	return out.String()
}
