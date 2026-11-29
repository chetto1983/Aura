package anthropic

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/llm/openai_compat"
)

// ErrStreamIncomplete refuses an interrupted answer even when text already arrived. It
// wraps io.ErrUnexpectedEOF because a cut stream is a transport failure the agent retries.
var ErrStreamIncomplete = fmt.Errorf("anthropic: stream ended before message_stop: %w", io.ErrUnexpectedEOF)

// consume forwards text and thinking deltas as they arrive and everything else once
// message_stop proves the response complete: the tool calls, the provider state, the
// finish reason, then the usage. The SDK's Accumulate assembles the message. It returns
// the error that ends the stream short of its finish reason, which open sends last: the
// channel closes only after a finish reason or an error, because the agent takes a clean
// close with text as a complete answer.
func (c *Client) consume(ctx context.Context, stream *messageStream, firedIdle func() bool, out chan<- llm.Chunk, key string, built builtRequest) error {
	emit := func(chunk llm.Chunk) error {
		select {
		case out <- chunk:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	var message anthropic.BetaMessage
	fail := func(err error) error {
		c.logFailure(ctx, built, &message, err)
		return err
	}
	for stream.Next() {
		event := stream.Current()
		if err := message.Accumulate(event); err != nil {
			return fail(fmt.Errorf("anthropic: %w", err))
		}
		// The SDK's event union fills Delta.Text only from a text_delta and Delta.Thinking
		// only from a thinking_delta (BetaRawContentBlockDeltaUnion), so the field names the
		// event; an empty one forwards nothing.
		var err error
		switch {
		case event.Delta.Text != "":
			err = emit(llm.Chunk{Text: event.Delta.Text})
		case event.Delta.Thinking != "":
			err = emit(llm.Chunk{Reasoning: event.Delta.Thinking})
		case event.Type == "message_stop":
			if err := c.finish(&message, emit, built); err != nil {
				return fail(err)
			}
			return nil
		}
		if err != nil {
			return fail(err)
		}
	}
	return fail(streamEndError(ctx, stream, firedIdle, key))
}

// endWith sends err as the stream's last chunk without waiting on a reader that stopped
// reading. The reader gets the first chance; once ctx is done, the stream goroutine, out's
// only sender, makes room by dropping the oldest unread chunk, which a failed stream's
// reader may not keep anyway. A send that finds the buffer full is followed by a receive
// that frees a slot or finds the reader already did, so the second send always succeeds.
func endWith(ctx context.Context, out chan llm.Chunk, err error) {
	chunk := llm.Chunk{Err: err}
	select {
	case out <- chunk:
		return
	case <-ctx.Done():
	}
	for {
		select {
		case out <- chunk:
			return
		default:
		}
		select {
		case <-out:
		default:
		}
	}
}

// finish emits a complete response. It returns the error that refuses one, or the
// context's when the caller's context ended before the finish reason went out.
func (c *Client) finish(message *anthropic.BetaMessage, emit func(llm.Chunk) error, built builtRequest) error {
	finish, err := finishReason(message.StopReason)
	if err != nil {
		return err
	}
	var calls []llm.ToolCall
	state := make([]anthropic.BetaContentBlockParamUnion, 0, len(message.Content))
	for _, block := range message.Content {
		state = append(state, block.ToParam())
		if block.Type != "tool_use" {
			continue
		}
		call := llm.ToolCall{ID: block.ID, Type: "function"}
		call.Function.Name, call.Function.Arguments = block.Name, string(objectInput(string(block.Input)))
		calls = append(calls, call)
	}
	var encoded json.RawMessage
	if len(calls) > 0 {
		if encoded, err = json.Marshal(state); err != nil {
			return fmt.Errorf("anthropic: encode provider state: %w", err)
		}
	}
	for i := range calls {
		if err := emit(llm.Chunk{ToolCall: &calls[i]}); err != nil {
			return err
		}
	}
	if encoded != nil {
		if err := emit(llm.Chunk{ProviderState: encoded}); err != nil {
			return err
		}
	}
	if err := emit(llm.Chunk{FinishReason: finish}); err != nil {
		return err
	}
	usage := message.Usage
	used := tokens{input: int(usage.InputTokens), read: int(usage.CacheReadInputTokens), write: int(usage.CacheCreationInputTokens), output: int(usage.OutputTokens)}
	cost := callCost(c.cfg.Prices, built.params.Model, used)
	c.logRequest(built, message, used, cost)
	// The finish reason is out, so a context that ends now costs only the usage chunk.
	_ = emit(llm.Chunk{Usage: &llm.Usage{PromptTokens: used.prompt(), CompletionTokens: used.output, CachedTokens: used.read, Cost: cost}})
	return nil
}

// finishReason maps stop_reason onto Aura's finish reasons. pause_turn belongs to server
// tools, which Aura never sends, and compaction to server-side compaction, which it never
// enables: either would leave the turn without an answer to resume.
func finishReason(reason anthropic.BetaStopReason) (string, error) {
	switch reason {
	case anthropic.BetaStopReasonEndTurn, anthropic.BetaStopReasonStopSequence:
		return "stop", nil
	case anthropic.BetaStopReasonToolUse:
		return "tool_calls", nil
	case anthropic.BetaStopReasonMaxTokens, anthropic.BetaStopReasonModelContextWindowExceeded:
		return "length", nil
	case anthropic.BetaStopReasonRefusal:
		return llm.FinishContentFilter, nil
	default:
		return "", fmt.Errorf("anthropic: unsupported stop_reason %q", reason)
	}
}

// streamEndError names why a stream stopped before message_stop. The idle watchdog cancels
// only the stream's own context, so it is asked first. A caller's context that is done
// ended the stream whatever the body reports: over TLS the body can end on a clean EOF
// after the transport's close, and that is not a cut stream to retry.
func streamEndError(ctx context.Context, stream *messageStream, firedIdle func() bool, key string) error {
	if firedIdle() {
		return openai_compat.ErrStreamIdleTimeout
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := stream.Err(); err != nil {
		return providerError(err, key)
	}
	return ErrStreamIncomplete
}
