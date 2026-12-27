//go:build db_integration

package push

import (
	"net/http"
	"testing"
	"time"
)

// The browser renewed its subscription while closed: the old address is gone, and nobody removed it.
func TestGoneDeviceComesBackByItself(t *testing.T) {
	s := newStreet(t)
	phone := s.device("phone").device
	s.answers("phone", http.StatusGone)
	s.pause()
	s.sweep()
	if got := listed(t, s.store, s.person); len(got) != 0 {
		t.Fatalf("a device that is gone is listed: %+v", got)
	}
	phone.Endpoint = newBrowser(t).device.Endpoint
	if added, err := s.store.Save(t.Context(), s.person, phone, true); !added || err != nil {
		t.Errorf("its next start = %t, %v; want it back as new", added, err)
	}
}

func TestARemovedDeviceQueuesNothing(t *testing.T) {
	s := newStreet(t)
	remove(t, s.store, s.person, s.device("phone").device.ID)
	s.gone(s.pause())
}

// What a push service answers for a device removed in the meantime does not take the mark away.
func TestRemovalDuringASendIsKept(t *testing.T) {
	for _, status := range []int{http.StatusCreated, http.StatusGone, http.StatusForbidden} {
		s := newStreet(t)
		phone := s.device("phone").device
		s.asPerson(`UPDATE aura.push_devices SET failing_since = now() - interval '8 days'`)
		s.answers("phone", status)
		s.answering = func(string) { remove(t, s.store, s.person, phone.ID) }
		token := s.pause()
		s.sweep()
		if status == http.StatusForbidden {
			s.due(token)
			s.sweep()
		}
		s.gone(token)
		refused(t, s.store, s.person, phone)
		if n := s.told("phone"); n != 1 {
			t.Errorf("%d: a removed device was sent to %d times", status, n)
		}
	}
}

func TestDeviceThatRefusesForSevenDaysIsDropped(t *testing.T) {
	s := newStreet(t)
	phone, computer := s.device("phone").device, s.device("computer").device
	s.answers("computer", http.StatusForbidden)
	token := s.pause()
	s.sweep()
	first := listed(t, s.store, s.person)
	if len(first) != 2 || !first[0].FailingSince.IsZero() || time.Since(first[1].FailingSince).Abs() > time.Minute {
		t.Fatalf("after one failure the list is %+v, want the computer failing since now", first)
	}
	failAfter := func(since string) []Listed {
		t.Helper()
		s.asPerson(`UPDATE aura.push_devices SET failing_since = now() - $1::text::interval WHERE device_id = $2`, since, computer.ID)
		s.due(token)
		s.sweep()
		return listed(t, s.store, s.person)
	}
	if got := failAfter("6 days 23 hours"); len(got) != 2 || time.Since(got[1].FailingSince) < 6*24*time.Hour {
		t.Fatalf("before the seven days the list is %+v, want the first failure kept", got)
	}
	s.waits(token, 60, 2, 1)
	if got := failAfter("7 days"); len(got) != 1 || got[0].ID != phone.ID {
		t.Fatalf("after seven days the list is %+v, want the phone alone", got)
	}
	s.gone(token)
	if added, err := s.store.Save(t.Context(), s.person, computer, true); !added || err != nil {
		t.Errorf("the next start of a dropped device = %t, %v; want it back as new", added, err)
	}
}

func TestASuccessClearsTheFailure(t *testing.T) {
	s := newStreet(t)
	phone := s.device("phone").device
	reads := func() Listed {
		t.Helper()
		list := listed(t, s.store, s.person)
		if len(list) != 1 {
			t.Fatalf("the list is %+v, want one device", list)
		}
		return list[0]
	}
	if got := reads(); !got.ReachedAt.IsZero() || !got.FailingSince.IsZero() {
		t.Errorf("a device nobody told yet reads %+v", got)
	}
	s.answers("phone", http.StatusServiceUnavailable)
	token := s.pause()
	s.sweep()
	if got := reads(); got.FailingSince.IsZero() || !got.ReachedAt.IsZero() {
		t.Errorf("after a failure the device reads %+v", got)
	}
	s.answers("phone", http.StatusCreated)
	s.due(token)
	s.sweep()
	if got := reads(); !got.FailingSince.IsZero() || time.Since(got.ReachedAt).Abs() > time.Minute {
		t.Errorf("after a success the device reads %+v", got)
	}

	// A failure is the address's: one the browser renewed starts clean, the same one does not.
	s.answers("phone", http.StatusServiceUnavailable)
	s.pause()
	s.sweep()
	for _, renewal := range []struct {
		endpoint string
		failing  bool
	}{{phone.Endpoint, true}, {newBrowser(t).device.Endpoint, false}} {
		phone.Endpoint = renewal.endpoint
		if _, err := s.store.Save(t.Context(), s.person, phone, true); err != nil {
			t.Fatal(err)
		}
		if got := reads(); got.FailingSince.IsZero() == renewal.failing || got.ReachedAt.IsZero() {
			t.Errorf("renewed, the device reads %+v; want failing %t, and reached before", got, renewal.failing)
		}
	}
}

// A welcome says how a device answers as a notice does.
func TestTellKeepsHowTheDeviceAnswered(t *testing.T) {
	s := newStreet(t)
	phone := s.device("phone").device
	if err := s.store.Tell(t.Context(), s.person, phone, Message{Title: "x"}); err != nil {
		t.Fatal(err)
	}
	if got := listed(t, s.store, s.person); len(got) != 1 || got[0].ReachedAt.IsZero() {
		t.Errorf("after a welcome the list is %+v", got)
	}
	s.answers("phone", http.StatusGone)
	if err := s.store.Tell(t.Context(), s.person, phone, Message{Title: "x"}); err != nil {
		t.Errorf("telling a device that is gone = %v, want it removed", err)
	}
	if got := listed(t, s.store, s.person); len(got) != 0 {
		t.Errorf("a device that is gone is listed: %+v", got)
	}
}

func TestOneThatHangsHoldsNobody(t *testing.T) {
	s, other := newStreet(t), newStreet(t)
	s.device("hangs")
	phone := newBrowser(t).device
	phone.Endpoint = "https://fcm.googleapis.com/very-secret-endpoint/phone"
	save(t, s.store, other.person, phone)
	release := make(chan struct{})
	s.answering = func(device string) {
		if device == "hangs" {
			<-release
		}
	}
	// The one that hangs is due first.
	hanging, due := s.pause(), other.pause()
	swept, started := make(chan struct{}), time.Now()
	go func() {
		defer close(swept)
		s.sweep()
	}()
	for (s.told("hangs") == 0 || s.told("phone") == 0) && time.Since(started) < 2*time.Second {
		time.Sleep(5 * time.Millisecond)
	}
	if s.told("hangs") != 1 || s.told("phone") != 1 {
		t.Errorf("while one device hung, it was tried %d times and the other person told %d", s.told("hangs"), s.told("phone"))
	}
	close(release)
	<-swept
	s.gone(hanging)
	s.gone(due)
}

// Every loop looks for the one notice there is.
func TestOneNoticeIsToldOnce(t *testing.T) {
	s := newStreet(t)
	s.device("phone")
	for i := range 10 {
		s.pause()
		s.sweep()
		if n := s.told("phone"); n != i+1 {
			t.Fatalf("%d notices were told %d times", i+1, n)
		}
	}
}
