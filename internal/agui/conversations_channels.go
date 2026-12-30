package agui

import (
	"context"
	"log/slog"
	"strconv"
)

const channelTelegram = "telegram"

// markChannels names the rows that are the thread of one of the caller's own channel accounts,
// so the page never guesses it from a title or an id. Nothing is stored: an unlinked account's
// thread is an ordinary chat again. A list that cannot read the links is still the list. A channel's
// row has no dot: the person reads it on the channel.
func (s *Server) markChannels(ctx context.Context, owner string, dtos []conversationDTO) {
	if s.telegramLinks == nil {
		return
	}
	accounts, err := s.telegramLinks.LinkedAccounts(ctx, owner)
	if err != nil {
		slog.WarnContext(ctx, "agui: conversation list without its channels", "err", err)
		return
	}
	names := accountNames(accounts)
	for i := range dtos {
		if name, ok := names[dtos[i].ID]; ok {
			dtos[i].Channel, dtos[i].ChannelAccount = channelTelegram, name
			dtos[i].Unread = false
		}
	}
}

// accountNames calls each account's thread by its first name or @username, whichever tells it
// from the others, else by its place among them.
func accountNames(accounts []TelegramAccount) map[string]string {
	firstNames := make(map[string]int, len(accounts))
	for _, account := range accounts {
		firstNames[account.FirstName]++
	}
	names := make(map[string]string, len(accounts))
	for i, account := range accounts {
		switch {
		case account.FirstName != "" && firstNames[account.FirstName] == 1:
			names[account.ThreadID] = account.FirstName
		case account.Username != "":
			names[account.ThreadID] = "@" + account.Username
		default:
			names[account.ThreadID] = strconv.Itoa(i + 1)
		}
	}
	return names
}
