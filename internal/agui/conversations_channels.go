package agui

import (
	"context"
	"log/slog"
)

const channelTelegram = "telegram"

// markChannels names the rows that are the thread of one of the caller's own channel accounts,
// so the page never guesses it from a title or an id. Nothing is stored: an unlinked account's
// thread is an ordinary chat again. A list that cannot read the links is still the list.
func (s *Server) markChannels(ctx context.Context, owner string, dtos []conversationDTO) {
	if s.telegramLinks == nil {
		return
	}
	accounts, err := s.telegramLinks.LinkedAccounts(ctx, owner)
	if err != nil {
		slog.WarnContext(ctx, "agui: conversation list without its channels", "err", err)
		return
	}
	names := make(map[string]string, len(accounts))
	for _, account := range accounts {
		name := account.FirstName
		if name == "" && account.Username != "" {
			name = "@" + account.Username
		}
		names[account.ThreadID] = name
	}
	for i := range dtos {
		if name, ok := names[dtos[i].ID]; ok {
			dtos[i].Channel, dtos[i].ChannelAccount = channelTelegram, name
		}
	}
}
