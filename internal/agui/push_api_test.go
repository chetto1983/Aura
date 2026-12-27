package agui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/push"
)

const (
	testDeviceID = "0b0e7a52-6f0e-4a53-9f43-0d6d2a3a8f11"
	testDevice   = `{"endpoint":"https://fcm.googleapis.com/fcm/send/x","keys":{"p256dh":"BP","auth":"QQ"}}`
)

// fakePush keeps the devices as push.Store would, and what was sent and to whom. A send waits for
// hold, when there is one, or for its context.
type fakePush struct {
	devices                    map[string]push.Device
	list                       []push.Listed
	sent                       chan push.Message
	hold                       chan struct{}
	err, sendErr               error
	identity, welcomed, origin string
	renewed                    []bool
	left, pinged, away         []string
}

func newFakePush() *fakePush {
	return &fakePush{devices: map[string]push.Device{}, list: []push.Listed{}, sent: make(chan push.Message, 8)}
}

func (f *fakePush) PublicKey(context.Context) (string, error) { return "BKey", f.err }

func (f *fakePush) List(_ context.Context, identityID string) ([]push.Listed, error) {
	f.identity = identityID
	return f.list, f.err
}

func (f *fakePush) Save(_ context.Context, identityID string, d push.Device, renew bool) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	f.renewed = append(f.renewed, renew)
	f.identity, f.origin = identityID, d.Origin
	_, known := f.devices[d.ID]
	f.devices[d.ID] = d
	return !known, nil
}

func (f *fakePush) Remove(_ context.Context, identityID, deviceID string) error {
	f.identity = identityID
	delete(f.devices, deviceID)
	return f.err
}

func (f *fakePush) Leave(_ context.Context, identityID, deviceID string) error {
	f.left = append(f.left, identityID+" "+deviceID)
	return f.err
}

func (f *fakePush) Ping(identityID string) { f.pinged = append(f.pinged, identityID) }

func (f *fakePush) Away(identityID string) { f.away = append(f.away, identityID) }

func (f *fakePush) Tell(ctx context.Context, identityID string, _ push.Device, m push.Message) error {
	f.welcomed = identityID
	if f.hold != nil {
		select {
		case <-f.hold:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	f.sent <- m
	return f.sendErr
}

func pushServer(service pushService) *Server {
	s := NewServer(&scriptedRunner{}, nil, ServerConfig{})
	if service != nil {
		s.SetPush(service)
	}
	return s
}

// callPush asks as person-1's browser would, from the cockpit at https://aura.example.it.
func callPush(s *Server, method, target, origin, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Host = "aura.example.it"
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	s.Mux().ServeHTTP(rec, req.WithContext(identityctx.WithIdentityID(req.Context(), "person-1")))
	return rec
}

func TestPushRoutes(t *testing.T) {
	const device, cockpit = "/api/push/devices/" + testDeviceID, "https://aura.example.it"
	service := newFakePush()
	s := pushServer(service)
	if rec := callPush(s, http.MethodGet, "/api/push/key", "", ""); rec.Code != http.StatusOK ||
		strings.TrimSpace(rec.Body.String()) != `{"publicKey":"BKey"}` {
		t.Fatalf("GET key = %d %s", rec.Code, rec.Body)
	}

	for range 2 {
		if rec := callPush(s, http.MethodPut, device, cockpit, testDevice); rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
			t.Fatalf("PUT = %d %s, want an empty 204", rec.Code, rec.Body)
		}
	}
	s.WaitBackground()
	if service.identity != "person-1" || service.welcomed != "person-1" || service.origin != cockpit || len(service.devices) != 1 {
		t.Errorf("saved %d devices for %q from %q, welcomed %q", len(service.devices), service.identity, service.origin, service.welcomed)
	}
	if len(service.sent) != 1 {
		t.Fatalf("%d welcomes for a device saved twice, want one", len(service.sent))
	}
	welcome := <-service.sent
	if welcome.Title != "Notifiche attive" || welcome.Body != "Da qui Aura ti avvisa anche quando è chiusa." || welcome.Path != "/" {
		t.Errorf("welcome = %+v", welcome)
	}

	for range 2 {
		if rec := callPush(s, http.MethodDelete, device, cockpit, ""); rec.Code != http.StatusNoContent {
			t.Fatalf("DELETE = %d %s", rec.Code, rec.Body)
		}
	}
	if len(service.devices) != 0 {
		t.Error("the device is still there")
	}
}

// A person's devices read as the cockpit lists them: a time nobody has yet is left out.
func TestPushDevicesList(t *testing.T) {
	service := newFakePush()
	list := func() string {
		t.Helper()
		rec := callPush(pushServer(service), http.MethodGet, "/api/push/devices", "", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET = %d %s", rec.Code, rec.Body)
		}
		return strings.TrimSpace(rec.Body.String())
	}
	if got := list(); got != `{"devices":[]}` {
		t.Errorf("a person with no devices reads %s", got)
	}
	at := time.Date(2026, 12, 27, 9, 30, 0, 0, time.UTC)
	service.list = []push.Listed{{ID: "a", Name: "Chrome · Android", ReachedAt: at}, {ID: "b", FailingSince: at}}
	want := `{"devices":[{"id":"a","name":"Chrome · Android","reachedAt":"2026-12-27T09:30:00Z"},` +
		`{"id":"b","name":"","failingSince":"2026-12-27T09:30:00Z"}]}`
	if got := list(); got != want || service.identity != "person-1" {
		t.Errorf("%q reads\n %s\nwant\n %s", service.identity, got, want)
	}
}

// The page in front of a person counts for them alone, whoever it names.
func TestPushInUse(t *testing.T) {
	const inUse = "/api/push/in-use"
	service := newFakePush()
	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		for _, target := range []string{inUse, inUse + "?identity_id=person-2"} {
			if rec := callPush(pushServer(service), method, target, "", ""); rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
				t.Errorf("%s %s = %d %s, want an empty 204", method, target, rec.Code, rec.Body)
			}
		}
		if rec := callPush(pushServer(nil), method, inUse, "", ""); rec.Code != http.StatusServiceUnavailable ||
			!strings.Contains(rec.Body.String(), "push_unavailable") {
			t.Errorf("%s without a store = %d %s", method, rec.Code, rec.Body)
		}
	}
	want := []string{"person-1", "person-1"}
	if !slices.Equal(service.pinged, want) || !slices.Equal(service.away, want) {
		t.Errorf("pinged %v, away %v; want person-1 alone", service.pinged, service.away)
	}
}

