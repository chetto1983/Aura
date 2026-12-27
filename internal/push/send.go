package push

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
)

// What a failed send says of its device. A failure that is none of these is Aura's own.
var (
	// ErrGone reports a device whose browser dropped the subscription: nothing will reach it again.
	ErrGone = errors.New("push: the device is gone")
	// ErrRefused reports a push service that does not take the device's notices, for good.
	ErrRefused = errors.New("push: the device is refused")
	// ErrUnanswered reports a push service that was busy, or that Aura did not reach.
	ErrUnanswered = errors.New("push: the device was not reached this time")
)

const (
	// recordBytes is under webpush-go's default of 4096, which Firefox on Android refuses
	// (its issue 95).
	recordBytes = 2048
	sendTimeout = 10 * time.Second
)

// Message is one notice. Path is where a tap opens the cockpit; of two notices with the same Tag a
// device shows the last; TTL is how long the push service keeps it for a device that is off.
type Message struct {
	Title, Body, Path, Tag string
	Urgent                 bool
	TTL                    time.Duration
}

// declarative is a Declarative Web Push message, which a recent iPhone shows without the cockpit's
// worker (https://webkit.org/blog/16535/meet-declarative-web-push/). web/pwa/push-worker.js shows
// the same message everywhere else.
type declarative struct {
	WebPush      int                     `json:"web_push"`
	Notification declarativeNotification `json:"notification"`
}

type declarativeNotification struct {
	Title    string `json:"title"`
	Body     string `json:"body"`
	Navigate string `json:"navigate"`
	Lang     string `json:"lang"`
	Tag      string `json:"tag"`
}

// newClient is the client every send uses: a push service that redirects or does not answer in time
// has not taken the notice.
func newClient() *http.Client {
	return &http.Client{
		Timeout:       sendTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Send encrypts one notice for one device and hands it to that browser's push service. ErrGone
// means the device should be removed; any other error that the notice was not taken.
func (s *Store) Send(ctx context.Context, d Device, m Message) error {
	pair, err := s.keys(ctx)
	if err != nil {
		return err
	}
	return deliver(ctx, s.client, pair, d, m)
}

func deliver(ctx context.Context, client *http.Client, pair keyPair, d Device, m Message) error {
	endpoint, err := url.Parse(d.Endpoint)
	if err != nil {
		return ErrEndpoint
	}
	payload, err := json.Marshal(declarative{WebPush: 8030, Notification: declarativeNotification{
		Title: m.Title, Body: m.Body, Navigate: d.Origin + m.Path, Lang: "it", Tag: m.Tag,
	}})
	if err != nil {
		return fmt.Errorf("push: encode the notice: %w", err)
	}
	urgency := webpush.UrgencyNormal
	if m.Urgent {
		urgency = webpush.UrgencyHigh
	}
	resp, err := webpush.SendNotificationWithContext(ctx, payload,
		&webpush.Subscription{Endpoint: d.Endpoint, Keys: webpush.Keys{Auth: d.Auth, P256dh: d.P256dh}},
		&webpush.Options{
			HTTPClient: client, RecordSize: recordBytes, Subscriber: d.Origin, Urgency: urgency,
			TTL: int(m.TTL.Seconds()), VAPIDPublicKey: pair.public, VAPIDPrivateKey: pair.private,
		})
	if err != nil {
		// A *url.Error prints the endpoint, which is the device's secret: only its cause is told.
		if failed, ok := errors.AsType[*url.Error](err); ok {
			return fmt.Errorf("push: %s: %w: %w", endpoint.Hostname(), ErrUnanswered, failed.Err)
		}
		return fmt.Errorf("push: %s: %w", endpoint.Hostname(), err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 200 && resp.StatusCode <= 299 {
		return nil
	}
	return fmt.Errorf("push: %s answered %s: %w", endpoint.Hostname(), statusText(resp), refusal(resp.StatusCode))
}

// refusal is what a status that is no success says of the device.
func refusal(status int) error {
	switch {
	case status == http.StatusNotFound || status == http.StatusGone:
		return ErrGone
	case status == http.StatusRequestTimeout || status == http.StatusTooManyRequests:
		return ErrUnanswered
	case status >= 400 && status <= 499:
		return ErrRefused
	}
	return ErrUnanswered
}

// statusText is the answer in Go's own words: the reason phrase on the wire is the service's.
func statusText(resp *http.Response) string {
	return fmt.Sprintf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
}
