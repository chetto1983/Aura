package agui

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/push"
)

// push_api.go turns a browser's notifications on and off for the person signed in
// (docs/superpowers/specs/2026-12-23-push-notifications-design.md): GET the key it subscribes with,
// PUT its subscription, DELETE it. The device's id is the browser's own.

// pushDeviceBodyMaxBytes bounds a subscription: an endpoint of at most 2 KB and two short keys.
const pushDeviceBodyMaxBytes = 4 << 10

// pushWelcomeBudget bounds the notice that says a device is on.
const pushWelcomeBudget = 10 * time.Second

// pushService is the seam over the install's keys and the people's devices (push.Store).
type pushService interface {
	PublicKey(ctx context.Context) (string, error)
	Save(ctx context.Context, identityID string, d push.Device) (added bool, err error)
	Remove(ctx context.Context, identityID, deviceID string) error
	Send(ctx context.Context, d push.Device, m push.Message) error
}

// SetPush wires the notifications. Until set, as without a database, the routes answer 503.
func (s *Server) SetPush(service pushService) { s.push = service }

func (s *Server) registerPushRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/push/key", s.handlePushKey)
	mux.HandleFunc("PUT /api/push/devices/{id}", s.handleSavePushDevice)
	mux.HandleFunc("DELETE /api/push/devices/{id}", s.handleRemovePushDevice)
}

func (s *Server) handlePushKey(w http.ResponseWriter, r *http.Request) {
	answerService(w, "push", s.push, func(service pushService) (map[string]string, error) {
		key, err := service.PublicKey(r.Context())
		return map[string]string{"publicKey": key}, err
	})
}

func (s *Server) handleSavePushDevice(w http.ResponseWriter, r *http.Request) {
	s.answerPushDevice(w, r, func(deviceID string) error {
		var body struct {
			Endpoint string `json:"endpoint"`
			Keys     struct {
				P256dh string `json:"p256dh"`
				Auth   string `json:"auth"`
			} `json:"keys"`
		}
		origin, ok := pushOrigin(r)
		if err := strictDecodeJSON(w, r, &body, decodeOpts{maxBytes: pushDeviceBodyMaxBytes}); err != nil || !ok {
			return errPushDevice
		}
		device := push.Device{
			ID: deviceID, Endpoint: body.Endpoint, P256dh: body.Keys.P256dh, Auth: body.Keys.Auth, Origin: origin,
		}
		added, err := s.push.Save(r.Context(), scopedIdentityID(r.Context()), device)
		if err == nil && added {
			s.welcomePushDevice(r.Context(), device)
		}
		return err
	})
}

func (s *Server) handleRemovePushDevice(w http.ResponseWriter, r *http.Request) {
	s.answerPushDevice(w, r, func(deviceID string) error {
		return s.push.Remove(r.Context(), scopedIdentityID(r.Context()), deviceID)
	})
}

// errPushDevice is a request that names no device a browser could have.
var errPushDevice = errors.New("not a browser's device")

// answerPushDevice runs one write on the device the path names: 204, 503 without a store, 400
// "push_device_invalid" for what no browser sends, 500 "push_failed" for the rest.
func (s *Server) answerPushDevice(w http.ResponseWriter, r *http.Request, write func(deviceID string) error) {
	if s.push == nil {
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "push_unavailable"})
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		err = errPushDevice
	} else {
		err = write(id.String())
	}
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, errPushDevice), errors.Is(err, push.ErrEndpoint), errors.Is(err, push.ErrKeys):
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "push_device_invalid"})
	default:
		slog.Warn("agui: push device", "err", sanitizeErr(err))
		writeJSONStatus(w, http.StatusInternalServerError, map[string]string{"error": "push_failed"})
	}
}

// pushOrigin is the cockpit's address as the browser names it, refused when it is not the one this
// request came to. Only https: a push service takes no other contact (RFC 8292), and no browser
// gives a page push over http outside localhost.
func pushOrigin(r *http.Request) (string, bool) {
	origin, err := url.Parse(r.Header.Get("Origin"))
	if err != nil || origin.Scheme != "https" || !strings.EqualFold(origin.Host, r.Host) {
		return "", false
	}
	return "https://" + origin.Host, true
}

// welcomePushDevice sends the notice that shows a device it is on. It leaves the request, so the
// switch never waits for the push service. BeginShutdown ends it; WaitBackground joins it.
func (s *Server) welcomePushDevice(ctx context.Context, device push.Device) {
	service := s.push
	s.background.Go(func() {
		ctx, stop := s.untilShutdown(context.WithoutCancel(ctx))
		defer stop()
		ctx, cancel := context.WithTimeout(ctx, pushWelcomeBudget)
		defer cancel()
		// No tag: a device turned off and on again shows, and sounds, a second one.
		if err := service.Send(ctx, device, push.Message{
			Title: "Notifiche attive", Body: "Da qui Aura ti avvisa anche quando è chiusa.", Path: "/",
			Urgent: true, TTL: time.Hour,
		}); err != nil {
			slog.Warn("agui: push welcome not sent", "err", sanitizeErr(err))
		}
	})
}

// WaitBackground joins what requests left running, which BeginShutdown ends. The daemon calls it
// once its HTTP server is down, when no request can start another.
func (s *Server) WaitBackground() { s.background.Wait() }
