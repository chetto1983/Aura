package agui

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

const filesArgs = `{"to":"a@example.com","attachments":[]}`

// binderTool is a tool that reads its call's files from memory, in order; faults answer in their place.
type binderTool struct {
	name   string
	now    [][]byte
	err    error
	reads  int
	reader string
	asked  string
}

func (b *binderTool) Spec() tools.Spec { return tools.Spec{Name: b.name} }

func (b *binderTool) Execute(context.Context, json.RawMessage) (tools.ToolResult, error) {
	return tools.ToolResult{}, errors.New("a picture runs no tool")
}

func (b *binderTool) BindFiles(context.Context, json.RawMessage) (tools.CallFiles, error) {
	return tools.CallFiles{}, errors.New("a picture binds nothing")
}

func (b *binderTool) ReadCallFile(ctx context.Context, raw json.RawMessage, n int) ([]byte, error) {
	b.reads, b.reader, b.asked = b.reads+1, identityctx.IdentityID(ctx), string(raw)
	if b.err != nil {
		return nil, b.err
	}
	return b.now[n], nil
}

func encoded(t *testing.T, encode func(*bytes.Buffer, image.Image) error) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := encode(&b, image.NewPaletted(image.Rect(0, 0, 4, 3), color.Palette{color.Black, color.White})); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// enormousPNG is a few bytes that say they are a picture of 50,000 by 50,000.
func enormousPNG(t *testing.T) []byte {
	t.Helper()
	data := bytes.Clone(encoded(t, func(b *bytes.Buffer, m image.Image) error { return png.Encode(b, m) }))
	binary.BigEndian.PutUint32(data[16:], 50_000)
	binary.BigEndian.PutUint32(data[20:], 50_000)
	binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))
	return data
}

// filesServer is a server with one card that waits, for a call of tool whose files were shown.
func filesServer(t *testing.T, tool tools.Tool, shown ...[]byte) (*Server, *fakeApprovalStore, string) {
	t.Helper()
	token, conv := uuid.NewString(), uuid.NewString()
	card := approvaltext.Presentation{Key: approvaltext.GatewayKey, Params: map[string]string{"tool": "mail__send_message", "risk": "destructive", "args": ""}}
	if len(shown) > 0 {
		files := make([]approvaltext.CardFile, len(shown))
		for i, data := range shown {
			files[i] = approvaltext.NewCardFile("attachments", "prova.png", data)
		}
		var err error
		if card, err = approvaltext.WithFiles(card, files); err != nil {
			t.Fatal(err)
		}
	}
	context, err := approvaltext.ToolApprovalContext("mail__send_message", card)
	if err != nil {
		t.Fatal(err)
	}
	store := &fakeApprovalStore{
		got: askuser.Pending{Token: token, ConversationID: conv, Kind: "approval", ResumeContext: context},
		records: []toolapprovals.Record{{Status: toolapprovals.StatusPending,
			PauseToken: token, ConversationID: conv, ToolName: "mail__send_message", ExecuteArgs: json.RawMessage(filesArgs)}},
	}
	s := NewServer(&scriptedRunner{}, &errConvStore{}, ServerConfig{})
	s.SetApprovalStore(store)
	s.SetToolApprovalCalls(store)
	s.SetPolicyTools(registeredTools{tool})
	return s, store, token
}

func getFile(s *Server, token, n string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.Mux().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/approvals/"+token+"/files/"+n, nil))
	return rec
}

// A picture of the card is the file itself, as its content says it is, for the page alone.
func TestApprovalFileServesThePictures(t *testing.T) {
	webp := []byte("RIFF\x1a\x00\x00\x00WEBPVP8L\x0d\x00\x00\x00\x2f\x00\x00\x00\x10\x07\x10\x11\x11\x88\x88\xfe\x07\x00")
	pictures := [][]byte{
		encoded(t, func(b *bytes.Buffer, m image.Image) error { return png.Encode(b, m) }),
		encoded(t, func(b *bytes.Buffer, m image.Image) error { return jpeg.Encode(b, m, nil) }),
		encoded(t, func(b *bytes.Buffer, m image.Image) error { return gif.Encode(b, m, nil) }),
		webp,
	}
	tool := &binderTool{name: "mail__send_message", now: pictures}
	s, _, token := filesServer(t, tool, pictures...)
	for i, mime := range []string{"image/png", "image/jpeg", "image/gif", "image/webp"} {
		rec := getFile(s, token, strconv.Itoa(i))
		h := rec.Header()
		if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), pictures[i]) || h.Get("Content-Type") != mime ||
			h.Get("Cache-Control") != "no-store" || h.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: %d %v, %d bytes", mime, rec.Code, h, rec.Body.Len())
		}
	}
	if tool.asked != filesArgs || tool.reader != localIdentityID {
		t.Errorf("read %s for %q, want the record's own arguments, for who asked", tool.asked, tool.reader)
	}
}

