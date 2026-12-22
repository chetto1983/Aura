package cron

import (
	"slices"
	"testing"
)

// The sweep belongs to a person and stops with them, but no board, list or run history shows it:
// pausing it would silently mute their follow-ups.
func TestMailFollowKindIsAnIdentityKind(t *testing.T) {
	t.Parallel()
	for name, kinds := range map[string][]string{
		"pause on deactivation": identityKindsWithout(KindMessage),
		"delete on purge":       IdentityTaskKinds(),
	} {
		if !slices.Contains(kinds, string(KindMailFollow)) {
			t.Errorf("%s leaves mail_follow behind", name)
		}
	}
	runs := identityKindsWithout(KindMailAlert, KindMailFollow)
	if slices.Contains(runs, string(KindMailFollow)) || slices.Contains(runs, string(KindMailAlert)) ||
		!slices.Contains(runs, string(KindMemoryTidy)) {
		t.Errorf("run history kinds %v", runs)
	}
	for name, reaches := range map[string]func(TaskKind) bool{
		"listed": IsListedKind, "cancellable": IsCancellableKind, "manageable": IsUserManageableKind, "pausable": IsPausableKind,
	} {
		if reaches(KindMailFollow) {
			t.Errorf("mail_follow is %s", name)
		}
	}
	task := Task{Kind: KindMailFollow, NotifyRoute: string(RouteTelegram)}
	if !answersInItsOwnConversation(KindMailFollow) || !keepsItsThread(task) {
		t.Error("the sweep needs a conversation, and keeps its Telegram thread")
	}
}