// Only a start of the cockpit renews, and it is told when the person removed the device.
func TestPushDeviceRenewal(t *testing.T) {
	const device, cockpit = "/api/push/devices/" + testDeviceID, "https://aura.example.it"
	service := newFakePush()
	s := pushServer(service)
	for _, query := range []string{"", "?renew=1", "?renew=0"} {
		if rec := callPush(s, http.MethodPut, device+query, cockpit, testDevice); rec.Code != http.StatusNoContent {
			t.Fatalf("PUT%s = %d %s", query, rec.Code, rec.Body)
		}
	}
	s.WaitBackground()
	if !slices.Equal(service.renewed, []bool{false, true, false}) {
		t.Errorf("the saves were renewals: %v", service.renewed)
	}
	<-service.sent

	// One that renews itself as new, after a sign-out or a 410, is not welcomed again.
	clear(service.devices)
	if rec := callPush(s, http.MethodPut, device+"?renew=1", cockpit, testDevice); rec.Code != http.StatusNoContent {
		t.Fatalf("PUT = %d %s", rec.Code, rec.Body)
	}
	s.WaitBackground()
	if len(service.devices) != 1 || len(service.sent) != 0 {
		t.Errorf("a device back by itself: %d devices, %d welcomes", len(service.devices), len(service.sent))
	}
	if rec := callPush(s, http.MethodDelete, device+"?leaving=1", cockpit, ""); rec.Code != http.StatusNoContent ||
		!slices.Equal(service.left, []string{"person-1 " + testDeviceID}) || len(service.devices) != 1 {
		t.Errorf("a sign-out = %d, left %v, %d devices; want it left and not removed", rec.Code, service.left, len(service.devices))
	}

	service.err = fmt.Errorf("push: save the device: %w", push.ErrRemoved)
	rec := callPush(s, http.MethodPut, device+"?renew=1", cockpit, testDevice)
	if rec.Code != http.StatusConflict || strings.TrimSpace(rec.Body.String()) != `{"error":"push_device_removed"}` {
		t.Errorf("renewing a removed device = %d %s", rec.Code, rec.Body)
	}
}

