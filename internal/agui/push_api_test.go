package agui

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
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

// fakePush keeps the devices as push.Store would, and what was sent. A send waits for hold, when
// there is one, or for its context.
type fakePush struct {
	devices          map[string]push.Device
	sent             chan push.Message
	hold             chan struct{}
	err, sendErr     error
	identity, origin string
}

func newFakePush() *fakePush {
	return &fakePush{devices: map[string]push.Device{}, sent: make(chan push.Message, 8)}
}

func (f *fakePush) PublicKey(context.Context) (string, error) { return "BKey", f.err }

func (f *fakePush) Save(_ context.Context, identityID string, d push.Device) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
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

func (f *fakePush) Send(ctx context.Context, _ push.Device, m push.Message) error {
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
	s.WaitPushWelcomes()
	if service.identity != "person-1" || service.origin != cockpit || len(service.devices) != 1 {
		t.Errorf("saved %d devices for %q from %q", len(service.devices), service.identity, service.origin)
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
		s.WaitPushWelcomes()
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "push_device_invalid") {
			t.Errorf("%s = %d %s, want 400 push_device_invalid", name, rec.Code, rec.Body)
		}
		if len(service.devices) != 0 || len(service.sent) != 0 || service.identity != "" {
			t.Errorf("%s reached the store: %d devices, %d welcomes", name, len(service.devices), len(service.sent))
		}
	}
	for method, target := range map[string]string{http.MethodGet: "/api/push/key", http.MethodPut: device, http.MethodDelete: device} {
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
	s.WaitPushWelcomes()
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
			s.WaitPushWelcomes()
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
