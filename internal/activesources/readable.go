package activesources

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// ReadableHeader carries the stretch of the one active conversation a recall may still read. It is a
// header of its own because Decode refuses a payload with anything new in it: a memory server older
// than this one ignores the header and leaves the whole conversation out.
const ReadableHeader = "X-Aura-Active-Readable"

// Readable is a stretch of a conversation: the turns after After and before Before. The zero value
// holds no turn, and stands for "not known" too.
type Readable struct {
	After, Before int
}

// Empty reports that no turn can stand in the stretch.
func (r Readable) Empty() bool { return r.After < 0 || r.Before-1 <= r.After }

// Has reports whether the turn is in the stretch.
func (r Readable) Has(seq int) bool { return !r.Empty() && seq > r.After && seq < r.Before }

// EncodeReadable returns the header's value, "" for an empty stretch, which is not sent.
func EncodeReadable(r Readable) string {
	if r.Empty() {
		return ""
	}
	return fmt.Sprintf("%d-%d", r.After, r.Before)
}

// DecodeReadable reads the header's value. Anything EncodeReadable would not have written is the empty
// stretch, and the whole conversation stays left out.
func DecodeReadable(value string) Readable {
	first, second, _ := strings.Cut(value, "-")
	after, afterErr := strconv.ParseInt(first, 10, 32)
	before, beforeErr := strconv.ParseInt(second, 10, 32)
	r := Readable{After: int(after), Before: int(before)}
	if afterErr != nil || beforeErr != nil || EncodeReadable(r) != value {
		return Readable{}
	}
	return r
}

type readableKey struct{}

type conversationReadable struct {
	conversationID string
	readable       Readable
}

// WithReadable records, for the calls of a run, which turns of its conversation the model has lost.
func WithReadable(ctx context.Context, conversationID string, r Readable) context.Context {
	return context.WithValue(ctx, readableKey{}, conversationReadable{conversationID: conversationID, readable: r})
}

// ReadableFromContext returns what WithReadable recorded for this conversation, the empty stretch for
// any other: a worker's context comes from its parent's, and its own chat is another one.
func ReadableFromContext(ctx context.Context, conversationID string) Readable {
	recorded, _ := ctx.Value(readableKey{}).(conversationReadable)
	if recorded.conversationID != conversationID {
		return Readable{}
	}
	return recorded.readable
}
