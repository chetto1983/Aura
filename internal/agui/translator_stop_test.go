package agui

import (
	"context"
	"fmt"
	"testing"

	"github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	"github.com/chetto1983/aura/internal/agent"
)

// A Stop now always reaches the translator as the agent's canceled error. It reads the
// same as a stream that just stops ("run cancelled"), not as Go's "context canceled"; a
// deadline is a timeout and keeps its own text.
func TestAStoppedRunEndsOnTheCancelledText(t *testing.T) {
	for err, want := range map[error]string{
		context.Canceled: "run cancelled",
		fmt.Errorf("stream: %w", context.Canceled): "run cancelled",
		context.DeadlineExceeded:                   context.DeadlineExceeded.Error(),
	} {
		seq := func(yield func(*agent.Event, error) bool) {
			if !yield(chunk("partial"), nil) {
				return
			}
			yield(nil, err)
		}
		var last events.Event
		for ev := range Translate("thread-1", "run-1", &fixedIDGen{}, seq, false) {
			last = ev
		}
		runErr, ok := last.(*events.RunErrorEvent)
		if !ok || runErr.Message != want {
			t.Fatalf("%v ended on %#v, want RUN_ERROR %q", err, last, want)
		}
	}
}
