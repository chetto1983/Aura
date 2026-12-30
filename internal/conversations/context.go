package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/redact"
	"github.com/pkoukk/tiktoken-go"
)

// l2MinOutputReservation is the floor for the output reservation (SPEC Req#10:
// max(MaxOutputTokens, 20000)).
const l2MinOutputReservation = 20000

// l2WarnRatio is the fraction of the hard cap at which L2 logs a WARN.
const l2WarnRatio = 0.75

const (
	defaultHistoryPageTurns = 50
	minHistoryPageTurns     = 4
	maxHistoryPageTurns     = 1000
)

// alwaysBlockSeq is the synthetic seq the messages[1] always-block turn carries when
// the ladder injects it (D-07). seq=1 is the system L0 turn; the always-block sits at
// seq=2 (messages[1]) and is protected by L1/L2.5 exactly like the system L0 turn
// (Pitfall 3). It is NEVER a persisted seq — the always-block is rebuilt per turn from
// current loader state, so a skill add/remove changes messages[1] while messages[0]
// stays byte-identical (CAP-04).
const alwaysBlockSeq = 2

// alwaysBlockMarker tags the synthetic always-block turn in its ToolCallID field — a
// field a real persisted user turn NEVER populates. isAlwaysBlock keys off this
// marker (not seq+role alone, which a real persisted user turn at seq=2 would
// collide with), so the ladder protects ONLY the injected block.
const alwaysBlockMarker = "__aura_always_block__"

var readToolOutputCallIDRe = regexp.MustCompile(`read_tool_output\(tool_call_id=("(?:\\.|[^"\\])*")`)

// spillFooterMarker is the prefix tools.NewResult writes when it spills a large
// output to a sidecar. Its presence (or a ContentSidecarPath) means the full bytes
// are retrievable via read_tool_output — the only case where L1 may rewrite a tool
// turn to a pointer (M-01).
const spillFooterMarker = "[output truncated:"

// retainedFooterMarker is the sibling of spillFooterMarker for a result that fit under the
// preview cap but was still written to disk (tools.retainedFooterMarker). It exists so the
// ladder can evict a large-but-untruncated result: before it, evictability accidentally
// meant "was truncated", and a 27.5 KB result under a 30 KB cap was permanent.
const retainedFooterMarker = "[full output also retained:"

// toolSearchName mirrors agent.searchTool. It is duplicated rather than imported because
// internal/agent depends on this package, not the other way round.
const toolSearchName = "tool_search"

// ErrContextWindowExceeded is returned by ApplyContextLadder when the history is
// still over the L2 hard cap after L1 (and L2.5 cannot reduce it — e.g. only the
// system turn remains). It is a normal-flow error the REPL surfaces (suggesting
// `aura chat new`), NEVER the iter.Seq2 error slot.
var ErrContextWindowExceeded = errors.New("conversation context exceeds the model window; start a new chat with `aura chat new`")

// LoadManagedHistory loads the path that ends at leafSeq (leaf -> root via parent_seq,
// returned root -> leaf) in HistoryHardCapTurns-sized pages and applies the L1/L2/L2.5
// ladder: the entry point the Runner calls (D-A2-06). The configured turn count bounds each
// query, never recall: paging continues to the exact durable watermark or the root. A
// leafSeq <= 0 means the turn written last (LatestTurnSeq), which on a conversation that
// never forked is the whole linear history.
//
// It loads a path, never the whole table: until 2026-10-27 a run read every turn in seq
// order, so after an edit the model was sent both the old branch and the new one,
// interleaved. The protected head (system seq=1 + the always-block) is rebuilt by the
// ladder whatever the path, so messages[0] stays byte-identical across branches (the
// CAP-04 cache invariant).
func (s *Store) LoadManagedHistory(ctx context.Context, conversationID string, leafSeq int, cfg ContextConfig) ([]llm.Message, error) {
	loaded, err := s.loadManagedPath(ctx, conversationID, leafSeq, &cfg)
	if err != nil {
		return nil, err
	}
	cfg.compactionCache = loaded.cache
	if cfg.Unloaded != nil {
		cfg.Unloaded.After = loaded.clearedSeq
	}
	return s.managedFromTurns(ctx, conversationID, loaded.turns, cfg)
}

