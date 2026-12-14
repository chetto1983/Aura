package cron

import (
	"bytes"
	"strings"
	"testing"
)

// TestValidNotifyRoute pins the enum every validating caller shares (the task tool, the
// cockpit scheduler API, and the CLI flag. Empty is invalid; `none` is the explicit
// silent choice.
func TestValidNotifyRoute(t *testing.T) {
	t.Parallel()
	for _, ok := range []string{"none", "whatsapp", "stdout", "telegram"} {
		if !ValidNotifyRoute(ok) {
			t.Errorf("ValidNotifyRoute(%q) = false, want true", ok)
		}
	}
	for _, bad := range []string{"", "Telegram", "telegram ", "slack", "sms", "stdout;drop", "whatsap"} {
		if ValidNotifyRoute(bad) {
			t.Errorf("ValidNotifyRoute(%q) = true, want false", bad)
		}
	}
}

// TestOriginPreferringSplitsRouteIntent guards the distinction the origin gate turns on:
// whatsapp is an alternate DESTINATION that pre-empts the origin channel (R7), while
// stdout and telegram are channel projections. `none` and the external route are not.
func TestOriginPreferringSplitsRouteIntent(t *testing.T) {
	t.Parallel()
	for _, defers := range []string{"stdout", "telegram"} {
		if !originPreferring(defers) {
			t.Errorf("originPreferring(%q) = false, want true (must defer to the origin channel)", defers)
		}
	}
	for _, preempts := range []string{"", "none", "whatsapp"} {
		if originPreferring(preempts) {
			t.Errorf("originPreferring(%q) = true, want false (R7: a deliberate alternate channel)", preempts)
		}
	}
}

// A push no channel took stays out of the journal: it can be a mail's sender and subject.
func TestAnUndeliveredTelegramPushLeavesNoStdoutCopy(t *testing.T) {
	t.Parallel()
	var journal bytes.Buffer
	n := &compositeNotifier{out: &journal}
	err := n.Notify(t.Context(), RouteTelegram, "Mario Rossi: fermo linea")
	if err == nil || !strings.Contains(err.Error(), "no MCP self-send") {
		t.Fatalf("Notify = %v, want the undelivered error the dispatcher retries on", err)
	}
	if journal.Len() != 0 {
		t.Fatalf("the journal holds %q", journal.String())
	}
}

// TestSendViaMCPRefusesTelegram: reaching the composite with route=telegram means the
// origin gate already declined, so the honest answer is an error (Notify reports it
// undelivered, the D-22 retry contract). Silently mapping it onto the WhatsApp self-send
// would deliver the operator's reminder to the wrong service.
func TestSendViaMCPRefusesTelegram(t *testing.T) {
	t.Parallel()
	n := &compositeNotifier{}
	err := n.sendViaMCP(t.Context(), RouteTelegram, "text")
	if err == nil {
		t.Fatal("sendViaMCP(telegram) = nil, want an undelivered error")
	}
	if got := err.Error(); !strings.Contains(got, "no MCP self-send") {
		t.Errorf("error = %q, want it to say telegram has no MCP self-send", got)
	}
}

// Mail is Gofer's now (plan 2026-12-14, decision 15): a mail later is the mail tool's send_at,
// so email is no delivery route, and no self-send carries it.
func TestNotifyRouteRejectsEmail(t *testing.T) {
	t.Parallel()
	if ValidNotifyRoute("email") {
		t.Fatal(`ValidNotifyRoute("email") = true, want false`)
	}
	if _, ok := selfSendRoutes[NotifyRoute("email")]; ok {
		t.Fatal("selfSendRoutes still carries email")
	}
	var journal bytes.Buffer
	n := &compositeNotifier{resolver: &fakeSelfSend{}, own: ownAddressBook(), out: &journal}
	if err := n.Notify(ownerCtx(), NotifyRoute("email"), "report"); err == nil || !strings.Contains(err.Error(), "invalid explicit route") {
		t.Fatalf(`Notify("email") = %v, want the invalid-route refusal`, err)
	}
	if journal.Len() != 0 {
		t.Fatalf("an invalid route wrote %q", journal.String())
	}
}
