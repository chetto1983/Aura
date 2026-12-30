package arcadedb

import (
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/activesources"
)

// Recall excludes the conversation the agent is currently in, so these helpers decide what
// the model is allowed to be reminded of mid-turn. The live tier reported the whole file
// uncovered on 2026-09-02: every refusal below had never run.

func leftOut(conversationIDs ...string) []RecallExclusion {
	exclusions := make([]RecallExclusion, len(conversationIDs))
	for index, id := range conversationIDs {
		exclusions[index].ConversationID = id
	}
	return exclusions
}

func TestCanonicalRecallExclusionsRefusesUnusableInput(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		values []RecallExclusion
		reason string
	}{
		"more conversations than the cap": {
			make([]RecallExclusion, recallExclusionMaxIDs+1),
			"exceed",
		},
		"empty id":        {leftOut(""), "invalid"},
		"untrimmed id":    {leftOut(" conversation-a"), "invalid"},
		"record id in id": {leftOut("#12:34"), "invalid"},
		"duplicated id":   {leftOut("conversation-a", "conversation-a"), "duplicated"},
		"duplicate after sort": {
			leftOut("conversation-b", "conversation-a", "conversation-b"),
			"duplicated",
		},
	}

	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := canonicalRecallExclusions(testCase.values)
			if err == nil {
				t.Fatalf("canonicalRecallExclusions accepted %s: %v", name, got)
			}
			if !strings.Contains(err.Error(), testCase.reason) {
				t.Fatalf("error does not name the refusal: %v", err)
			}
		})
	}
}

func TestCanonicalRecallExclusionsSortsWithoutTouchingTheCaller(t *testing.T) {
	t.Parallel()
	values := leftOut("conversation-c", "conversation-a", "conversation-b")
	got, err := canonicalRecallExclusions(values)
	if err != nil {
		t.Fatalf("canonicalRecallExclusions: %v", err)
	}
	want := leftOut("conversation-a", "conversation-b", "conversation-c")
	if !slices.Equal(got, want) {
		t.Fatalf("exclusions = %v, want %v", got, want)
	}
	if values[0].ConversationID != "conversation-c" {
		t.Fatalf("the caller's slice was sorted in place: %v", values)
	}
	if empty, err := canonicalRecallExclusions(nil); err != nil || len(empty) != 0 {
		t.Fatalf("canonicalRecallExclusions(nil) = %v, %v; want an empty set", empty, err)
	}
}

func TestApplyRecallExclusionsBindsOneParameterPerConversation(t *testing.T) {
	t.Parallel()
	params := map[string]any{}
	statement := applyRecallExclusions(
		"SELECT FROM Fact WHERE identity_id = :identity_id"+recallExclusionMarker,
		params,
		leftOut("conversation-a", "conversation-b"),
	)
	if strings.Contains(statement, recallExclusionMarker) {
		t.Fatalf("the marker survived into the statement: %s", statement)
	}
	// The ids are bound, never interpolated: a conversation id is model-supplied.
	for name, want := range map[string]any{
		"excluded_conversation_id_0": "conversation-a",
		"excluded_conversation_id_1": "conversation-b",
	} {
		if params[name] != want {
			t.Fatalf("param %s = %v, want %v", name, params[name], want)
		}
		if !strings.Contains(statement, "conversation_id <> :"+name) {
			t.Fatalf("statement does not bind %s: %s", name, statement)
		}
	}
	if strings.Contains(statement, "conversation-a") {
		t.Fatalf("a conversation id was interpolated into the statement: %s", statement)
	}

	params = map[string]any{}
	statement = applyRecallExclusions("SELECT 1"+recallExclusionMarker, params, []RecallExclusion{
		{ConversationID: "conversation-a"},
		{ConversationID: "conversation-b", Readable: activesources.Readable{After: 3, Before: 9}},
	})
	if want := "SELECT 1 AND conversation_id <> :excluded_conversation_id_0" +
		" AND NOT (conversation_id = :excluded_conversation_id_1" +
		" AND (turn_seq <= :readable_after_1 OR turn_seq >= :readable_before_1))"; statement != want {
		t.Fatalf("statement = %q, want %q", statement, want)
	}
	if len(params) != 4 || params["excluded_conversation_id_1"] != "conversation-b" ||
		params["readable_after_1"] != 3 || params["readable_before_1"] != 9 {
		t.Fatalf("params = %v, want the readable stretch bound", params)
	}

	empty := map[string]any{}
	if got := applyRecallExclusions("SELECT 1"+recallExclusionMarker, empty, nil); got != "SELECT 1" {
		t.Fatalf("an empty exclusion set left a clause behind: %q", got)
	}
	if len(empty) != 0 {
		t.Fatalf("an empty exclusion set bound parameters: %v", empty)
	}
}

func TestRecallExclusionMembershipAndAbstention(t *testing.T) {
	t.Parallel()
	ids := leftOut("conversation-a", "conversation-b")
	if !recallConversationExcluded(ids, "conversation-b") {
		t.Fatal("an excluded conversation was not reported as excluded")
	}
	if recallConversationExcluded(ids, "conversation-z") {
		t.Fatal("an unrelated conversation was reported as excluded")
	}

	stretch := []RecallExclusion{{ConversationID: "conversation-a", Readable: activesources.Readable{After: 3, Before: 9}}}
	if recallConversationExcluded(stretch, "conversation-a") {
		t.Fatal("a conversation with readable turns was reported as left out whole")
	}
	for seq, excluded := range map[int]bool{3: true, 4: false, 8: false, 9: true} {
		if got := recallTurnExcluded(stretch, "conversation-a", seq); got != excluded {
			t.Fatalf("turn %d excluded = %v, want %v", seq, got, excluded)
		}
	}

	result := activeConversationExcludedRecallResult()
	if !result.Abstained || result.Reason != "active_conversation_excluded" {
		t.Fatalf("excluded recall did not abstain explicitly: %+v", result)
	}
	if result.Evidence == nil || len(result.Evidence) != 0 {
		t.Fatalf("abstention carried evidence: %+v", result.Evidence)
	}
	if result.Retrieval.Path != retrievalPathGraph {
		t.Fatalf("abstention did not name its retrieval path: %q", result.Retrieval.Path)
	}
}
