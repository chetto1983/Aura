package openai_compat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/reasoningtrace"
	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/packages/respjson"
	"github.com/openai/openai-go/v3/packages/ssestream"
)

// consumeSDKStream forwards text and reasoning deltas as they arrive and the tool calls, the
// finish reason and the usage once the stream ends cleanly. It returns the error that ends
// the stream short of its finish reason, which llm.Pipe sends last.
func consumeSDKStream(ctx context.Context, stream *ssestream.Stream[openai.ChatCompletionChunk], idle *idleRequestControl, emit func(llm.Chunk) error) error {
	var accumulator openai.ChatCompletionAccumulator
	var usage *llm.Usage
	finishReason, provider := "", ""
	for stream.Next() {
		chunk := stream.Current()
		if !accumulator.AddChunk(chunk) {
			return errors.New("openai_compat: rejected invalid stream chunk")
		}
		for choiceIndex := range chunk.Choices {
			choice := &chunk.Choices[choiceIndex]
			if choice.Delta.Content != "" {
				if err := emit(llm.Chunk{Text: choice.Delta.Content}); err != nil {
					return err
				}
			}
			if reasoning := sdkReasoningDelta(choice.Delta); reasoning != "" {
				if err := emit(llm.Chunk{Reasoning: reasoning}); err != nil {
					return err
				}
			}
			if choice.FinishReason != "" {
				finishReason = choice.FinishReason
			}
		}
		if named := extraString(chunk.JSON.ExtraFields, "provider"); named != "" {
			provider = named
		}
		if chunk.JSON.Usage.Valid() {
			value := sdkUsage(chunk.Usage)
			usage = &value
		}
	}
	if usage != nil {
		usage.ResponseID, usage.Provider = accumulator.ID, provider
	}
	// The idle watchdog cancels only the stream's own context, so it is asked first; a
	// caller's context that is done ended the stream whatever the body reports.
	if idle.firedIdle() {
		return ErrStreamIdleTimeout
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := stream.Err(); err != nil {
		return adaptStreamError(err)
	}
	if len(accumulator.Choices) > 0 {
		for _, call := range accumulator.Choices[0].Message.ToolCalls {
			var translated llm.ToolCall
			translated.ID = call.ID
			translated.Type = call.Type
			translated.Function.Name = call.Function.Name
			translated.Function.Arguments = call.Function.Arguments
			if translated.Type == "" {
				translated.Type = "function"
			}
			if err := emit(llm.Chunk{ToolCall: &translated}); err != nil {
				return err
			}
		}
	}
	if finishReason != "" {
		if err := emit(llm.Chunk{FinishReason: finishReason}); err != nil {
			return err
		}
	}
	// A stream with no finish reason still bills its usage before its error. Once the finish
	// reason is out, a context that ends costs only the usage chunk.
	if usage != nil {
		if err := emit(llm.Chunk{Usage: usage}); err != nil && finishReason == "" {
			return err
		}
	}
	reasoningtrace.Record("openai_compat_stream_done", map[string]any{
		"finish_reason": finishReason,
		"has_usage":     usage != nil,
	})
	if finishReason == "" {
		return errStreamMissingFinishReason
	}
	return nil
}

func sdkReasoningDelta(delta openai.ChatCompletionChunkChoiceDelta) string {
	for _, key := range []string{"reasoning", "reasoning_content"} {
		if value := extraString(delta.JSON.ExtraFields, key); value != "" {
			return value
		}
	}
	return ""
}

// extraString reads a string field the SDK's schema does not declare; empty when absent,
// null or not a string.
func extraString(fields map[string]respjson.Field, key string) string {
	field, ok := fields[key]
	if !ok || field.Raw() == "" || field.Raw() == "null" {
		return ""
	}
	var value string
	if json.Unmarshal([]byte(field.Raw()), &value) != nil {
		return ""
	}
	return value
}

func sdkUsage(usage openai.CompletionUsage) llm.Usage {
	result := llm.Usage{
		PromptTokens:     int(usage.PromptTokens),
		CompletionTokens: int(usage.CompletionTokens),
		CachedTokens:     int(usage.PromptTokensDetails.CachedTokens),
	}
	if field, ok := usage.JSON.ExtraFields["cost"]; ok && field.Raw() != "" && field.Raw() != "null" {
		var cost float64
		if json.Unmarshal([]byte(field.Raw()), &cost) == nil {
			result.Cost = &cost
		}
	}
	return result
}

func adaptStreamError(err error) error {
	var syntax *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &syntax) || errors.As(err, &typeErr) {
		return fmt.Errorf("openai_compat: malformed SSE chunk: %w", err)
	}
	return err
}
