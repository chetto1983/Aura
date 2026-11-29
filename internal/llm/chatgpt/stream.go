package chatgpt

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/llm/openai_compat"
	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/packages/ssestream"
	"github.com/openai/openai-go/v3/responses"
)

// ErrStreamIncomplete refuses an interrupted answer even when text already arrived.
var ErrStreamIncomplete = errors.New("chatgpt: stream ended without response.completed")

// ResponseError preserves terminal provider codes for plan-limit recovery.
type ResponseError struct {
	Code    string
	Message string
}

func (e *ResponseError) Error() string { return fmt.Sprintf("chatgpt: %s: %s", e.Code, e.Message) }

// consumeStream forwards text and reasoning deltas as they arrive and the tool calls, the
// finish reason and the usage once response.completed proves the answer whole. It returns
// the error that ends the stream short of its finish reason, which llm.Pipe sends last.
func consumeStream(ctx context.Context, stream *ssestream.Stream[responses.ResponseStreamEventUnion], firedIdle func() bool, emit func(llm.Chunk) error, token string) error {
	calls := map[int64]responses.ResponseFunctionToolCall{}
	order := []int64{}
	remember := func(index int64, call responses.ResponseFunctionToolCall) {
		if _, ok := calls[index]; !ok {
			order = append(order, index)
		}
		calls[index] = call
	}
	for stream.Next() {
		event := stream.Current()
		switch event.Type {
		case "response.output_text.delta", "response.refusal.delta":
			if err := emit(llm.Chunk{Text: event.Delta}); err != nil {
				return err
			}
		case "response.reasoning_summary_text.delta":
			if err := emit(llm.Chunk{Reasoning: event.Delta}); err != nil {
				return err
			}
		case "response.output_item.added", "response.output_item.done":
			if event.Item.Type == "function_call" {
				remember(event.OutputIndex, event.Item.AsFunctionCall())
			}
		case "response.function_call_arguments.delta", "response.function_call_arguments.done":
			call, ok := calls[event.OutputIndex]
			if !ok {
				return errArgumentsBeforeCall
			}
			if event.Type == "response.function_call_arguments.done" {
				call.Arguments = event.Arguments
			} else {
				call.Arguments += event.Delta
			}
			calls[event.OutputIndex] = call
		case "response.failed", "response.incomplete", "error":
			return terminalError(event, token)
		case "response.completed":
			for i, item := range event.Response.Output {
				if item.Type == "function_call" {
					remember(int64(i), item.AsFunctionCall())
				}
			}
			return complete(event.Response, order, calls, emit)
		}
	}
	return streamEndError(ctx, stream, firedIdle, token)
}

var errArgumentsBeforeCall = errors.New("chatgpt: tool arguments arrived before the function call")

// complete emits the tool calls in arrival order, the finish reason, then the usage. It
// returns the error that refuses the answer, or the context's when the caller's context
// ended before the finish reason went out.
func complete(response responses.Response, order []int64, calls map[int64]responses.ResponseFunctionToolCall, emit func(llm.Chunk) error) error {
	for _, index := range order {
		call := calls[index]
		if call.CallID == "" || call.Name == "" || (call.Namespace != "" && call.Namespace != toolNamespace) {
			return errors.New("chatgpt: invalid tool call or namespace")
		}
		translated := llm.ToolCall{ID: call.CallID, Type: "function"}
		translated.Function.Name = strings.TrimPrefix(call.Name, toolNamespace+".")
		translated.Function.Arguments = call.Arguments
		if err := emit(llm.Chunk{ToolCall: &translated}); err != nil {
			return err
		}
	}
	finish := "stop"
	if len(order) > 0 {
		finish = "tool_calls"
	}
	if err := emit(llm.Chunk{FinishReason: finish}); err != nil {
		return err
	}
	if response.JSON.Usage.Valid() {
		usage := response.Usage
		// The finish reason is out, so a context that ends now costs only the usage chunk.
		_ = emit(llm.Chunk{Usage: &llm.Usage{PromptTokens: int(usage.InputTokens), CompletionTokens: int(usage.OutputTokens), CachedTokens: int(usage.InputTokensDetails.CachedTokens)}})
	}
	return nil
}

// terminalError is the provider's own account of a stream that ended without an answer.
func terminalError(event responses.ResponseStreamEventUnion, token string) *ResponseError {
	code, message := event.Code, event.Message
	if event.Type == "response.failed" {
		code, message = string(event.Response.Error.Code), event.Response.Error.Message
	}
	if event.Type == "response.incomplete" {
		code, message = "response.incomplete", event.Response.IncompleteDetails.Reason
	}
	return safeResponseError(code, message, token)
}

// streamEndError names why a stream stopped before response.completed. The idle watchdog
// cancels only the stream's own context, so it is asked first; a caller's context that is
// done ended the stream whatever the body reports, a clean EOF over TLS included.
func streamEndError(ctx context.Context, stream *ssestream.Stream[responses.ResponseStreamEventUnion], firedIdle func() bool, token string) error {
	if firedIdle() {
		return openai_compat.ErrStreamIdleTimeout
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := stream.Err(); err != nil {
		return sanitizeError(err, token)
	}
	return ErrStreamIncomplete
}

func safeResponseError(code, message, token string) *ResponseError {
	if code == "" {
		code = "response.failed"
	}
	message = strings.Join(strings.Fields(openai_compat.Scrub(message, token)), " ")
	if len(message) > 512 {
		message = message[:512]
	}
	return &ResponseError{Code: openai_compat.Scrub(code, token), Message: message}
}

func sanitizeError(err error, token string) error {
	if httpErr, ok := errors.AsType[*openai_compat.HTTPError](err); ok {
		copy := *httpErr
		copy.Body = openai_compat.ScrubBody(copy.Body, token)
		copy.RequestID = openai_compat.Scrub(copy.RequestID, token)
		return &copy
	}
	if apiErr, ok := errors.AsType[*openai.Error](err); ok {
		result := &openai_compat.HTTPError{StatusCode: apiErr.StatusCode, Body: openai_compat.ScrubBody(apiErr.RawJSON(), token)}
		if apiErr.Response != nil {
			id := openai_compat.Scrub(apiErr.Response.Header.Get("x-request-id"), token)
			id = strings.Join(strings.Fields(id), " ")
			if len(id) > 128 {
				id = id[:128]
			}
			result.RequestID = id
			if apiErr.StatusCode == http.StatusTooManyRequests {
				if seconds, parseErr := strconv.Atoi(strings.TrimSpace(apiErr.Response.Header.Get("Retry-After"))); parseErr == nil {
					result.RetryAfterSec = max(seconds, 0)
				}
			}
		}
		return result
	}
	return openai_compat.ScrubError(err, token)
}
