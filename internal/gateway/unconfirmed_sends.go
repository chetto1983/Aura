package gateway

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/consent"
)

// unconfirmedSends are the messages that may have gone out with nothing to confirm it. A second
// send of the same tool to one of the same recipients is refused until the person writes after the
// first was known to be unconfirmed: words typed before cannot ask for another. It is in memory, as a
// session grant is.
type unconfirmedSends struct {
	mu    sync.Mutex
	sends map[string][]unconfirmedSend
}

// unconfirmedSend is one message, known as such since at; nil recipients could not be read, and
// stand for anybody.
type unconfirmedSend struct {
	at         time.Time
	tool       string
	recipients []string
}

func readSend(spec tools.Spec, raw json.RawMessage) unconfirmedSend {
	send := unconfirmedSend{tool: spec.Name}
	var args map[string]json.RawMessage
	if json.Unmarshal(raw, &args) == nil {
		send.recipients, _ = namedRecipients(tools.ConsentTarget(spec), args)
	}
	return send
}

func (s unconfirmedSend) repeats(earlier unconfirmedSend) bool {
	return s.tool == earlier.tool && (s.recipients == nil || earlier.recipients == nil ||
		slices.ContainsFunc(s.recipients, func(to string) bool { return slices.Contains(earlier.recipients, to) }))
}

// sendScope is the conversation, or the one run of a scheduled task in it: nobody writes in a run,
// so its unconfirmed send must not stop the task's next one.
func sendScope(ctx context.Context, conversationID string) string {
	if _, scheduled := consent.FromContext(ctx); scheduled {
		return conversationID + "\x00" + tools.SessionIDFromContext(ctx)
	}
	return conversationID
}

// SendUnconfirmed keeps that this message, with the arguments it went out with, may have gone out.
func (g *Gateway) SendUnconfirmed(ctx context.Context, conversationID string, spec tools.Spec, raw json.RawMessage) {
	if g == nil {
		return
	}
	g.unconfirmed.mu.Lock()
	defer g.unconfirmed.mu.Unlock()
	if g.unconfirmed.sends == nil {
		g.unconfirmed.sends = map[string][]unconfirmedSend{}
	}
	scope, send := sendScope(ctx, conversationID), readSend(spec, raw)
	send.at = time.Now()
	g.unconfirmed.sends[scope] = append(g.unconfirmed.sends[scope], send)
}

// PersonWrote lets the conversation send again to whoever a message was for that was known to be
// unconfirmed when the person wrote.
func (g *Gateway) PersonWrote(conversationID string, at time.Time) {
	if g == nil {
		return
	}
	g.unconfirmed.mu.Lock()
	defer g.unconfirmed.mu.Unlock()
	later := slices.DeleteFunc(g.unconfirmed.sends[conversationID], func(send unconfirmedSend) bool { return !send.at.After(at) })
	if len(later) == 0 {
		delete(g.unconfirmed.sends, conversationID)
		return
	}
	g.unconfirmed.sends[conversationID] = later
}

// repeatsUnconfirmed is whether the message repeats one that may have gone out already.
func (g *Gateway) repeatsUnconfirmed(ctx context.Context, conversationID string, spec tools.Spec, raw json.RawMessage) bool {
	if g == nil {
		return false
	}
	g.unconfirmed.mu.Lock()
	defer g.unconfirmed.mu.Unlock()
	return slices.ContainsFunc(g.unconfirmed.sends[sendScope(ctx, conversationID)], readSend(spec, raw).repeats)
}

func (u *unconfirmedSends) evict(conversationID string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for scope := range u.sends {
		if scope == conversationID || strings.HasPrefix(scope, conversationID+"\x00") {
			delete(u.sends, scope)
		}
	}
}
