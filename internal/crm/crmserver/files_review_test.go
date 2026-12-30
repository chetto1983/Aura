//go:build db_integration

package crmserver_test

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/crm"
	"github.com/chetto1983/aura/internal/crm/crmserver"
	"github.com/chetto1983/aura/internal/objectstore"
)

// A text is stored whole, so a change that sends it again without a file's link loses the file.
func TestTheUpdateToolsSayHowAFileIsKept(t *testing.T) {
	t.Parallel()
	s, recording, _ := openService(t)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint:   s.url + "/mcp",
		HTTPClient: &http.Client{Transport: bearer(s.tokens[recording.People[0].Email])},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	listed, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	updates := 0
	for _, tool := range listed.Tools {
		if !strings.HasPrefix(tool.Name, "update-") {
			continue
		}
		updates++
		if !strings.Contains(tool.Description, "A text sent again keeps each file's link as `[name](address)`, or the file is lost.") {
			t.Errorf("%s does not say it: %s", tool.Name, tool.Description)
		}
	}
	if updates != 5 {
		t.Errorf("%d update tools", updates)
	}
}

type unread struct{ t *testing.T }

func (u unread) Read([]byte) (int, error) {
	u.t.Error("the body of an upload that nobody awaits is read")
	return 0, io.EOF
}

func TestABodyThatNobodyAwaitsIsNotRead(t *testing.T) {
	t.Parallel()
	f := newFiling(t, objectstore.NewFake())
	announced := f.announce("uno.pdf")
	if status, said := f.send(announced.URL, sampleOf(t, "pdf")); status != http.StatusNoContent {
		t.Fatalf("%d %s", status, said)
	}
	for _, uploadID := range []string{announced.UploadID, "0a000000-0000-4000-8000-000000000001.pdf"} {
		if err := f.store.ReceiveFile(t.Context(), uploadID, unread{t}); !errors.Is(err, crm.ErrFileGone) {
			t.Errorf("%s: %v", uploadID, err)
		}
	}
}

// takeLog keeps what the process logs until the test ends.
func takeLog(t *testing.T) func() string {
	var log bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return log.String
}

func TestAFileThatStopsHalfwayIsNoFailureOfTheCRM(t *testing.T) {
	t.Run("a sender that stops", func(t *testing.T) {
		cutShort(t, func(sender *net.TCPConn) error { return sender.CloseWrite() })
	})
	t.Run("a sender that is too slow", func(t *testing.T) {
		was := *crmserver.UploadPatience
		*crmserver.UploadPatience = 200 * time.Millisecond
		t.Cleanup(func() { *crmserver.UploadPatience = was })
		cutShort(t, func(*net.TCPConn) error { return nil })
	})
}

// cutShort sends the first bytes of a file, does then, and reads what is answered.
func cutShort(t *testing.T, then func(*net.TCPConn) error) {
	t.Helper()
	said := takeLog(t)
	f := newFiling(t, objectstore.NewFake())
	announced := f.announce("uno.pdf")
	to, err := url.Parse(announced.URL)
	if err != nil {
		t.Fatal(err)
	}
	connection, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", strings.TrimPrefix(f.url, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = connection.Close() }()
	content := sampleOf(t, "pdf")
	_, err = io.WriteString(connection, "PUT "+to.RequestURI()+" HTTP/1.1\r\nHost: crm.test\r\nContent-Length: "+
		strconv.Itoa(len(content))+"\r\n\r\n"+string(content[:20]))
	if err != nil {
		t.Fatal(err)
	}
	if err := then(connection.(*net.TCPConn)); err != nil {
		t.Fatal(err)
	}
	if err := connection.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	response, err := http.ReadResponse(bufio.NewReader(connection), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusRequestTimeout || !strings.Contains(string(body), "Il file non è arrivato intero: riprova.") {
		t.Errorf("%d %s", response.StatusCode, body)
	}
	if strings.Contains(said(), "level=ERROR") {
		t.Errorf("the log:\n%s", said())
	}
	// The link is still good.
	if status, answered := f.send(announced.URL, content); status != http.StatusNoContent {
		t.Errorf("sent again: %d %s", status, answered)
	}
}

func TestAFileThatNeverArrivedHasItsOwnWords(t *testing.T) {
	t.Parallel()
	f := newFiling(t, objectstore.NewFake())
	linkTo := func(uploadID string) string {
		id, _, _ := strings.Cut(uploadID, ".")
		return noteWith(t, "[qui](http://crm.test/media/"+id+")")
	}
	never := f.announce("mai.pdf")
	refused := f.announce("pagina.pdf")
	if status, said := f.send(refused.URL, []byte("<html>")); status != http.StatusNoContent {
		t.Fatalf("%d %s", status, said)
	}
	const own, theirs = "non è arrivato o è stato rifiutato: caricalo di nuovo.", "di un'altra persona"
	// Their first call gives a person their place, which is no part of what a refusal leaves.
	f.as(f.colleague).ok("list-notes-tool", "{}")
	for _, upload := range []string{never.UploadID, refused.UploadID} {
		f.refused("create-note-tool", linkTo(upload), own)
		f.as(f.colleague).refused("create-note-tool", linkTo(upload), theirs)
	}
}

// A text that our reader refuses, here for its length, is kept when the cockpit sends it back as it read it:
// with its own addresses for the files, and their signatures.
func TestARefusedTextWithAFileSentBackStays(t *testing.T) {
	t.Parallel()
	f := newFiling(t, objectstore.NewFake())
	file, picture := f.upload("uno.pdf", sampleOf(t, "pdf")), f.upload("due.png", sampleOf(t, "png"))
	note := f.made("create-note-tool", noteWith(t, file.Markdown+"\n\n"+picture.Markdown))
	const text = "SELECT text_value FROM custom_field_values WHERE entity_id = $1 AND text_value IS NOT NULL"
	f.run(`UPDATE custom_field_values SET text_value = text_value || '<p>' || repeat('a', 200001) || '</p>'
		WHERE entity_id = $1 AND text_value IS NOT NULL`, note)
	stored := f.one(text, note)

	sentBack := strings.ReplaceAll(f.shown(note), f.url+"/media/", "https://cockpit.test/api/crm/media/")
	if !strings.Contains(sentBack, "https://cockpit.test/api/crm/media/"+file.ID+"?expires=") {
		t.Fatalf("the note shows no signed link: %.300s", sentBack)
	}
	f.ok("update-note-tool", bodyOf(t, note, sentBack))
	if now := f.one(text, note); now != stored {
		t.Errorf("the stored text changed: %.300s", now)
	}
	if owner := f.owner(file); owner != "note "+note+" attachments" {
		t.Errorf("the file is of %s", owner)
	}
	f.refused("update-note-tool", bodyOf(t, note, sentBack+"<p>altro</p>"), "troppo lungo")
}
