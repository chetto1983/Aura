package push

import (
	"context"
	"crypto/ecdh"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
)

// ErrEndpoint reports an address that is not one of the browsers' push services.
var ErrEndpoint = errors.New("push: not a browser push service")

// ErrKeys reports keys a browser's subscription does not have.
var ErrKeys = errors.New("push: not a browser subscription's keys")

// ErrRemoved reports the renewal of a device its person removed.
var ErrRemoved = errors.New("push: the device was removed")

// maxEndpointBytes bounds an endpoint: the longest seen, Microsoft's, are under 1 KB.
const maxEndpointBytes = 2048

// Device is one browser that turned the notifications on. ID is the browser's own; Origin is the
// cockpit's address there, where a tap opens Aura. UserAgent is read by Save alone, for the name.
type Device struct{ ID, Endpoint, P256dh, Auth, Origin, UserAgent string }

// Listed is a device as its person sees it. ReachedAt is zero until it was reached, FailingSince
// while it answers.
type Listed struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	ReachedAt    time.Time `json:"reachedAt,omitzero"`
	FailingSince time.Time `json:"failingSince,omitzero"`
}

// checkEndpoint accepts only the push services of Google, Mozilla, Apple and Microsoft, so that
// Aura cannot be made to call an address of someone's choice.
func checkEndpoint(endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil || len(endpoint) > maxEndpointBytes || u.Scheme != "https" || u.User != nil {
		return ErrEndpoint
	}
	// Host still holds a port, which none of the names below has.
	host := strings.ToLower(u.Host)
	if host == "fcm.googleapis.com" {
		return nil
	}
	for _, service := range []string{".push.services.mozilla.com", ".push.apple.com", ".notify.windows.com"} {
		if name, ok := strings.CutSuffix(host, service); ok && name != "" {
			return nil
		}
	}
	return ErrEndpoint
}

// checkKeys accepts a P-256 point and a 16-byte secret (RFC 8291), in the base64 a browser writes.
func checkKeys(p256dh, auth string) error {
	point, err := decodeKey(p256dh)
	if err != nil {
		return err
	}
	if _, err := ecdh.P256().NewPublicKey(point); err != nil {
		return ErrKeys
	}
	secret, err := decodeKey(auth)
	if err != nil || len(secret) != 16 {
		return ErrKeys
	}
	return nil
}

func decodeKey(key string) ([]byte, error) {
	raw, err := base64.RawURLEncoding.DecodeString(key)
	// DecodeString skips line breaks; a browser's key has none.
	if err != nil || base64.RawURLEncoding.EncodeToString(raw) != key {
		return nil, ErrKeys
	}
	return raw, nil
}

// Save keeps the person's device, or renews it, and says whether it is new to them. A browser
// belongs to whoever saved it last, so it leaves anyone else who had it. renew is a device saving
// itself: one the person removed is ErrRemoved, and only turning it on brings it back, as new.
func (s *Store) Save(ctx context.Context, identityID string, d Device, renew bool) (added bool, err error) {
	if err := errors.Join(checkEndpoint(d.Endpoint), checkKeys(d.P256dh, d.Auth)); err != nil {
		return false, err
	}
	person, device, err := parseIDs(identityID, d.ID)
	if err != nil {
		return false, err
	}
	endpoint, err := s.sealer.Seal([]byte(d.Endpoint))
	if err != nil {
		return false, fmt.Errorf("push: seal the device: %w", err)
	}
	auth, err := s.sealer.Seal([]byte(d.Auth))
	if err != nil {
		return false, fmt.Errorf("push: seal the device: %w", err)
	}
	hash := sha256.Sum256([]byte(d.Endpoint))
	err = db.WithIdentityTx(ctx, s.pool, identityID, func(q *sqlc.Queries) error {
		if err := q.ClaimPushEndpoint(ctx, hash[:]); err != nil {
			return err
		}
		marks, err := q.LockPushDevices(ctx, sqlc.LockPushDevicesParams{
			IdentityID: person, DeviceID: device, EndpointHash: hash[:],
		})
		if err != nil {
			return err
		}
		if renew && slices.Contains(marks, true) {
			return ErrRemoved
		}
		if err := q.DeleteReplacedPushDevices(ctx, sqlc.DeleteReplacedPushDevicesParams{
			IdentityID: person, DeviceID: device, EndpointHash: hash[:],
		}); err != nil {
			return err
		}
		added, err = q.UpsertPushDevice(ctx, sqlc.UpsertPushDeviceParams{
			IdentityID: person, DeviceID: device, EndpointEnc: endpoint, EndpointHash: hash[:],
			P256dh: d.P256dh, AuthEnc: auth, Origin: d.Origin, Name: deviceName(d.UserAgent),
		})
		return err
	})
	if err != nil {
		return false, fmt.Errorf("push: save the device: %w", err)
	}
	return added, nil
}

// Remove takes the person's device off until they turn it on again. One that is not there, or is
// another person's, is no error.
func (s *Store) Remove(ctx context.Context, identityID, deviceID string) error {
	person, device, err := parseIDs(identityID, deviceID)
	if err != nil {
		return err
	}
	err = db.WithIdentityTx(ctx, s.pool, identityID, func(q *sqlc.Queries) error {
		return q.MarkPushDeviceRemoved(ctx, sqlc.MarkPushDeviceRemovedParams{IdentityID: person, DeviceID: device})
	})
	if err != nil {
		return fmt.Errorf("push: remove the device: %w", err)
	}
	return nil
}

