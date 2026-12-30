package agui

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// The list names a linked Telegram account's own thread, and only that: not a chat of the same
// person, not the thread of an account that was unlinked, and two accounts are two rows with
// their names. A channel's row is never unread: what is said there is read there.
func TestMarkChannels(t *testing.T) {
	const owner = "11111111-1111-1111-1111-111111111111"
	dana := TelegramAccount{TelegramUserID: 1, FirstName: "Dana", ThreadID: "thread-dana"}
	lee := TelegramAccount{TelegramUserID: 2, Username: "lee_k", ThreadID: "thread-lee"}
	for _, c := range []struct {
		name  string
		links *fakeTelegramLinks
		want  []string
	}{
		{"one account", &fakeTelegramLinks{accounts: []TelegramAccount{dana}},
			[]string{"", "telegram:Dana", "", ""}},
		{"two accounts", &fakeTelegramLinks{accounts: []TelegramAccount{dana, lee}},
			[]string{"", "telegram:Dana", "telegram:@lee_k", ""}},
		{"two accounts with one first name", &fakeTelegramLinks{accounts: []TelegramAccount{
			{FirstName: "Dana", Username: "dana_work", ThreadID: "thread-dana"},
			{FirstName: "Dana", ThreadID: "thread-lee"},
		}}, []string{"", "telegram:@dana_work", "telegram:2", ""}},
		{"two accounts with no name", &fakeTelegramLinks{accounts: []TelegramAccount{
			{ThreadID: "thread-dana"}, {ThreadID: "thread-lee"},
		}}, []string{"", "telegram:1", "telegram:2", ""}},
		{"unlinked", &fakeTelegramLinks{}, []string{"", "", "", ""}},
		{"the links do not read", &fakeTelegramLinks{accounts: []TelegramAccount{dana}, listErr: errors.New("down")},
			[]string{"", "", "", ""}},
		{"no Telegram", nil, []string{"", "", "", ""}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := &Server{}
			if c.links != nil {
				s.SetTelegramAccountLinks(c.links)
			}
			dtos := []conversationDTO{}
			for _, id := range []string{"main", "thread-dana", "thread-lee", "plain"} {
				dtos = append(dtos, conversationDTO{ID: id, Unread: true})
			}
			s.markChannels(context.Background(), owner, dtos)
			got := []string{}
			for _, dto := range dtos {
				mark := dto.Channel
				if mark != "" {
					mark += ":" + dto.ChannelAccount
				}
				got = append(got, mark)
				if dto.Unread != (dto.Channel == "") {
					t.Errorf("the row %s is unread: %t", dto.ID, dto.Unread)
				}
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("channels = %q, want %q", got, c.want)
			}
			if c.links != nil && !slices.Equal(c.links.listedFor, []string{owner}) {
				t.Errorf("accounts read for %q, want the caller's own", c.links.listedFor)
			}
		})
	}
}
