package agui

import (
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

func sinkFrame(n int) string {
	return fmt.Sprintf(`{"data":"AAAA","metadata":{"deviceWidth":1280},"seq":%d,"type":"frame"}`, n)
}

func writeLines(t *testing.T, sink *browserLineSink, lines ...string) {
	t.Helper()
	for _, line := range lines {
		if _, err := io.WriteString(sink, line+"\n"); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
}

func TestSinkKeepsOnlyTheNewestFrame(t *testing.T) {
	for _, private := range []bool{false, true} {
		lines := newBrowserLines()
		sink := &browserLineSink{lines: lines, privateLogin: private}
		for n := 1; n <= 100; n++ {
			writeLines(t, sink, sinkFrame(n))
		}
		if got := string(<-lines.frame); got != sinkFrame(100) {
			t.Fatalf("private=%v: the frame read after a wait is %s, want the 100th", private, got)
		}
		select {
		case extra := <-lines.frame:
			t.Fatalf("private=%v: an older frame was queued: %s", private, extra)
		default:
		}
		writeLines(t, sink, sinkFrame(101))
		if got := string(<-lines.frame); got != sinkFrame(101) {
			t.Fatalf("private=%v: the next frame is %s, want the 101st", private, got)
		}
	}
}

func TestSinkNeverDropsWhatIsNotAFrame(t *testing.T) {
	kept := []string{
		`{"type":"url","url":"https://a.test/"}`,
		`{"tabs":[{"type":"page","url":"https://a.test/"}],"type":"tabs"}`,
		`{"text":"{\"type\":\"frame\"}","type":"console"}`,
		`{"reason":"stream_closed","type":"relay_error"}`,
	}
	for _, private := range []bool{false, true} {
		lines := newBrowserLines()
		sink := &browserLineSink{lines: lines, privateLogin: private}
		for n, line := range kept {
			writeLines(t, sink, sinkFrame(n), line, sinkFrame(n), sinkFrame(n))
		}
		for _, want := range kept {
			if got := string(<-lines.rest); got != want {
				t.Fatalf("private=%v: got %s, want %s", private, got, want)
			}
		}
	}
}

// Nothing grows for a viewer that never reads: past the room for lines the relay itself waits, and
// goes on as soon as there is a read, losing none.
func TestSinkMakesTheRelayWaitWhenNobodyReads(t *testing.T) {
	lines := newBrowserLines()
	sink := &browserLineSink{lines: lines}
	url := func(n int) string { return fmt.Sprintf(`{"type":"url","url":"https://a.test/%d"}`, n) }
	for n := range browserLineBuffer {
		writeLines(t, sink, url(n), sinkFrame(n))
	}
	written := make(chan struct{})
	go func() {
		defer close(written)
		_, _ = io.WriteString(sink, url(browserLineBuffer)+"\n")
	}()
	select {
	case <-written:
		t.Fatal("a line past the room was taken with nobody reading")
	case <-time.After(50 * time.Millisecond):
	}
	for n := range browserLineBuffer + 1 {
		if got := string(<-lines.rest); got != url(n) {
			t.Fatalf("line %d = %s", n, got)
		}
	}
	<-written
}

func TestSinkReassemblesLinesAndForgetsOneThatNeverEnds(t *testing.T) {
	lines := newBrowserLines()
	sink := &browserLineSink{lines: lines}
	_, _ = io.WriteString(sink, `{"type":"ur`)
	_, _ = io.WriteString(sink, `l","url":"https://a.test/"}`+"\n\n")
	if got := string(<-lines.rest); got != `{"type":"url","url":"https://a.test/"}` {
		t.Fatalf("a line in two writes = %s", got)
	}
	if len(lines.rest) != 0 {
		t.Fatal("an empty line was kept")
	}
	_, _ = sink.Write(make([]byte, browserLineMax+1))
	if len(sink.pending) != 0 {
		t.Fatalf("an unterminated line past %d bytes is kept (%d bytes)", browserLineMax, len(sink.pending))
	}
}

// The private sign-in's addresses lose their query on every kind of line, frames included.
func TestSinkCleansAPrivateSignInsFramesToo(t *testing.T) {
	lines := newBrowserLines()
	sink := &browserLineSink{lines: lines, privateLogin: true}
	const secret = "https://auth.openai.com/cb?code=private-code#private-fragment"
	writeLines(t, sink,
		`{"type":"frame","data":"AAAA","metadata":{"deviceWidth":360,"url":"`+secret+`"}}`,
		`{"type":"url","url":"`+secret+`"}`,
		`not json with `+secret,
	)
	for _, got := range []string{string(<-lines.frame), string(<-lines.rest)} {
		if strings.Contains(got, "private-") || !strings.Contains(got, "https://auth.openai.com/cb") {
			t.Fatalf("a private sign-in's line kept its query: %s", got)
		}
	}
	if len(lines.rest) != 0 {
		t.Fatal("a line that cannot be cleaned was passed on")
	}
}
