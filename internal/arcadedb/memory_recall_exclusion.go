package arcadedb

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

const (
	recallExclusionMarker = "/*aura:active-conversation-exclusion*/"
	recallExclusionMaxIDs = 8
)

func canonicalRecallExclusions(values []RecallExclusion) ([]RecallExclusion, error) {
	if len(values) > recallExclusionMaxIDs {
		return nil, fmt.Errorf("arcadedb: memory recall exclusions exceed %d conversations", recallExclusionMaxIDs)
	}
	canonical := slices.Clone(values)
	for _, value := range canonical {
		id := value.ConversationID
		if id == "" || id != strings.TrimSpace(id) || !validRecallCursorID(id) {
			return nil, fmt.Errorf("arcadedb: memory recall exclusion is invalid")
		}
	}
	slices.SortFunc(canonical, func(a, b RecallExclusion) int {
		return cmp.Compare(a.ConversationID, b.ConversationID)
	})
	for index := 1; index < len(canonical); index++ {
		if canonical[index].ConversationID == canonical[index-1].ConversationID {
			return nil, fmt.Errorf("arcadedb: memory recall exclusion is duplicated")
		}
	}
	return canonical, nil
}

// applyRecallExclusions binds the exclusions into the statement. The readable turns are spelled as a
// NOT because the planner runs one branch for each arm of an OR it can flatten: every full-text search
// would be made twice and merged (EXPLAIN on 26.12.1).
func applyRecallExclusions(statement string, params map[string]any, exclusions []RecallExclusion) string {
	var clause strings.Builder
	for index, exclusion := range exclusions {
		name := fmt.Sprintf("excluded_conversation_id_%d", index)
		params[name] = exclusion.ConversationID
		if exclusion.Readable.Empty() {
			clause.WriteString(" AND conversation_id <> :" + name)
			continue
		}
		after, before := fmt.Sprintf("readable_after_%d", index), fmt.Sprintf("readable_before_%d", index)
		params[after], params[before] = exclusion.Readable.After, exclusion.Readable.Before
		fmt.Fprintf(&clause, " AND NOT (conversation_id = :%s AND (turn_seq <= :%s OR turn_seq >= :%s))",
			name, after, before)
	}
	return strings.ReplaceAll(statement, recallExclusionMarker, clause.String())
}

// recallTurnExcluded reports whether the exclusions leave this turn out.
func recallTurnExcluded(exclusions []RecallExclusion, conversationID string, seq int) bool {
	return slices.ContainsFunc(exclusions, func(e RecallExclusion) bool {
		return e.ConversationID == conversationID && !e.Readable.Has(seq)
	})
}

// recallConversationExcluded reports whether nothing of the conversation can be read.
func recallConversationExcluded(exclusions []RecallExclusion, conversationID string) bool {
	return slices.ContainsFunc(exclusions, func(e RecallExclusion) bool {
		return e.ConversationID == conversationID && e.Readable.Empty()
	})
}

func activeConversationExcludedRecallResult() RecallResult {
	return RecallResult{
		Evidence:  make([]RecallEvidence, 0),
		Abstained: true,
		Reason:    "active_conversation_excluded",
		Retrieval: RecallRetrieval{Path: retrievalPathGraph},
	}
}
