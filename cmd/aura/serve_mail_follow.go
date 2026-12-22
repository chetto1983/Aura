package main

import (
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/mailfollow"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
)

// bindMailFollowTool binds mail_follow to the follow-ups' store, the live `mail` mount and the
// person's zone; without a database it stays unbound and answers "not available".
func bindMailFollowTool(tool *tools.MailFollowTool, chat *chatEnv) {
	if tool == nil || chat.pool == nil {
		return
	}
	tool.Store = mailfollow.NewStore(chat.pool)
	tool.Mail = mountCaller{host: chat.mountHost(mcpmanager.MailServerName)}
	tool.Zone = chat.locale().Location
}