// loadManagedPath resolves the leaf, files cfg under that leaf's branch and loads the path.
// The branch is the one the durable summary is keyed on: the leaf's branch id is the path's
// identity and stays the same while the path grows, because every turn appended to it
// inherits it, so the watermark keeps advancing on one row instead of colliding with a
// sibling's.
//
// A leaf that names no turn keeps the canonical key, and the walk below refuses it. Any
// other failure to read the branch fails the load. Until #195 it fell back to the canonical
// row, so a transient read error let a fork reuse the canonical summary, or file its own
// summary there.
func (s *Store) loadManagedPath(ctx context.Context, conversationID string, leafSeq int, cfg *ContextConfig) (managedHistoryLoad, error) {
	if leafSeq <= 0 {
		latest, err := s.LatestTurnSeq(ctx, conversationID)
		if err != nil {
			return managedHistoryLoad{}, err
		}
		leafSeq = latest
	}
	branchID, err := s.branchOfTurn(ctx, conversationID, leafSeq)
	if err != nil && !errors.Is(err, ErrTurnNotFound) {
		return managedHistoryLoad{}, err
	}
	cfg.branchID = branchID
	return s.loadManagedBranchTurns(ctx, conversationID, cfg.branchID, leafSeq,
		normalizeHistoryPageSize(cfg.HistoryHardCapTurns), cfg.ToolEvictAfterTurns)
}

func normalizeHistoryPageSize(value int) int {
	if value < minHistoryPageTurns || value > maxHistoryPageTurns {
		return defaultHistoryPageTurns
	}
	return value
}

// managedFromTurns applies the deterministic L1/L2/L2.5 ladder to an already-loaded
// turn list. It uses the Store as the rot emitter.
func (s *Store) managedFromTurns(ctx context.Context, conversationID string, turns []Turn, cfg ContextConfig) ([]llm.Message, error) {
	enc, err := encoder()
	if err != nil {
		return nil, fmt.Errorf("load managed history %s: tiktoken encoder: %w", conversationID, err)
	}
	if cfg.compactionCache == nil {
		cfg.compactionCache = s
	}
	return applyContextLadder(ctx, conversationID, turns, cfg, enc, s)
}

// applyContextLadder renders what the ladder leaves of turns as the messages the model reads.
func applyContextLadder(
	ctx context.Context,
	conversationID string,
	turns []Turn,
	cfg ContextConfig,
	enc *tiktoken.Tiktoken,
	emit rotEmitter,
) ([]llm.Message, error) {
	kept, tail, err := climbContextLadder(ctx, conversationID, turns, cfg, enc, emit)
	if err != nil {
		return nil, err
	}
	if cfg.Unloaded != nil {
		cfg.Unloaded.Before = firstLoadedSeq(kept)
	}
	return injectTransientContext(toMessages(repairManagedTurns(kept, cfg.OpenToolCalls)), tail), nil
}

