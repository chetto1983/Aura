package push

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func TestEndpointRule(t *testing.T) {
	const fcm = "https://fcm.googleapis.com/fcm/send/"
	for _, endpoint := range []string{
		fcm + "cXyZ:APA91b",
		"https://FCM.googleapis.com/fcm/send/x",
		"https://updates.push.services.mozilla.com/wpush/v2/gAAAA",
		"https://web.push.apple.com/QGuR",
		"https://db5p.notify.windows.com/w/?token=BQYA",
		fcm + strings.Repeat("a", maxEndpointBytes-len(fcm)),
	} {
		if err := checkEndpoint(endpoint); err != nil {
			t.Errorf("checkEndpoint(%.60q) = %v, want accepted", endpoint, err)
		}
	}
	for _, endpoint := range []string{
		"",
		"http://fcm.googleapis.com/fcm/send/x",
		"https://fcm.googleapis.com:443/fcm/send/x",
		"https://fcm.googleapis.com:/fcm/send/x",
		"https://aura@fcm.googleapis.com/fcm/send/x",
		"https://142.250.180.10/fcm/send/x",
		"https://[::1]/fcm/send/x",
		"https://fcm.googleapis.com.evil.example/x",
		"https://evil-push.apple.com.example/x",
		"https://evilpush.apple.com/x",
		"https://push.apple.com/x",
		"https://.push.apple.com/x",
		"https://example.com/?host=fcm.googleapis.com",
		"https://fcm.googleapis.com\\@evil.example/x",
		"//fcm.googleapis.com/fcm/send/x",
		"fcm.googleapis.com/fcm/send/x",
		fcm + strings.Repeat("a", maxEndpointBytes-len(fcm)+1),
	} {
		if err := checkEndpoint(endpoint); !errors.Is(err, ErrEndpoint) {
			t.Errorf("checkEndpoint(%.60q) = %v, want ErrEndpoint", endpoint, err)
		}
	}
}

func TestDeviceKeysRule(t *testing.T) {
	good := newBrowser(t).device
	if err := checkKeys(good.P256dh, good.Auth); err != nil {
		t.Fatalf("a browser's own keys are refused: %v", err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	offCurve := encode(append([]byte{4}, make([]byte, 64)...))
	for name, keys := range map[string][2]string{
		"both empty":            {"", ""},
		"p256dh not base64":     {"non è base64", good.Auth},
		"p256dh not a point":    {offCurve, good.Auth},
		"p256dh too short":      {good.P256dh[:40], good.Auth},
		"p256dh with a newline": {good.P256dh[:40] + "\n" + good.P256dh[40:], good.Auth},
		"auth not base64":       {good.P256dh, "!!!!"},
		"auth 15 bytes":         {good.P256dh, encode(make([]byte, 15))},
		"auth 17 bytes":         {good.P256dh, encode(make([]byte, 17))},
	} {
		if err := checkKeys(keys[0], keys[1]); !errors.Is(err, ErrKeys) {
			t.Errorf("%s: checkKeys = %v, want ErrKeys", name, err)
		}
	}
}
