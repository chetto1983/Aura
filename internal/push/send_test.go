package push

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
)

const testOrigin = "https://aura.example.it"

// browser is the receiving half of a subscription: the device Aura keeps, and the private key only
// the browser holds.
type browser struct {
	device  Device
	private *ecdh.PrivateKey
	auth    []byte
}

func newBrowser(t testing.TB) browser {
	t.Helper()
	private, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	encode := base64.RawURLEncoding.EncodeToString
	return browser{private: private, auth: auth, device: Device{
		ID:       "0b0e7a52-6f0e-4a53-9f43-0d6d2a3a8f11",
		Endpoint: "https://fcm.googleapis.com/fcm/send/" + encode(auth),
		P256dh:   encode(private.PublicKey().Bytes()), Auth: encode(auth), Origin: testOrigin,
	}}
}

// open decrypts one aes128gcm record as the browser does (RFC 8188, RFC 8291).
func (b browser) open(t *testing.T, body []byte) string {
	t.Helper()
	if len(body) < 86 || body[20] != 65 {
		t.Fatalf("not a web push record: %d bytes", len(body))
	}
	salt, size, sender, sealed := body[:16], binary.BigEndian.Uint32(body[16:20]), body[21:86], body[86:]
	if size > 2048 || len(body) > 2048 {
		t.Fatalf("record of %d bytes, declared %d, want at most 2048", len(body), size)
	}
	public, err := ecdh.P256().NewPublicKey(sender)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := b.private.ECDH(public)
	if err != nil {
		t.Fatal(err)
	}
	derive := func(secret, salt []byte, info string, n int) []byte {
		key, err := hkdf.Key(sha256.New, secret, salt, info, n)
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	ikm := derive(shared, b.auth, "WebPush: info\x00"+string(b.private.PublicKey().Bytes())+string(sender), 32)
	block, err := aes.NewCipher(derive(ikm, salt, "Content-Encoding: aes128gcm\x00", 16))
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := gcm.Open(nil, derive(ikm, salt, "Content-Encoding: nonce\x00", 12), sealed, nil)
	if err != nil {
		t.Fatalf("the device cannot open the record: %v", err)
	}
	return strings.TrimSuffix(strings.TrimRight(string(plain), "\x00"), "\x02")
}

func testPair(t *testing.T) keyPair {
	t.Helper()
	private, public, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	return keyPair{public: public, private: private}
}

// pushService is a push service that answers status and keeps what it was sent.
type pushService struct {
	*httptest.Server
	header http.Header
	body   []byte
	hits   int
}

func newPushService(t *testing.T, status int) *pushService {
	t.Helper()
	p := &pushService{}
	p.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.hits++
		p.header = r.Header.Clone()
		p.body, _ = io.ReadAll(r.Body)
		w.Header().Set("Location", "/elsewhere")
		w.WriteHeader(status)
	}))
	t.Cleanup(p.Close)
	return p
}

// sendTo sends one message to a device of this service with the client the store uses, made to
// trust the test's certificate.
func (p *pushService) sendTo(t *testing.T, b browser, pair keyPair, m Message) error {
	t.Helper()
	client := newClient()
	client.Transport = p.Client().Transport
	b.device.Endpoint = p.URL + "/very-secret-endpoint"
	return deliver(t.Context(), client, pair, b.device, m)
}