// climbContextLadder runs the deterministic ladder in SC-1 order: L1 tool-clearing
// → L2 budget gate → L2.5 oldest-pair drop. It is a pure function of (turns, cfg,
// encoder) except for the L2.5 rot-event write through emit. No LLM call is made.
// It returns the turns to send and the transient context there is room for.
func climbContextLadder(
	ctx context.Context,
	conversationID string,
	turns []Turn,
	cfg ContextConfig,
	enc *tiktoken.Tiktoken,
	emit rotEmitter,
) ([]Turn, *TransientContext, error) {
	l1 := prepareTurns(turns, cfg)

	// L2.3: a compaction this branch already has stays in force, whether or not the budget
	// asks for one. It costs one primary-key read and no model call, and it is what an
	// operator's `/compact` acts through — see applyStoredCompaction for why a summary is a
	// state of the branch rather than a cache of a computation.
	if compacted, ok := applyStoredCompaction(ctx, cfg.compactionCache, conversationID, cfg.branchID, l1); ok {
		l1 = compacted
	}

	hardCap := cfg.hardCap()
	tail, tailTokens := usableTransientContext(cfg.TransientContext, enc, hardCap)
	ordinaryCap := hardCap
	if tail != nil {
		ordinaryCap -= tailTokens
	}
	tokensAfterL1 := totalTokens(enc, l1)
	totalAfterL1 := tokensAfterL1 + tailTokens

	// L2: budget gate. Over the warn cap (0.75×hard) → audit WARN; over the hard cap
	// → fall through to L2.5. If under the hard cap, we are done after L1 (SC-1:
	// zero rot rows). hardCap == 0 is now reached ONLY by a degenerate ContextWindow
	// <= 0 (M-03 floors every positive small window to ContextWindow/2 so it takes
	// the normal budget path); that misconfig has no usable budget, so the gate
	// returns the L1 history rather than erroring.
	if hardCap > 0 && totalAfterL1 > int(float64(hardCap)*l2WarnRatio) && totalAfterL1 <= hardCap {
		slog.Warn("conversation context over the L2 warn cap",
			"conversation_id", conversationID, "tokens", totalAfterL1, "hard_cap", hardCap)
	}
	if hardCap == 0 || tokensAfterL1 <= ordinaryCap {
		// EARLY compaction (operator decision, 2026-08-16): condense at half the model
		// window rather than waiting for the hard cap. Half a window of verbatim history
		// is the point where a long conversation stops being cheap -- the request is
		// already tens of thousands of tokens, and the hard cap is close enough that the
		// first compaction there arrives under time pressure, with the whole history to
		// read in one call.
		//
		// It is affordable only because the summary is durable: the watermark advances
		// when a round ages out, so the summarizer runs then and not on every turn, and
		// the compacted prefix stays byte-identical in between (which is what keeps the
		// provider cache alive -- 90% of input tokens on a real 128-turn conversation).
		//
		// Failure here is free: nothing is over budget yet, so a summarizer error simply
		// returns the L1 history and the next turn tries again.
		if trigger := cfg.earlyCompactionTokens(); trigger > 0 && tokensAfterL1 > trigger {
			if compacted, outcome := tryCompact(ctx, cfg.Summarizer, cfg.compactionCache,
				conversationID, cfg.branchID, enc, l1, ordinaryCap); outcome == compactionSucceeded {
				slog.Info("conversation context compacted early",
					"conversation_id", redact.Line(conversationID),
					"trigger_tokens", trigger,
					"tokens_before", totalAfterL1,
					"tokens_after", totalTokens(enc, compacted)+tailTokens)
				return compacted, tail, nil
			}
		}
		return l1, tail, nil
	}

	// L2.4: LLM compaction. Summarize the historical rounds into one synthetic turn,
	// keeping the protected head and the active user-led round verbatim, so old context
	// is condensed rather than lost. It runs BEFORE the deterministic L2.5 drop. On any
	// summarizer error, empty result, or a summary that still overflows, tryCompact
	// reports failure and we fall through to L2.5 (the zero-LLM fail-safe).
	compacted, compaction := tryCompact(ctx, cfg.Summarizer, cfg.compactionCache,
		conversationID, cfg.branchID, enc, l1, ordinaryCap)
	if compaction == compactionSucceeded {
		slog.Info("conversation context compacted",
			"conversation_id", redact.Line(conversationID),
			"tokens_before", totalAfterL1,
			"tokens_after", totalTokens(enc, compacted)+tailTokens)
		return compacted, tail, nil
	}

	// L2.5: drop oldest user/assistant PAIRs (preserve system L0 + keep an even
	// non-system length) until under the hard cap, writing ONE rot-event row.
	reduced, pairsDropped := dropOldestPairs(enc, l1, ordinaryCap)
	tokensAfter := totalTokens(enc, reduced)
	if tail != nil && (pairsDropped == 0 || tokensAfter > ordinaryCap) {
		tail = nil
		tailTokens = 0
		ordinaryCap = hardCap
		if tokensAfterL1 <= ordinaryCap {
			return l1, nil, nil
		}
		reduced, pairsDropped = dropOldestPairs(enc, l1, ordinaryCap)
		tokensAfter = totalTokens(enc, reduced)
	}
	if pairsDropped == 0 || tokensAfter > ordinaryCap {
		// L2.5 could not bring it under (only the system turn / a single oversized
		// turn remains) → the explicit window-exceeded error (suggest `aura chat new`).
		return nil, nil, fmt.Errorf("%w (%d tokens, cap %d)", ErrContextWindowExceeded, tokensAfter+tailTokens, hardCap)
	}
	action := rotActionHardDropPairs
	if compaction == compactionFailed {
		action = rotActionCompactionFailedHardDrop
	}
	if err := emit.insertContextRotEvent(ctx, conversationID, action, pairsDropped, totalAfterL1, tokensAfter+tailTokens); err != nil {
		return nil, nil, err
	}
	// What was dropped is not necessarily gone: the projection copies prose into the
	// memory graph, so a drop that stays under the watermark leaves a pointer instead of
	// a silence. See context_offload.go for why the claim is bounded.
	reduced = withOffloadPointer(conversationID, l1, reduced, cfg.ProjectedThroughSeq)
	return reduced, tail, nil
}

