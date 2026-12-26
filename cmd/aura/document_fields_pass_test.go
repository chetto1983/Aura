package main

import (
	"context"
	"errors"
	"testing"

	"github.com/chetto1983/aura/internal/docfields"
)

type fixedPass struct {
	result docfields.PassResult
	err    error
	ran    []string
}

func (f *fixedPass) RunPass(_ context.Context, identityID string) (docfields.PassResult, error) {
	f.ran = append(f.ran, identityID)
	return f.result, f.err
}

// A pass counts the documents it read, and one more while the library is completing, so the
// processor keeps the identity warm; its error reaches the processor, which names the identity.
func TestDocumentFieldsPassCountsTheWorkThatKeepsItsIdentityWarm(t *testing.T) {
	for _, tc := range []struct {
		name   string
		result docfields.PassResult
		want   int
	}{
		{"nothing new", docfields.PassResult{}, 0},
		{"documents read", docfields.PassResult{Documents: 2}, 2},
		{"library completing", docfields.PassResult{Completing: true}, 1},
	} {
		runner := &fixedPass{result: tc.result}
		processed, err := documentFieldsPass{identityID: "a", fields: runner}.ProcessOnce(t.Context())
		if err != nil || processed != tc.want || len(runner.ran) != 1 || runner.ran[0] != "a" {
			t.Fatalf("%s: processed %d err %v ran %v, want %d for a", tc.name, processed, err, runner.ran, tc.want)
		}
	}
	down := errors.New("arcadedb down")
	failing := &fixedPass{result: docfields.PassResult{Completing: true}, err: down}
	if processed, err := (documentFieldsPass{identityID: "b", fields: failing}).ProcessOnce(t.Context()); !errors.Is(err, down) || processed != 0 {
		t.Fatalf("processed %d err %v, want 0 and %v: a failing completion waits for the sweep", processed, err, down)
	}
}
