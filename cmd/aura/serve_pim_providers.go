package main

import (
	"context"
	"log/slog"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/pimprovider"
	"github.com/chetto1983/aura/internal/sidecarurl"
)

func wirePIMProviderApps(ctx context.Context, server *agui.Server, chat *chatEnv) {
	store, err := pimprovider.NewStore(chat.pool, chat.cfg.AuthulaSecret)
	if err != nil {
		slog.Error("PIM provider-app store unavailable; provider routes and managed account creates answer 503", "err", err)
		return
	}
	server.SetPIMProviderApps(store)
	// Gofer serves its instance routes under its web root, /MailClient.
	gofer := pimprovider.NewGoferApps(sidecarurl.Gofer()+"/MailClient", chat.cfg.GoferAdminSecret)
	if gofer == nil {
		return
	}
	server.SetGoferProviderApps(gofer)
	go gofer.PushAll(ctx, store)
}
