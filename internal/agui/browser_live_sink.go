package agui

import (
	"bytes"
	"encoding/json"
	"net/url"
	"time"
)

const (
	// browserLineMax bounds one relay line: a frame of a busy page at twice the pixels is about
	// 120 KB, so a line this long is not a frame and is dropped rather than buffered.
	browserLineMax = 4 << 20
	// browserLineBuffer lines other than frames may queue; past it the relay waits.
	browserLineBuffer = 16
)

// browserLines is what a relay has written and its viewer has not read yet. A live view wants the
// latest image, so one frame waits and a newer one replaces it; everything else (the address, the
// tabs, a relay_error, the viewer's only explanation for a stream that ends) is kept in order.
type browserLines struct {
	frame chan []byte
	rest  chan []byte
}

func newBrowserLines() browserLines {
	return browserLines{frame: make(chan []byte, 1), rest: make(chan []byte, browserLineBuffer)}
}

// put is called by the relay's one pump goroutine, so the room it makes for a frame stays free.
// Any other line waits for room: whoever opened the relay reads until it has ended.
func (l browserLines) put(line []byte) {
	if !isBrowserFrame(line) {
		l.rest <- line
		return
	}
	select {
	case <-l.frame:
	default:
	}
	l.frame <- line
}

// isBrowserFrame looks for the frame's type wherever the encoder put it. Page text cannot forge
// it: a quote inside a JSON string is escaped, and no other message nests an object of that type.
func isBrowserFrame(line []byte) bool {
	return bytes.Contains(line, []byte(`"type":"frame"`))
}

// drain drops what the relay still writes until it has ended, or until stop fires (a nil stop
// never does): a line waiting for room would otherwise hold the exec's pump, and Wait with it.
func (l browserLines) drain(ended <-chan struct{}, stop <-chan time.Time) {
	for {
		select {
		case <-ended:
			return
		case <-stop:
			return
		case <-l.rest:
		case <-l.frame:
		}
	}
}

// browserLineSink splits the relay's stdout into lines for the SSE loop. It runs on the exec
// pump goroutine.
type browserLineSink struct {
	lines        browserLines
	pending      []byte
	privateLogin bool
}

func (b *browserLineSink) Write(p []byte) (int, error) {
	b.pending = append(b.pending, p...)
	for {
		i := bytes.IndexByte(b.pending, '\n')
		if i < 0 {
			break
		}
		line := bytes.Clone(b.pending[:i])
		b.pending = b.pending[i+1:]
		if b.privateLogin {
			line = browserLoginMetadata(line)
		}
		if len(line) > 0 {
			b.lines.put(line)
		}
	}
	if len(b.pending) > browserLineMax {
		b.pending = nil
	}
	return len(p), nil
}

// Browser metadata must not carry returning-login ID token hints or callback codes to the SPA.
func browserLoginMetadata(line []byte) []byte {
	var value any
	if json.Unmarshal(line, &value) != nil {
		return nil
	}
	var clean func(any) any
	clean = func(value any) any {
		switch typed := value.(type) {
		case map[string]any:
			for key, item := range typed {
				typed[key] = clean(item)
			}
		case []any:
			for key, item := range typed {
				typed[key] = clean(item)
			}
		case string:
			if parsed, err := url.Parse(typed); err == nil && parsed.Host != "" && (parsed.Scheme == "https" || parsed.Scheme == "http") {
				parsed.RawQuery, parsed.Fragment, parsed.User = "", "", nil
				return parsed.String()
			}
		}
		return value
	}
	result, err := json.Marshal(clean(value))
	if err != nil {
		return nil
	}
	return result
}