func TestApprovalFileRefusals(t *testing.T) {
	picture := encoded(t, func(b *bytes.Buffer, m image.Image) error { return png.Encode(b, m) })
	const mail = "mail__send_message"
	for name, c := range map[string]struct {
		shown  []byte
		now    []byte
		fault  error
		change func(*Server, *fakeApprovalStore)
		token  string
		n      string
		want   int
		unread bool // the box must not be asked
	}{
		"another person's, or decided": {shown: picture, change: func(_ *Server, f *fakeApprovalStore) { f.getErr = askuser.ErrPauseNotFound }, want: 404, unread: true},
		"expired":                      {shown: picture, change: func(_ *Server, f *fakeApprovalStore) { f.getErr = askuser.ErrPauseExpired }, want: 410, unread: true},
		"decided since":                {shown: picture, change: func(_ *Server, f *fakeApprovalStore) { f.records[0].Status = toolapprovals.StatusAccepted }, want: 404, unread: true},
		"another card's record":        {shown: picture, change: func(_ *Server, f *fakeApprovalStore) { f.records[0].PauseToken = uuid.NewString() }, want: 404, unread: true},
		"a malformed token":            {shown: picture, token: "x", want: 404, unread: true},
		"past the last":                {shown: picture, n: "1", want: 404, unread: true},
		"before the first":             {shown: picture, n: "-1", want: 404, unread: true},
		"no number":                    {shown: picture, n: "0x0", want: 404, unread: true},
		"a card with no files":         {want: 404, unread: true},
		"a PDF":                        {shown: []byte("%PDF-1.7"), want: 404, unread: true},
		"an SVG named .png":            {shown: []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`), want: 404, unread: true},
		"a page named .png":            {shown: []byte("<!DOCTYPE html><script>alert(1)</script>"), want: 404, unread: true},
		"a page after a PNG's start":   {shown: []byte("\x89PNG\r\n\x1a\n<html><script>alert(1)</script>"), want: 404},
		"an enormous picture":          {shown: enormousPNG(t), want: 404},
		"changed":                      {shown: picture, now: append(bytes.Clone(picture), 0), want: 409},
		"gone":                         {shown: picture, fault: tools.WrongFileError("there is no file at this path"), want: 409},
		"a box that does not answer":   {shown: picture, fault: errors.New("daemon gone: supersecret"), want: 503},
		"a tool no longer there":       {shown: picture, change: func(s *Server, _ *fakeApprovalStore) { s.SetPolicyTools(registeredTools{}) }, want: 404, unread: true},
		"a tool that takes no files":   {shown: picture, change: func(s *Server, _ *fakeApprovalStore) { s.SetPolicyTools(registeredTools(mailTools())) }, want: 404, unread: true},
		"no registry":                  {shown: picture, change: func(s *Server, _ *fakeApprovalStore) { s.SetPolicyTools(nil) }, want: 503, unread: true},
		"no stores":                    {shown: picture, change: func(s *Server, _ *fakeApprovalStore) { s.SetToolApprovalCalls(nil) }, want: 503, unread: true},
		"a failed read of the record":  {shown: picture, change: func(_ *Server, f *fakeApprovalStore) { f.recordsErr = errDSNLeak }, want: 500, unread: true},
	} {
		t.Run(name, func(t *testing.T) {
			now := c.now
			if now == nil {
				now = c.shown
			}
			tool := &binderTool{name: mail, now: [][]byte{now}, err: c.fault}
			var shown [][]byte
			if c.shown != nil {
				shown = append(shown, c.shown)
			}
			s, store, token := filesServer(t, tool, shown...)
			if c.change != nil {
				c.change(s, store)
			}
			if c.token != "" {
				token = c.token
			}
			n := c.n
			if n == "" {
				n = "0"
			}
			rec := getFile(s, token, n)
			if rec.Code != c.want || strings.Contains(rec.Body.String(), "supersecret") || strings.HasPrefix(rec.Header().Get("Content-Type"), "image/") {
				t.Errorf("%d %v %.200s, want %d", rec.Code, rec.Header(), rec.Body, c.want)
			}
			if c.unread && tool.reads != 0 {
				t.Error("the box was read for a picture that could not be served")
			}
		})
	}
}

// Pictures wait for each other, a few at a time, and one whose page left reads nothing.
func TestApprovalFileWaitsItsTurn(t *testing.T) {
	picture := encoded(t, func(b *bytes.Buffer, m image.Image) error { return png.Encode(b, m) })
	tool := &binderTool{name: "mail__send_message", now: [][]byte{picture}}
	s, _, token := filesServer(t, tool, picture)
	for range cap(picturePlaces) {
		picturePlaces <- struct{}{}
	}
	ctx, leave := context.WithCancel(t.Context())
	leave()
	rec := httptest.NewRecorder()
	s.Mux().ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/approvals/"+token+"/files/0", nil))
	if tool.reads != 0 || rec.Code != http.StatusServiceUnavailable {
		t.Errorf("%d reads, %d; want none while the others are read", tool.reads, rec.Code)
	}
	for range cap(picturePlaces) {
		<-picturePlaces
	}
	if rec := getFile(s, token, "0"); rec.Code != http.StatusOK || len(picturePlaces) != 0 {
		t.Errorf("%d with %d places taken, want it served and its place given back", rec.Code, len(picturePlaces))
	}
}

// The wait for a place lasts as long as the request does: the limit of a read is not spent on it.
func TestAPictureWaitsLongerThanItsRead(t *testing.T) {
	picture := encoded(t, func(b *bytes.Buffer, m image.Image) error { return png.Encode(b, m) })
	s, _, token := filesServer(t, &binderTool{name: "mail__send_message", now: [][]byte{picture}}, picture)
	before := pictureReadTimeout
	pictureReadTimeout = 500 * time.Millisecond
	t.Cleanup(func() { pictureReadTimeout = before })
	for range cap(picturePlaces) {
		picturePlaces <- struct{}{}
	}
	taken := cap(picturePlaces)
	defer func() {
		for range taken {
			<-picturePlaces
		}
	}()
	ask := func(ctx context.Context) chan int {
		code := make(chan int, 1)
		go func() {
			rec := httptest.NewRecorder()
			s.Mux().ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/approvals/"+token+"/files/0", nil))
			code <- rec.Code
		}()
		return code
	}

	ctx, leave := context.WithCancel(t.Context())
	left, waiting := ask(ctx), ask(t.Context())
	time.Sleep(2 * pictureReadTimeout)
	if len(left) != 0 || len(waiting) != 0 {
		t.Fatal("a request gave up its wait while its page was still there")
	}
	leave()
	if code := <-left; code != http.StatusServiceUnavailable {
		t.Errorf("%d for a page that left, want 503", code)
	}
	<-picturePlaces
	taken--
	if code := <-waiting; code != http.StatusOK {
		t.Errorf("%d once a place was free, want it served", code)
	}
}

func heavyPicture(t *testing.T) []byte {
	t.Helper()
	picture := encoded(t, func(b *bytes.Buffer, m image.Image) error { return png.Encode(b, m) })
	return append(picture, make([]byte, mcp.MaxFileBytes-len(picture))...)
}

// Whatever a call can send, its card can draw: the photo of a phone is over ten megabytes.
func TestApprovalFileServesTheHeaviestPicture(t *testing.T) {
	heavy := heavyPicture(t)
	s, _, token := filesServer(t, &binderTool{name: "mail__send_message", now: [][]byte{heavy}}, heavy)
	if rec := getFile(s, token, "0"); rec.Code != http.StatusOK || rec.Body.Len() != len(heavy) {
		t.Errorf("%d, %d bytes; want all %d", rec.Code, rec.Body.Len(), len(heavy))
	}
}

// A picture keeps its place until it has left, and a phone that stopped reading does not keep it for good.
func TestAPhoneThatStopsReadingGivesThePlaceBack(t *testing.T) {
	heavy := heavyPicture(t)
	s, _, token := filesServer(t, &binderTool{name: "mail__send_message", now: [][]byte{heavy}}, heavy)
	before := pictureWriteTimeout
	pictureWriteTimeout = 2 * time.Second
	t.Cleanup(func() { pictureWriteTimeout = before })
	srv := httptest.NewServer(s.Mux())
	t.Cleanup(srv.Close)

	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	asked := time.Now()
	if _, err := fmt.Fprintf(conn, "GET /api/approvals/%s/files/0 HTTP/1.1\r\nHost: aura\r\n\r\n", token); err != nil {
		t.Fatal(err)
	}
	// A first byte read: the picture is on its way.
	if _, err := conn.Read(make([]byte, 1)); err != nil || len(picturePlaces) != 1 {
		t.Fatalf("%v, with %d places taken; want the picture to keep its own while it is written", err, len(picturePlaces))
	}
	waitFor(t, "the place to come back", func() bool { return len(picturePlaces) == 0 })
	if held := time.Since(asked); held < pictureWriteTimeout {
		t.Errorf("the place came back after %v, with the picture still to leave", held)
	}
}
