package main

import (
	"log/slog"

	"github.com/chetto1983/aura/internal/push"
)

// pushStore is what the cockpit's notification switch writes to. Without a database, or without the
// secret that seals it, it is absent: the routes answer 503 and the switch is not drawn.
func pushStore(chat *chatEnv) (*push.Store, bool) {
	if chat.pool == nil || chat.cfg == nil {
		return nil, false
	}
	store, err := push.New(chat.pool, chat.cfg.AuthulaSecret)
	if err != nil {
		slog.Warn("push notifications unavailable", "err", err)
		return nil, false
	}
	return store, true
}