// prepareTurns is everything both the ladder and an operator-requested compaction do to a
// raw turn list before anything decides what to keep. It is shared so the summary a
// `/compact` writes describes the same history the next turn will replay: two copies of this
// sequence is how the two come to disagree about what a turn even is.
//
//   - An assistant turn with nothing in it (a retry's branch anchor) is left out first, so it
//     sits between nothing the passes below compare.
//   - A message the person sent twice because the first run answered nothing is ONE message.
//     Collapsed first so every count below — the budget, the summary, the L2.5 drop — works
//     on the history as it happened rather than on the repetition.
//   - What the repeat pass does NOT cover: a question that got no answer and was then
//     followed by a different one. It runs second so a repeat is one unanswered question,
//     not two.
//   - The messages[1] always-block (D-07) is injected as a PROTECTED turn right after the
//     system L0 turn, so it is counted toward the budget and protected by L1/L2.5 exactly
//     like the system turn (Pitfall 3). An empty block is a no-op.
//   - L1 microcompact: old role='tool' turns become a read_tool_output pointer.
func prepareTurns(turns []Turn, cfg ContextConfig) []Turn {
	turns = dropEmptyAssistantTurns(turns)
	turns = dropRepeatedUserTurns(turns)
	turns = markUnansweredUserTurns(turns)
	turns = injectAlwaysBlock(turns, cfg.AlwaysBlock)
	return applyL1(turns, cfg.ToolEvictAfterTurns)
}

// injectAlwaysBlock inserts the messages[1] always-block as a protected user-role
// turn (seq=alwaysBlockSeq) immediately after a leading system L0 turn (or at the
// head when no system turn is present — the agent prepends its own system message,
// so the ladder's history may or may not carry a persisted seq=1). An empty block is
// a no-op. The injected turn is a COPY-friendly synthetic Turn (no sidecar, no
// tool-call payload); it is identified later by isAlwaysBlock so L1/L2.5 never touch
// it.
func injectAlwaysBlock(turns []Turn, block string) []Turn {
	if block == "" {
		return turns
	}
	always := Turn{Seq: alwaysBlockSeq, Role: llm.RoleUser, Content: block, ToolCallID: alwaysBlockMarker}
	start := 0
	if len(turns) > 0 && turns[0].Seq == 1 && turns[0].Role == llm.RoleSystem {
		start = 1
	}
	out := make([]Turn, 0, len(turns)+1)
	out = append(out, turns[:start]...)
	out = append(out, always)
	out = append(out, turns[start:]...)
	return out
}

// isAlwaysBlock reports whether t is the injected messages[1] always-block turn (the
// synthetic seq=2 user-role marker). The ladder protects it like the system L0 turn
// (Pitfall 3 / D-07 flagged constraint): neither L1 rewrite nor L2.5 pair-drop may
// touch it.
func isAlwaysBlock(t Turn) bool {
	return t.ToolCallID == alwaysBlockMarker && t.Role == llm.RoleUser
}

