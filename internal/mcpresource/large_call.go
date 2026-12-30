package mcpresource

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

// LargeCall is the one tool whose arguments may be longer than those of the others, because they carry a
// file. How many of them are read at one time bounds the memory they take: the rest wait, having sent no more
// than any call may.
type LargeCall struct {
	Tool    string
	MaxBody int64
	AtOnce  int
}

// largeBodyPatience is how long a large body may take to arrive.
const largeBodyPatience = time.Minute

// largeCallHandler hands next a body of at most maxBody bytes, or of large.MaxBody when it is a call of that
// tool.
func largeCallHandler(maxBody int64, large LargeCall, next http.Handler) http.Handler {
	turns := make(chan struct{}, large.AtOnce)
	return http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.Body == nil {
			next.ServeHTTP(w, request)
			return
		}
		sent := request.Body
		body, err := io.ReadAll(io.LimitReader(sent, maxBody+1))
		if err != nil {
			http.Error(w, "cannot read request body", http.StatusBadRequest)
			return
		}
		if int64(len(body)) > maxBody {
			select {
			case turns <- struct{}{}:
				defer func() { <-turns }()
			case <-request.Context().Done():
				return
			}
			request.Body = struct {
				io.Reader
				io.Closer
			}{io.MultiReader(bytes.NewReader(body), sent), sent}
			// Whoever sends slowly must not keep the others waiting. Past the body the deadline goes, or the
			// server would take it for a caller who hung up.
			connection := http.NewResponseController(w)
			_ = connection.SetReadDeadline(time.Now().Add(largeBodyPatience))
			var isRead bool
			if body, isRead = readBody(w, request, large.MaxBody); !isRead {
				return
			}
			_ = connection.SetReadDeadline(time.Time{})
			if !calls(body, large.Tool) {
				http.Error(w, tooLarge, http.StatusRequestEntityTooLarge)
				return
			}
		}
		request.Body = io.NopCloser(bytes.NewReader(body))
		next.ServeHTTP(w, request)
	})
}

// calls tells whether a body is one call of that tool.
func calls(body []byte, tool string) bool {
	var call struct {
		Method string `json:"method"`
		Params struct {
			Name string `json:"name"`
		} `json:"params"`
	}
	return json.Unmarshal(body, &call) == nil && call.Method == "tools/call" && call.Params.Name == tool
}