func TestPushRoutesRefuse(t *testing.T) {
	const device, cockpit = "/api/push/devices/" + testDeviceID, "https://aura.example.it"
	for name, c := range map[string]struct {
		method, target, origin, body string
		err                          error
	}{
		"a bad endpoint":      {http.MethodPut, device, cockpit, testDevice, push.ErrEndpoint},
		"bad keys":            {http.MethodPut, device, cockpit, testDevice, push.ErrKeys},
		"an id not a uuid":    {http.MethodPut, "/api/push/devices/x", cockpit, testDevice, nil},
		"an extra field":      {http.MethodPut, device, cockpit, strings.Replace(testDevice, "{", `{"name":"x",`, 1), nil},
		"an extra key":        {http.MethodPut, device, cockpit, strings.Replace(testDevice, `"p256dh"`, `"x":"","p256dh"`, 1), nil},
		"no body":             {http.MethodPut, device, cockpit, "", nil},
		"another site":        {http.MethodPut, device, "https://evil.example", testDevice, nil},
		"another port":        {http.MethodPut, device, cockpit + ":8443", testDevice, nil},
		"no origin":           {http.MethodPut, device, "", testDevice, nil},
		"an opaque origin":    {http.MethodPut, device, "null", testDevice, nil},
		"plain http":          {http.MethodPut, device, "http://aura.example.it", testDevice, nil},
		"removing not a uuid": {http.MethodDelete, "/api/push/devices/x", cockpit, "", nil},
	} {
		service := newFakePush()
		service.err = c.err
		s := pushServer(service)
		rec := callPush(s, c.method, c.target, c.origin, c.body)
		s.WaitBackground()
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "push_device_invalid") {
			t.Errorf("%s = %d %s, want 400 push_device_invalid", name, rec.Code, rec.Body)
		}
		if len(service.devices) != 0 || len(service.sent) != 0 || service.identity != "" {
			t.Errorf("%s reached the store: %d devices, %d welcomes", name, len(service.devices), len(service.sent))
		}
	}
	for _, route := range [][2]string{
		{http.MethodGet, "/api/push/key"}, {http.MethodGet, "/api/push/devices"}, {http.MethodPut, device}, {http.MethodDelete, device},
	} {
		method, target := route[0], route[1]
		if rec := callPush(pushServer(nil), method, target, cockpit, testDevice); rec.Code != http.StatusServiceUnavailable ||
			!strings.Contains(rec.Body.String(), "push_unavailable") {
			t.Errorf("%s without a store = %d %s", method, rec.Code, rec.Body)
		}
		broken := newFakePush()
		broken.err = errors.New("dial tcp postgres:5432: refused")
		if rec := callPush(pushServer(broken), method, target, cockpit, testDevice); rec.Code != http.StatusInternalServerError ||
			!strings.Contains(rec.Body.String(), "push_failed") || strings.Contains(rec.Body.String(), "postgres") {
			t.Errorf("%s with a broken store = %d %s", method, rec.Code, rec.Body)
		}
	}
}

// The switch never waits for the push service, a welcome that fails leaves the device saved, one
// nobody answers is given up after 10 seconds, and a daemon that stops does not wait even that.
func TestPushWelcomeIsOffTheRequest(t *testing.T) {
	const device, cockpit = "/api/push/devices/" + testDeviceID, "https://aura.example.it"
	failing := newFakePush()
	failing.sendErr = push.ErrGone
	s := pushServer(failing)
	if rec := callPush(s, http.MethodPut, device, cockpit, testDevice); rec.Code != http.StatusNoContent {
		t.Errorf("PUT with a failing push service = %d %s", rec.Code, rec.Body)
	}
	s.WaitBackground()
	if len(failing.devices) != 1 || len(failing.sent) != 1 {
		t.Errorf("a failed welcome left %d devices after %d sends", len(failing.devices), len(failing.sent))
	}

	waited := func(stop bool) time.Duration {
		var took time.Duration
		synctest.Test(t, func(t *testing.T) {
			silent := newFakePush()
			silent.hold = make(chan struct{})
			s := pushServer(silent)
			if rec := callPush(s, http.MethodPut, device, cockpit, testDevice); rec.Code != http.StatusNoContent {
				t.Errorf("PUT with a silent push service = %d %s", rec.Code, rec.Body)
			}
			start := time.Now()
			if stop {
				s.BeginShutdown()
			}
			s.WaitBackground()
			took = time.Since(start)
			if len(silent.sent) != 0 {
				t.Error("the silent service was reached")
			}
		})
		return took
	}
	if took := waited(false); took != 10*time.Second {
		t.Errorf("a welcome nobody answers lasts %s, want 10 s", took)
	}
	if took := waited(true); took != 0 {
		t.Errorf("a stopping daemon waits %s for a welcome", took)
	}
}