// applyL1 rewrites the content of role='tool' turns older than evictAfter turns
// (by turn distance from the newest) to a read_tool_output(<tool_call_id>) pointer.
// seq=1 (the system turn) is NEVER touched (Pitfall 1, KV-cache poisoning). A
// non-positive evictAfter disables L1. The returned slice is a copy — the input is
// not mutated (byte-identity of LoadHistory must hold).
func applyL1(turns []Turn, evictAfter int) []Turn {
	out := make([]Turn, len(turns))
	copy(out, turns)
	if evictAfter <= 0 || len(out) == 0 {
		return out
	}
	maxSeq := out[len(out)-1].Seq
	threshold := maxSeq - evictAfter
	protected := toolSearchResultIDs(out)
	toolNames := toolNamesByCallID(out)
	for i := range out {
		t := &out[i]
		if t.Seq == 1 || t.Role != llm.RoleTool {
			continue // never the system turn; only tool turns
		}
		if _, isSearch := protected[t.ToolCallID]; isSearch {
			// A tool_search result is not an ordinary tool output: it is where the schema
			// of a loaded deferred tool LIVES. Evicting it to a pointer takes away the
			// arguments the model needs to call that tool — and the pointer it gets back
			// says to page it via read_tool_output, which is itself a tool call. Cheaper
			// and honest to keep it: these results are small (one spec) and few.
			continue
		}
		if t.Seq < threshold && isSidecarBacked(*t) {
			// Preserve the spill-id pointer minted by tools.NewResult; old rows that
			// predate opaque sidecar ids fall back to the provider ToolCallID.
			t.Content = describeEvictedResult(
				evictedResultToolName(*t, toolNames),
				len(t.Content),
				readToolOutputSpillID(t.Content, t.ToolCallID))
			t.ContentSidecarPath = "" // already inlined as a pointer
		}
	}
	return out
}

// toolSearchResultIDs returns the tool_call ids of tool_search calls, so L1 can exempt the
// RoleTool turns carrying them. It anchors on the call, not the result TEXT, which would let
// any tool buy an exemption by echoing a spec block.
//
// It pairs by id over the whole history, not positionally like tools.ResultCalls (the
// pairing agent.deriveActivated/deriveEverLoaded use). On a route that reuses call ids, a
// later ordinary result under a tool_search id is exempt too: an over-protection that
// costs tokens, never a schema. A dispatch-gate refusal, which also loads a tool, is not
// exempt. It stays inline below DefaultTurnCapBytes (64 KiB) and so is never sidecar-backed.
// A larger one can be evicted, and its grant then decays with its text: the gate refuses
// once more and re-sends the schema.
func toolSearchResultIDs(turns []Turn) map[string]struct{} {
	ids := make(map[string]struct{})
	for _, t := range turns {
		if len(t.ToolCalls) == 0 {
			continue
		}
		var calls []struct {
			ID       string `json:"id"`
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		}
		if err := json.Unmarshal(t.ToolCalls, &calls); err != nil {
			continue
		}
		for _, c := range calls {
			if c.Function.Name == toolSearchName {
				ids[c.ID] = struct{}{}
			}
		}
	}
	return ids
}

// isSidecarBacked reports whether a RoleTool turn's full content is retrievable via
// read_tool_output — either an explicit ContentSidecarPath or an inline spill footer
// (M-01). Only such turns may be evicted to a pointer; a non-spilled turn (an
// ask_user answer, a small result) has nowhere to page back from, so rewriting it
// would create a dead pointer that silently destroys the content.
func isSidecarBacked(t Turn) bool {
	if t.ContentSidecarPath != "" {
		return true
	}
	unescaped := html.UnescapeString(t.Content)
	return strings.Contains(unescaped, spillFooterMarker) ||
		strings.Contains(unescaped, retainedFooterMarker)
}

func readToolOutputSpillID(content, fallback string) string {
	unescaped := html.UnescapeString(content)
	footerAt := strings.LastIndex(unescaped, spillFooterMarker)
	if footerAt < 0 {
		footerAt = strings.LastIndex(unescaped, retainedFooterMarker)
	}
	if footerAt < 0 {
		return fallback
	}
	matches := readToolOutputCallIDRe.FindAllStringSubmatch(unescaped[footerAt:], -1)
	for _, v := range slices.Backward(matches) {
		if len(v) != 2 {
			continue
		}
		id, err := strconv.Unquote(v[1])
		if err == nil && id != "" {
			return id
		}
	}
	return fallback
}