func TestSendSaysOnlyWhatItCarries(t *testing.T) {
	service, phone, pair := newPushService(t, http.StatusCreated), newBrowser(t), testPair(t)
	err := service.sendTo(t, phone, pair, Message{
		Title: "Aura aspetta la tua conferma", Body: "Invia un messaggio", Path: "/c/42", Tag: "waiting-42",
		Urgent: true, TTL: 90 * time.Second,
	})
	if err != nil {
		t.Fatalf("deliver: %v", err)
	}
	const want = `{"web_push":8030,"notification":{"title":"Aura aspetta la tua conferma","body":"Invia un messaggio",` +
		`"navigate":"https://aura.example.it/c/42","lang":"it","tag":"waiting-42"}}`
	if got := phone.open(t, service.body); got != want {
		t.Errorf("payload\n got %s\nwant %s", got, want)
	}
	if ttl, urgency := service.header.Get("TTL"), service.header.Get("Urgency"); ttl != "90" || urgency != "high" {
		t.Errorf("TTL %q, Urgency %q; want 90 and high", ttl, urgency)
	}

	token, key, ok := strings.Cut(strings.TrimPrefix(service.header.Get("Authorization"), "vapid t="), ", k=")
	if !ok || key != pair.public {
		t.Fatalf("Authorization = %q, want the install's public key", service.header.Get("Authorization"))
	}
	claims, err := base64.RawURLEncoding.DecodeString(strings.Split(token, ".")[1])
	if err != nil {
		t.Fatal(err)
	}
	var said struct{ Sub, Aud string }
	if err := json.Unmarshal(claims, &said); err != nil {
		t.Fatal(err)
	}
	if said.Sub != testOrigin || said.Aud != service.URL {
		t.Errorf("sub %q, aud %q; want the device's origin and the push service", said.Sub, said.Aud)
	}
}

func TestSendAnswersThePushService(t *testing.T) {
	for status, want := range map[int]error{
		http.StatusNotFound: ErrGone, http.StatusGone: ErrGone,
		http.StatusBadRequest: ErrRefused, http.StatusForbidden: ErrRefused, http.StatusRequestEntityTooLarge: ErrRefused,
		http.StatusRequestTimeout: ErrUnanswered, http.StatusTooManyRequests: ErrUnanswered,
		http.StatusInternalServerError: ErrUnanswered, http.StatusTemporaryRedirect: ErrUnanswered,
	} {
		service := newPushService(t, status)
		err := service.sendTo(t, newBrowser(t), testPair(t), Message{Title: "Titolo segreto"})
		assertIsOnly(t, err, want)
		if service.hits != 1 {
			t.Errorf("%d: %d requests, want one: a redirect is not followed", status, service.hits)
		}
		assertSaysOnly(t, err, "127.0.0.1", http.StatusText(status))
	}
}

func TestSendNamesTheHostWhenNobodyAnswers(t *testing.T) {
	service := newPushService(t, http.StatusCreated)
	service.Close()
	err := service.sendTo(t, newBrowser(t), testPair(t), Message{Title: "Titolo segreto"})
	assertSaysOnly(t, err, "127.0.0.1")
	assertIsOnly(t, err, ErrUnanswered)
	// One too long to encrypt never left Aura.
	assertIsOnly(t, service.sendTo(t, newBrowser(t), testPair(t), Message{Title: strings.Repeat("a", recordBytes)}), nil)
	if got := newClient().Timeout; got != 10*time.Second {
		t.Errorf("the client gives up after %s, want 10 s", got)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := deliver(ctx, newClient(), testPair(t), newBrowser(t).device, Message{Title: "x"}); !errors.Is(err, context.Canceled) {
		t.Errorf("a canceled send = %v, want context.Canceled", err)
	}
}

// assertIsOnly pins what a failure says of its device; nil is nothing at all.
func assertIsOnly(t *testing.T, err, want error) {
	t.Helper()
	if err == nil {
		t.Fatal("no error")
	}
	for _, kind := range []error{ErrGone, ErrRefused, ErrUnanswered} {
		if errors.Is(err, kind) != (kind == want) {
			t.Errorf("%q: is it %q? want only %v", err, kind, want)
		}
	}
}

// assertSaysOnly pins an error's words: the host and the status, never the endpoint or the notice.
func assertSaysOnly(t *testing.T, err error, words ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("no error")
	}
	for _, word := range words {
		if !strings.Contains(err.Error(), word) {
			t.Errorf("error %q does not say %q", err, word)
		}
	}
	for _, secret := range []string{"very-secret-endpoint", "segreto"} {
		if strings.Contains(err.Error(), secret) {
			t.Errorf("error %q holds %q", err, secret)
		}
	}
}
