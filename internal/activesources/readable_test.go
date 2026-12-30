package activesources

import (
	"context"
	"encoding/base64"
	"math"
	"testing"
)

func TestReadableRoundTrip(t *testing.T) {
	t.Parallel()
	for _, r := range []Readable{{After: 0, Before: 2}, {After: 12, Before: 340}, {After: 0, Before: math.MaxInt32}} {
		value := EncodeReadable(r)
		if value == "" {
			t.Fatalf("EncodeReadable(%+v) sends nothing", r)
		}
		if got := DecodeReadable(value); got != r {
			t.Fatalf("%+v came back as %+v", r, got)
		}
		if r.Has(r.After) || !r.Has(r.After+1) || !r.Has(r.Before-1) || r.Has(r.Before) {
			t.Fatalf("%+v holds its bounds, or not what is between", r)
		}
	}
}

// An empty stretch is not sent, so what it means is what no header means.
func TestAnEmptyStretchIsNotSent(t *testing.T) {
	t.Parallel()
	for _, r := range []Readable{{}, {After: 5}, {After: 5, Before: 5}, {After: 5, Before: 6}, {After: 9, Before: 3}, {After: -1, Before: 9}} {
		if value := EncodeReadable(r); value != "" {
			t.Errorf("EncodeReadable(%+v) = %q, want nothing", r, value)
		}
		if !r.Empty() || r.Has(4) || r.Has(5) {
			t.Errorf("%+v holds a turn", r)
		}
	}
}

func TestAStretchThatCannotBeReadIsEmpty(t *testing.T) {
	t.Parallel()
	for _, value := range []string{
		"", "-", "3", "3-", "-9", "3-9-12", " 3-9", "3-9 ", "+3-9", "03-9", "3-+9", "a-b", "9-3", "3-4", "3-9,3-9",
		"3-99999999999999999999", "0-2147483648", "\u0663-9",
	} {
		if got := DecodeReadable(value); !got.Empty() {
			t.Errorf("DecodeReadable(%q) = %+v, want the empty stretch", value, got)
		}
	}
}

// A memory server older than the stretch refuses a sources payload with anything new in it, so its
// bytes stay what they were.
func TestTheSourcesHeaderKeepsItsFirstShape(t *testing.T) {
	t.Parallel()
	got, err := Encode([]Source{{ConversationID: "c", TurnID: "t"}})
	want := base64.RawURLEncoding.EncodeToString([]byte(`{"version":1,"sources":[{"conversation_id":"c","turn_id":"t"}]}`))
	if err != nil || got != want {
		t.Fatalf("Encode = %q, %v; want %q", got, err, want)
	}
}

func TestReadableFromContextIsOfOneConversation(t *testing.T) {
	t.Parallel()
	r := Readable{After: 3, Before: 9}
	ctx := WithReadable(context.Background(), "main", r)
	if got := ReadableFromContext(ctx, "main"); got != r {
		t.Fatalf("own conversation = %+v, want %+v", got, r)
	}
	if got := ReadableFromContext(ctx, "worker"); !got.Empty() {
		t.Fatalf("another conversation = %+v, want nothing", got)
	}
	if got := ReadableFromContext(context.Background(), ""); !got.Empty() {
		t.Fatalf("no run = %+v, want nothing", got)
	}
}
