package main

import (
	"context"
	"log/slog"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/pimprovider"
)

func wirePIMProviderApps(ctx context.Context, server *agui.Server, chat *chatEnv) {
	store, err := pimprovider.NewStore(chat.pool, chat.cfg.AuthulaSecret)
	if err != nil {
		slog.Error("PIM provider-app store unavailable; provider routes and managed account creates answer 503", "err", err)
		return
	}
	server.SetPIMProviderApps(store)
	gofer := goferInstanceClient(chat.cfg)
	if gofer == nil {
		return
	}
	server.SetGoferProviderApps(gofer)
	go gofer.PushAll(ctx, store)
}
