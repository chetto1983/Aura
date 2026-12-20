package main

import (
	"log/slog"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/providerapp"
	"github.com/chetto1983/aura/internal/sidecarurl"
)

// goferInstanceClient is Aura's client for Gofer's instance routes, which Gofer serves under its
// web root, /MailClient. It is nil without AURA_GOFER_ADMIN_SECRET: the routes are off then.
func goferInstanceClient(cfg *config.Config) *providerapp.GoferApps {
	return providerapp.NewGoferApps(sidecarurl.Gofer()+"/MailClient", cfg.GoferAdminSecret)
}

// mailboxPurgerFor is the saga's Gofer leg. Without the secret it is a nil interface, so the
// step is skipped rather than failing every removal on a host whose Gofer could never answer;
// the WARN names what is then left behind.
func mailboxPurgerFor(cfg *config.Config) agui.MailboxPurger {
	gofer := goferInstanceClient(cfg)
	if gofer == nil {
		slog.Warn("deprovision: AURA_GOFER_ADMIN_SECRET is unset; removing an identity leaves its Gofer user and mailboxes")
		return nil
	}
	return gofer
}