// splitHeadHistoryActive partitions turns into the protected head (system L0 +
// always-block), the historical rounds, and the active user-led round that is never
// dropped. The returned slices are sub-slices of turns (read-only for callers that do
// not mutate elements); dropOldestPairs copies history before reslicing it. It is
// shared by dropOldestPairs (L2.5) and tryCompact (L2.4) so the head/active boundary
// is defined in one place.
func splitHeadHistoryActive(turns []Turn) (head, history, active []Turn) {
	start := 0
	if len(turns) > 0 && turns[0].Seq == 1 && turns[0].Role == llm.RoleSystem {
		start = 1
	}
	if len(turns) > start && isAlwaysBlock(turns[start]) {
		start++
	}
	head = turns[:start]
	body := turns[start:]

	// Read-only scan, so ranging over the yielded copy is safe here — unlike a loop that
	// assigns into the element, where slices.Backward's copy would swallow the write.
	activeAt := 0
	for i, turn := range slices.Backward(body) {
		if turn.Role == llm.RoleUser {
			activeAt = i
			break
		}
	}
	return head, body[:activeAt], body[activeAt:]
}

// dropOldestPairs removes complete historical rounds after the protected head
// while preserving the final user-led active round byte-for-byte. The historical
// name/signature stays because rot-event accounting consumes its count.
//
// The total is counted once and each dropped round subtracted from it. Recounting what was
// left after every drop made the drop quadratic in the history: measured 2026-10-27, 800
// turns against a 128k window took 39 s and allocated 12 GB per turn.
func dropOldestPairs(enc *tiktoken.Tiktoken, turns []Turn, hardCap int) ([]Turn, int) {
	head, historyView, active := splitHeadHistoryActive(turns)
	history := append([]Turn(nil), historyView...)

	pairsDropped := 0
	total := totalTokens(enc, turns)
	for len(history) > 0 && total > hardCap {
		rest, dropped := dropOldestRound(history)
		if !dropped {
			break
		}
		total -= totalTokens(enc, history[:len(history)-len(rest)])
		history = rest
		pairsDropped++
	}
	for len(history) > 0 && history[0].Role == llm.RoleTool {
		history = history[1:]
		if pairsDropped == 0 {
			pairsDropped = 1
		}
	}
	reduced := make([]Turn, 0, len(head)+len(history)+len(active))
	reduced = append(reduced, head...)
	reduced = append(reduced, history...)
	reduced = append(reduced, active...)
	return reduced, pairsDropped
}

func dropOldestRound(body []Turn) ([]Turn, bool) {
	if len(body) == 0 {
		return body, false
	}
	for i := 1; i < len(body); i++ {
		if body[i].Role == llm.RoleUser {
			return body[i:], true
		}
	}
	return body[:0], true
}

// totalTokens sums the cl100k_base token estimate over the turns' content +
// tool-call payloads.
func totalTokens(enc *tiktoken.Tiktoken, turns []Turn) int {
	total := 0
	for _, t := range turns {
		total += countTokens(enc, t.Content)
		total += countTokens(enc, string(t.ToolCalls))
		total += countTokens(enc, t.ToolCallID)
	}
	return total
}

// toMessages projects the (post-ladder) turns onto loop messages.
func toMessages(turns []Turn) []llm.Message {
	out := make([]llm.Message, 0, len(turns))
	for _, t := range turns {
		out = append(out, turnMessage(t))
	}
	return out
}

// turnMessage is one turn as the model reads it. A malformed tool_calls jsonb would have
// failed earlier in LoadHistory; here it is best-effort (a decode error drops the tool_calls
// rather than failing the whole load).
func turnMessage(t Turn) llm.Message {
	// The synthetic always-block and compaction-summary turns carry an internal marker in
	// ToolCallID for bookkeeping (isAlwaysBlock / isCompaction); strip it so the wire message
	// is a clean user-role message (a user message must not carry a tool_call_id).
	if isAlwaysBlock(t) || isCompaction(t) {
		return llm.Message{Role: llm.RoleUser, Content: modelContent(t)}
	}
	msg, err := turnToMessage(t)
	if err != nil {
		msg = llm.Message{Role: t.Role, ToolCallID: t.ToolCallID}
	}
	msg.Content = modelContent(t)
	return msg
}
