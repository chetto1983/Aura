//go:build db_integration || crm_oracle

package crmtest

import (
	"bytes"
	"cmp"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/objectstore"
)

// Links are the queries of the signed links answered so far, by the path each signs: the last one of each.
// A recorded step writes them `?expires=<expires>&signature=<signature>` after that path, in its call or in a
// text it sends, and `<another signature>` is one with a character changed.
type Links map[string][2]string

var (
	signedLink = regexp.MustCompile(`https?://[^/"\s]+(/[^?"\s]+)\?expires=(\d+)(?:&amp;|&)signature=([0-9a-f]{64})`)
	linkToFill = regexp.MustCompile(`(/(?:media|mcp/uploads)/[^?"\s]+)(\?(?:<[^>]*>|[^"\s)<])*)`)
)

// Learn reads the links in an answer.
func (k Links) Learn(answer any) {
	walk(answer, func(text string) string {
		for _, found := range signedLink.FindAllStringSubmatch(text, -1) {
			k[found[1]] = [2]string{found[2], found[3]}
		}
		return text
	})
}

// Fill puts them in the call or in the arguments of a recorded step whose ids are already those of this run.
func (k Links) Fill(t testing.TB, value any) any {
	t.Helper()
	return walk(value, func(text string) string {
		return linkToFill.ReplaceAllStringFunc(text, func(found string) string {
			path, query, _ := strings.Cut(found, "?")
			if !strings.Contains(query, "<") {
				return found
			}
			link, known := k[path]
			if !known {
				t.Fatalf("nothing answered has signed %s", path)
			}
			changed := link[1][:63] + map[bool]string{true: "1", false: "0"}[link[1][63:] == "0"]
			return path + "?" + strings.NewReplacer("<expires>", link[0], "<signature>", link[1], "<another signature>", changed).Replace(query)
		})
	})
}

// IsLinkCall tells whether a call is a request on a signed link, which goes without a token.
func IsLinkCall(call string) bool {
	return strings.HasPrefix(call, "PUT /mcp/uploads/") || strings.HasPrefix(call, "GET /media/")
}

// fileHeaders are those of a file's answer that reach the browser (internal/agui/crm_media_api.go).
var fileHeaders = []string{
	"Cache-Control", "Content-Disposition", "Content-Length", "Content-Security-Policy", "Content-Type", "X-Content-Type-Options",
}

// AskLink makes the call on a signed link, and answers it as the recording keeps it: the status and, of a
// file, its headers and its mark.
func AskLink(t testing.TB, base, call string, headers map[string]string, body any) (int, map[string]any) {
	t.Helper()
	method, address, _ := strings.Cut(call, " ")
	var sent []byte
	if method == http.MethodPut {
		sent = SampleMarked(t, body)
	}
	request, err := http.NewRequestWithContext(t.Context(), method, base+address, bytes.NewReader(sent))
	if err != nil {
		t.Fatal(err)
	}
	SetHeaders(request, headers)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("%s: %v", call, err)
	}
	defer func() { _ = response.Body.Close() }()
	content, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("%s: %v", call, err)
	}
	status, _ := json.Marshal(response.StatusCode)
	answer := map[string]any{"status": json.Number(status)}
	if response.StatusCode == http.StatusOK {
		shown := map[string]any{}
		for _, name := range fileHeaders {
			if value := response.Header.Get(name); value != "" {
				shown[name] = value
			}
		}
		answer["headers"], answer["body"] = shown, SampleMark(content)
	}
	return response.StatusCode, answer
}

// SetHeaders puts the headers of a recorded step on a request. Go sends the Host it finds elsewhere.
func SetHeaders(request *http.Request, headers map[string]string) {
	for name, value := range headers {
		if name == "Host" {
			request.Host = value
			continue
		}
		request.Header.Set(name, value)
	}
}

// Bucket is where the files are, as in compose.yaml.
const Bucket = "aura-crm"

// Object is a file in the bucket.
type Object struct {
	Size int64
	Type string
}

// TakeBucket reads what the bucket holds, by key.
func TakeBucket(t testing.TB, store objectstore.Store, bucket string) map[string]Object {
	t.Helper()
	listed, err := store.List(t.Context(), objectstore.ListRequest{Bucket: bucket})
	if err != nil {
		t.Fatalf("list the bucket: %v", err)
	}
	held := make(map[string]Object, len(listed))
	for _, one := range listed {
		read, err := store.Head(t.Context(), one.Ref)
		if err != nil {
			t.Fatalf("read %s: %v", one.Ref.Key, err)
		}
		held[one.Ref.Key] = Object{Size: read.SizeBytes, Type: read.MIMEType}
	}
	return held
}

// ObjectChange is one file that a step put in the bucket or took from it.
type ObjectChange struct {
	Change string `json:"change"`
	Key    string `json:"key"`
	Size   int64  `json:"size"`
	Type   string `json:"type"`
}

// BucketChanges says what differs between two readings of the bucket. The rows are marked before it, so that
// a file's uuid has the number it has there.
func BucketChanges(before, after map[string]Object, names *Names) []ObjectChange {
	var found []ObjectChange
	note := func(change, key string, one Object) {
		found = append(found, ObjectChange{change, names.Mark(key).(string), one.Size, one.Type})
	}
	for key, one := range after {
		if was, there := before[key]; !there {
			note(Created, key, one)
		} else if was != one {
			note(Altered, key, one)
		}
	}
	for key, one := range before {
		if _, there := after[key]; !there {
			note(Deleted, key, one)
		}
	}
	slices.SortFunc(found, func(a, b ObjectChange) int { return cmp.Or(cmp.Compare(a.Key, b.Key), cmp.Compare(a.Change, b.Change)) })
	return found
}