// Leave takes the person's device off as they sign out of it: it may renew itself when they sign in
// again. One they removed stays removed.
func (s *Store) Leave(ctx context.Context, identityID, deviceID string) error {
	person, device, err := parseIDs(identityID, deviceID)
	if err != nil {
		return err
	}
	err = db.WithIdentityTx(ctx, s.pool, identityID, func(q *sqlc.Queries) error {
		return q.DeletePushDevice(ctx, sqlc.DeletePushDeviceParams{IdentityID: person, DeviceID: device})
	})
	if err != nil {
		return fmt.Errorf("push: sign out of the device: %w", err)
	}
	return nil
}

// Tell sends one of the person's devices a notice and keeps how it answered. A device that left is
// no error.
func (s *Store) Tell(ctx context.Context, identityID string, d Device, m Message) error {
	person, err := parseUUID(identityID)
	if err != nil {
		return err
	}
	started := time.Now()
	return s.keepAnswer(ctx, person, d, started, s.Send(ctx, d, m))
}

// keepAnswer writes what a send says of its device: when it was reached, or since when it does not
// answer. One that is gone leaves the list, and one that is refused after seven days of failures
// with no success between. It returns the failure to try again for, nil when there is none.
func (s *Store) keepAnswer(ctx context.Context, person pgtype.UUID, d Device, started time.Time, failure error) error {
	gone, refused := errors.Is(failure, ErrGone), errors.Is(failure, ErrRefused)
	unanswered := errors.Is(failure, ErrUnanswered) && ctx.Err() == nil
	if failure != nil && !gone && !refused && !unanswered {
		// Aura cut the send off, or could not begin it: it says nothing of the device.
		return failure
	}
	ctx, cancel := afterwards(ctx)
	defer cancel()
	hash := sha256.Sum256([]byte(d.Endpoint))
	left := gone
	err := db.WithIdentityTx(ctx, s.pool, person.String(), func(q *sqlc.Queries) error {
		if failure == nil {
			return q.MarkPushDeviceReached(ctx, sqlc.MarkPushDeviceReachedParams{IdentityID: person, EndpointHash: hash[:]})
		}
		if gone {
			return q.DeletePushEndpoint(ctx, sqlc.DeletePushEndpointParams{IdentityID: person, EndpointHash: hash[:]})
		}
		if refused {
			dropped, err := q.DropFailingPushDevice(ctx, sqlc.DropFailingPushDeviceParams{IdentityID: person, EndpointHash: hash[:]})
			if left = dropped > 0; err != nil || left {
				return err
			}
		}
		return q.MarkPushDeviceFailing(ctx, sqlc.MarkPushDeviceFailingParams{
			IdentityID: person, EndpointHash: hash[:], TookSeconds: time.Since(started).Seconds(),
		})
	})
	if err != nil {
		slog.Warn("push: how a device answered was not kept", "device", d.ID, "err", err)
		return failure
	}
	if left {
		slog.Info("push: a device left the list", "device", d.ID, "err", failure)
		return nil
	}
	return failure
}

// List is the person's devices as they see them, the oldest first.
func (s *Store) List(ctx context.Context, identityID string) ([]Listed, error) {
	person, err := parseUUID(identityID)
	if err != nil {
		return nil, err
	}
	var rows []sqlc.ListPushDeviceStatesRow
	err = db.WithIdentityTx(ctx, s.pool, identityID, func(q *sqlc.Queries) error {
		rows, err = q.ListPushDeviceStates(ctx, person)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("push: list the devices: %w", err)
	}
	list := make([]Listed, 0, len(rows))
	for _, row := range rows {
		list = append(list, Listed{
			ID: row.DeviceID.String(), Name: row.Name, ReachedAt: row.ReachedAt.Time, FailingSince: row.FailingSince.Time,
		})
	}
	return list, nil
}

// Devices is the person's devices as they are sent to, the oldest first. One sealed under an earlier
// AURA_AUTHULA_SECRET is left out: it subscribes again when its cockpit next starts.
func (s *Store) Devices(ctx context.Context, identityID string) ([]Device, error) {
	person, err := parseUUID(identityID)
	if err != nil {
		return nil, err
	}
	var rows []sqlc.ListPushDevicesRow
	err = db.WithIdentityTx(ctx, s.pool, identityID, func(q *sqlc.Queries) error {
		rows, err = q.ListPushDevices(ctx, person)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("push: list the devices: %w", err)
	}
	devices := make([]Device, 0, len(rows))
	for _, row := range rows {
		endpoint, endpointErr := s.sealer.Open(row.EndpointEnc)
		auth, authErr := s.sealer.Open(row.AuthEnc)
		if err := errors.Join(endpointErr, authErr); err != nil {
			slog.Warn("push: a stored device does not open, left out", "device", row.DeviceID, "err", err)
			continue
		}
		devices = append(devices, Device{
			ID: row.DeviceID.String(), Endpoint: string(endpoint), P256dh: row.P256dh, Auth: string(auth), Origin: row.Origin,
		})
	}
	return devices, nil
}

func parseIDs(identityID, deviceID string) (person, device pgtype.UUID, err error) {
	person, personErr := parseUUID(identityID)
	device, deviceErr := parseUUID(deviceID)
	return person, device, errors.Join(personErr, deviceErr)
}

func parseUUID(id string) (pgtype.UUID, error) {
	var out pgtype.UUID
	if err := out.Scan(id); err != nil {
		return pgtype.UUID{}, fmt.Errorf("push: %q is not a uuid: %w", id, err)
	}
	return out, nil
}
