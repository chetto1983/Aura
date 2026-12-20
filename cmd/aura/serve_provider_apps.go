package main

import (
	"context"
	"log/slog"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/providerapp"
)

func wireProviderApps(ctx context.Context, server *agui.Server, chat *chatEnv) {
	store, err := providerapp.NewStore(chat.pool, chat.cfg.AuthulaSecret)
	if err != nil {
		slog.Error("provider-app store unavailable; the provider-app routes answer 503", "err", err)
		return
	}
	server.SetProviderApps(store)
	gofer := goferInstanceClient(chat.cfg)
	if gofer == nil {
		return
	}
	server.SetGoferProviderApps(gofer)
	go gofer.PushAll(ctx, store)
}
