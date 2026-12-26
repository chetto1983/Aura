package main

import (
	"context"

	"github.com/chetto1983/aura/internal/arcadedb"
	"github.com/chetto1983/aura/internal/conversations"
)

// emptyProjectionSource and emptyProjectionSink are the boot tests' projection doubles: the
// source holds no turn and the sink accepts every write. They live in their own file because
// chat_boot_test.go is near the 600-LOC cap, and they are fixtures rather than tests.
type emptyProjectionSource struct{}

func (emptyProjectionSource) ListProjectionTurns(
	context.Context,
	string,
	conversations.ProjectionCursor,
	int,
) ([]conversations.ProjectionTurn, conversations.ProjectionCursor, error) {
	return nil, conversations.ProjectionCursor{}, nil
}

func (emptyProjectionSource) ListConversationProjectionTurns(
	context.Context,
	string, string,
	int, int,
) ([]conversations.ProjectionTurn, conversations.ProjectionCursor, error) {
	return nil, conversations.ProjectionCursor{}, nil
}

func (emptyProjectionSource) ListProjectionHeads(context.Context, string) (map[string]int, error) {
	return nil, nil
}

type emptyProjectionSink struct{}

func (emptyProjectionSink) ApplyConversationProjection(context.Context, arcadedb.ConversationProjection) error {
	return nil
}
func (emptyProjectionSink) DeleteConversationProjection(context.Context, string, string) error {
	return nil
}
func (emptyProjectionSink) DeleteIdentityConversationProjections(context.Context, string) error {
	return nil
}
func (emptyProjectionSink) PruneConversationProjections(context.Context, string, []string) error {
	return nil
}

// ProjectedThroughSeq answers 0, and 0 is the only honest answer here: this double holds
// no conversation, so the context ladder must claim nothing is recoverable from it.
func (emptyProjectionSink) ProjectedThroughSeq(context.Context, string, string) (int, error) {
	return 0, nil
}
