package usersandbox

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/client"
)

// A caller's deadline ends a plain Exec's process too, not only a streamed one: the card's
// picture relies on it for a relay that hangs.
func TestExecDeadlineKillsTheProcessGroup(t *testing.T) {
	var mu sync.Mutex
	var commands []string
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/containers/box/exec"):
			var body struct{ Cmd []string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			commands = append(commands, strings.Join(body.Cmd, " "))
			id := "job"
			if len(commands) > 1 {
				id = "kill"
			}
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"Id":"`+id+`"}`)
		case strings.HasSuffix(r.URL.Path, "/exec/job/start"):
			// The attach of a process that says nothing and never ends.
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				return
			}
			defer func() { _ = conn.Close() }()
			_, _ = io.WriteString(conn, "HTTP/1.1 101 UPGRADED\r\nContent-Type: application/vnd.docker.raw-stream\r\n"+
				"Connection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
			<-release
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"Running":false,"ExitCode":0}`)
		}
	}))
	defer server.Close()
	defer close(release)
	cli, err := client.New(client.WithHost("tcp://"+strings.TrimPrefix(server.URL, "http://")), client.WithAPIVersion("1.51"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cli.Close() }()

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	_, err = NewDockerBackend(cli, "unused", Resources{}).Exec(ctx, BoxHandle{ContainerID: "box"}, ExecRequest{Command: "sleep 30"})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Exec = %v, want the deadline", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(commands) != 2 || !strings.Contains(commands[1], "kill") || !strings.Contains(commands[1], ".aura-exec-") {
		t.Fatalf("after the deadline the box was asked to run %q, want the job's process group killed", commands)
	}
}
