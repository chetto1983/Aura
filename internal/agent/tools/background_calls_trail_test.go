package tools

import (
	"context"
	"strings"
	"testing"
	"time"
)

// tool_poll answers "unknown task_id" for a call that never existed, one already read or gone,
// and one of another conversation. On 2026-12-16 the lab VM's log could not say which, so these
// pin the trail the operator reads instead; the model's message stays the same.

// logLine returns the first log line holding every one of parts, or "".
func logLine(logs string, parts ...string) string {
	for line := range strings.SplitSeq(logs, "\n") {
		found := true
		for _, part := range parts {
			if !strings.Contains(line, part) {
				found = false
				break
			}
		}
		if found {
			return line
		}
	}
	return ""
}

func TestToolPollLogsWhichCheckRefusedTheCall(t *testing.T) {
	logs := captureLockedLogs(t)
	calls := NewBackgroundCalls()
	defer stopCalls(t, calls)
	got := recordCompletions(calls)
	turn, _ := backgroundTurn(t, "id-1", "sess-1")
	tool := newGateTool("slow")
	notice := promote(t, calls, turn, tool)
	close(tool.release)
	awaitCompletion(t, got)

	other, _ := backgroundTurn(t, "id-1", "sess-2")
	if _, err := pollTask(other, calls, notice.TaskID, false); err == nil {
		t.Fatal("another conversation read the call")
	}
	if logLine(logs.String(), "another conversation", notice.TaskID, "call_session=sess-1", "poll_session=sess-2") == "" {
		t.Fatalf("no line names the two conversations:\n%s", logs.String())
	}

	if _, err := pollTask(turn, calls, "never-issued", false); err == nil {
		t.Fatal("a task id nobody issued was read")
	}
	if logLine(logs.String(), "no background call", "never-issued", "session_id=sess-1") == "" {
		t.Fatalf("no line names the missing task id:\n%s", logs.String())
	}
}

func TestBackgroundCallsLogWhyEachCallLeftTheRegistry(t *testing.T) {
	cases := map[string]func(t *testing.T, calls *BackgroundCalls, turn context.Context, tool *gateTool, id string){
		"read": func(t *testing.T, calls *BackgroundCalls, turn context.Context, tool *gateTool, id string) {
			close(tool.release)
			eventually(t, "the call settles", func() bool {
				calls.mu.Lock()
				defer calls.mu.Unlock()
				return calls.calls[id].settled
			})
			if _, err := pollTask(turn, calls, id, false); err != nil {
				t.Fatal(err)
			}
		},
		"cancelled": func(t *testing.T, calls *BackgroundCalls, turn context.Context, _ *gateTool, id string) {
			if _, err := pollTask(turn, calls, id, true); err != nil {
				t.Fatal(err)
			}
		},
		"expired_unread": func(t *testing.T, calls *BackgroundCalls, _ context.Context, tool *gateTool, _ string) {
			calls.mu.Lock()
			calls.resultTTL = 20 * time.Millisecond
			calls.mu.Unlock()
			close(tool.release)
		},
		"conversation_deleted": func(_ *testing.T, calls *BackgroundCalls, _ context.Context, _ *gateTool, _ string) {
			calls.TerminateSession("id-1", "sess-1")
		},
		"shutdown": func(t *testing.T, calls *BackgroundCalls, _ context.Context, _ *gateTool, _ string) {
			stopCalls(t, calls)
		},
	}
	for reason, leave := range cases {
		t.Run(reason, func(t *testing.T) {
			logs := captureLockedLogs(t)
			calls := NewBackgroundCalls()
			defer stopCalls(t, calls)
			turn, _ := backgroundTurn(t, "id-1", "sess-1")
			tool := newGateTool("slow")
			notice := promote(t, calls, turn, tool)
			<-tool.started

			leave(t, calls, turn, tool, notice.TaskID)

			eventually(t, "the removal is logged with its reason", func() bool {
				return logLine(logs.String(), "background tool call removed", notice.TaskID,
					"tool=slow", "session_id=sess-1", "reason="+reason) != ""
			})
			// Every case ends the call: wait for its settle, which must not log a second removal.
			calls.running.Wait()
			if n := strings.Count(logs.String(), "background tool call removed"); n != 1 {
				t.Fatalf("%d removal lines, want 1:\n%s", n, logs.String())
			}
		})
	}
}
