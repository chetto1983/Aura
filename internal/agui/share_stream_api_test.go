package agui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/objectstore"
	"github.com/chetto1983/aura/internal/share"
	"github.com/google/uuid"
)

const (
	streamShareToken  = "public-token"
	streamShareID     = "0199a000-0000-7000-8000-00000000000a"
	streamVideoID     = "0199a000-0000-7000-8000-0000000000b1"
	streamDocID       = "0199a000-0000-7000-8000-0000000000b2"
	streamAudioID     = "0199a000-0000-7000-8000-0000000000b3"
	renderPageID      = "0199a000-0000-7000-8000-0000000000b4"
	renderGoneID      = "0199a000-0000-7000-8000-0000000000b5"
	streamShareBucket = "share-bucket"
)

var errShareMiss = errors.New("share not found")

// streamShareService resolves one public token and one internal share id to a snapshot holding
// a clip and a text file, and serves their bytes from a recording store under the share keys.
// Methods the artifact routes never call are left to the embedded nil interface.
type streamShareService struct {
	ShareService
	snap    share.Snapshot
	link    share.Link
	objects *rangeRecordingStore
}

func (f *streamShareService) ResolveByToken(_ context.Context, token string) (share.Snapshot, share.Link, error) {
	if token != streamShareToken {
		return share.Snapshot{}, share.Link{}, errShareMiss
	}
	return f.snap, f.link, nil
}

func (f *streamShareService) ResolveInternal(_ context.Context, shareID, _ string) (share.Snapshot, share.Link, error) {
	if shareID != streamShareID {
		return share.Snapshot{}, share.Link{}, errShareMiss
	}
	return f.snap, f.link, nil
}

func (f *streamShareService) OpenArtifact(ctx context.Context, shareID, snapshotID uuid.UUID, assetID string) (io.ReadCloser, error) {
	ref, err := objectstore.ShareArtifactRef(streamShareBucket, shareID, snapshotID, assetID)
	if err != nil {
		return nil, err
	}
	body, _, err := f.objects.Get(ctx, ref)
	return body, err
}

func (f *streamShareService) OpenArtifactSeekable(ctx context.Context, shareID, snapshotID uuid.UUID, assetID string) (*objectstore.SeekableObject, error) {
	ref, err := objectstore.ShareArtifactRef(streamShareBucket, shareID, snapshotID, assetID)
	if err != nil {
		return nil, err
	}
	return objectstore.OpenSeekableObject(ctx, f.objects, ref)
}

func streamShareRef(t *testing.T, link share.Link, assetID string) objectstore.ObjectRef {
	t.Helper()
	ref, err := objectstore.ShareArtifactRef(streamShareBucket, link.ID, link.SnapshotID, assetID)
	if err != nil {
		t.Fatalf("share artifact ref: %v", err)
	}
	return ref
}

var streamShareLink = share.Link{ID: uuid.MustParse(streamShareID), SnapshotID: uuid.MustParse("0199a000-0000-7000-8000-0000000000c1")}

func newShareStreamRig(t *testing.T) (*Server, *rangeRecordingStore) {
	t.Helper()
	link := streamShareLink
	store := newRangeRecordingStore(t, streamShareRef(t, link, streamVideoID), streamClip())
	doc := []byte("shared notes")
	if _, err := store.Put(context.Background(), streamShareRef(t, link, streamDocID), bytes.NewReader(doc), objectstore.PutOptions{}); err != nil {
		t.Fatalf("seed doc: %v", err)
	}
	if _, err := store.Put(context.Background(), streamShareRef(t, link, streamAudioID), bytes.NewReader(streamClip()), objectstore.PutOptions{Size: streamClipSize}); err != nil {
		t.Fatalf("seed audio: %v", err)
	}
	if _, err := store.Put(context.Background(), streamShareRef(t, link, renderPageID), strings.NewReader(sharedPage), objectstore.PutOptions{}); err != nil {
		t.Fatalf("seed page: %v", err)
	}
	svc := &streamShareService{
		snap: share.Snapshot{Artifacts: []share.SnapshotArtifact{
			{AssetID: streamVideoID, FileName: "clip.mp4", MIMEType: "video/mp4", SizeBytes: streamClipSize},
			{AssetID: streamDocID, FileName: "notes.txt", MIMEType: "text/plain", SizeBytes: int64(len(doc))},
			{AssetID: streamAudioID, FileName: "recording.webm", MIMEType: "audio/webm;codecs=opus", SizeBytes: streamClipSize},
			{AssetID: renderPageID, FileName: "kpi.html", MIMEType: "text/html", SizeBytes: int64(len(sharedPage))},
			{AssetID: renderGoneID, FileName: "gone.html", MIMEType: "text/html"},
		}},
		link:    link,
		objects: store,
	}
	s := NewServer(&scriptedRunner{}, &fakeConvStore{}, ServerConfig{})
	s.SetShareService(svc)
	return s, store
}

func TestShareStreamAudioRangeAndScope(t *testing.T) {
	for _, tier := range shareTiers() {
		t.Run(tier.name, func(t *testing.T) {
			s, store := newShareStreamRig(t)
			path := tier.asset(streamAudioID) + "/stream"
			rec := streamRequest(s, http.MethodGet, path, tier.principal, rangeHeader("bytes=2-5"))
			if rec.Code != http.StatusPartialContent || rec.Header().Get("Content-Range") != "bytes 2-5/2048" || rec.Header().Get("Content-Type") != "audio/webm" || rec.Header().Get("X-Content-Type-Options") != "nosniff" || !bytes.Equal(rec.Body.Bytes(), streamClip()[2:6]) {
				t.Fatalf("audio range: status=%d headers=%v body=%v", rec.Code, rec.Header(), rec.Body.Bytes())
			}
			if store.heads != 1 || len(store.offsets) != 1 || store.offsets[0] != 2 {
				t.Fatalf("store calls: heads=%d offsets=%v", store.heads, store.offsets)
			}
			if rec := streamRequest(s, http.MethodHead, path, tier.principal, nil); rec.Code != http.StatusOK || rec.Header().Get("Content-Length") != "2048" || rec.Body.Len() != 0 {
				t.Fatalf("audio HEAD = %d, headers=%v body=%d", rec.Code, rec.Header(), rec.Body.Len())
			}
			if rec := streamRequest(s, http.MethodGet, path, tier.principal, rangeHeader("bytes=999999-")); rec.Code != http.StatusRequestedRangeNotSatisfiable || rec.Header().Get("Content-Range") != "bytes */2048" {
				t.Fatalf("invalid range = %d, headers=%v", rec.Code, rec.Header())
			}
			if rec := streamRequest(s, http.MethodGet, tier.asset("0199a000-0000-7000-8000-0000000000ff")+"/stream", tier.principal, nil); rec.Code != http.StatusNotFound {
				t.Fatalf("foreign asset = %d, want 404", rec.Code)
			}
		})
	}
}

// sharedPage is over the 256 KiB the source viewer stops at, as every page Aura makes with its
// libraries inside is.
var sharedPage = `<html><head><base href="https://evil.test/"></head><body><p>ciao</p><script>var pad="` +
	strings.Repeat("a", 300<<10) + `"</script></body></html>`

func TestShareRenderServesTheSealedPageOnBothTiers(t *testing.T) {
	for _, tier := range shareTiers() {
		t.Run(tier.name, func(t *testing.T) {
			s, _ := newShareStreamRig(t)
			rec := streamRequest(s, http.MethodGet, tier.asset(renderPageID)+"/render?annotate=1", tier.principal, nil)
			if rec.Code != http.StatusOK || rec.Header().Get("Content-Security-Policy") != artifactRenderCSP() ||
				rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("render: status=%d headers=%v", rec.Code, rec.Header())
			}
			body := rec.Body.String()
			if !strings.Contains(body, "<p>ciao</p>") || len(body) < len(sharedPage)-100 || strings.Contains(body, "evil.test") {
				t.Fatalf("the page came back cut or not scrubbed: %d bytes of %d", len(body), len(sharedPage))
			}
			if strings.Contains(body, "aura-annotate") {
				t.Fatal("a shared page carries the pin picker")
			}
			alone := http.Header{"Sec-Fetch-Dest": {"document"}}
			if got := streamRequest(s, http.MethodGet, tier.asset(renderPageID)+"/render", tier.principal, alone).Code; got != http.StatusForbidden {
				t.Fatalf("opened alone in a tab = %d, want 403", got)
			}
			framed := http.Header{"Sec-Fetch-Dest": {"iframe"}}
			if got := streamRequest(s, http.MethodGet, tier.asset(renderPageID)+"/render", tier.principal, framed).Code; got != http.StatusOK {
				t.Fatalf("framed = %d, want 200", got)
			}
			for _, refused := range []struct {
				name, assetID string
				want          int
			}{
				{"not a page", streamDocID, http.StatusUnsupportedMediaType},
				{"not in this snapshot", "0199a000-0000-7000-8000-0000000000ff", http.StatusNotFound},
				{"its bytes are gone", renderGoneID, http.StatusNotFound},
			} {
				if got := streamRequest(s, http.MethodGet, tier.asset(refused.assetID)+"/render", tier.principal, nil).Code; got != refused.want {
					t.Fatalf("%s = %d, want %d", refused.name, got, refused.want)
				}
			}
		})
	}

	s, _ := newShareStreamRig(t)
	if got := streamRequest(s, http.MethodGet, "/s/wrong/asset/"+renderPageID+"/render", "", nil).Code; got != http.StatusNotFound {
		t.Fatalf("unknown token = %d, want 404", got)
	}
	if got := streamRequest(s, http.MethodGet, "/api/shares/"+streamShareID+"/asset/"+renderPageID+"/render", "", nil).Code; got != http.StatusUnauthorized {
		t.Fatalf("internal link with no session = %d, want 401", got)
	}
}

type shareTier struct {
	name      string
	principal string
	asset     func(assetID string) string
}

func shareTiers() []shareTier {
	return []shareTier{
		{"public", "", func(assetID string) string { return "/s/" + streamShareToken + "/asset/" + assetID }},
		{"internal", assetAPIIdentityID, func(assetID string) string { return "/api/shares/" + streamShareID + "/asset/" + assetID }},
	}
}

func TestShareStreamServesRangesInlineOnBothTiers(t *testing.T) {
	for _, tier := range shareTiers() {
		for _, tc := range rangeCases() {
			t.Run(tier.name+"/"+tc.name, func(t *testing.T) {
				s, store := newShareStreamRig(t)
				rec := streamRequest(s, http.MethodGet, tier.asset(streamVideoID)+"/stream", tier.principal, tc.header)
				assertRangeResponse(t, tc, rec, store, "video/mp4")
			})
		}
	}
}

func TestShareStreamRefusesWithoutTouchingTheStore(t *testing.T) {
	for _, tier := range shareTiers() {
		for _, tc := range []struct {
			name   string
			path   string
			status int
		}{
			{"asset outside the snapshot", tier.asset("0199a000-0000-7000-8000-0000000000ff") + "/stream", http.StatusNotFound},
			{"artifact that is not a video", tier.asset(streamDocID) + "/stream", http.StatusUnsupportedMediaType},
		} {
			t.Run(tier.name+"/"+tc.name, func(t *testing.T) {
				s, store := newShareStreamRig(t)
				rec := streamRequest(s, http.MethodGet, tc.path, tier.principal, rangeHeader("bytes=0-1"))
				if rec.Code != tc.status {
					t.Fatalf("status = %d, want %d", rec.Code, tc.status)
				}
				store.assertUntouched(t)
			})
		}
	}
}

// An unknown token and an unknown internal id answer the same 404 the download routes do.
func TestShareStreamRefusesAnUnresolvedShareLikeDownload(t *testing.T) {
	s, store := newShareStreamRig(t)
	for _, paths := range [][2]string{
		{"/s/wrong-token/asset/" + streamVideoID, ""},
		{"/api/shares/0199a000-0000-7000-8000-0000000000ee/asset/" + streamVideoID, assetAPIIdentityID},
	} {
		stream := streamRequest(s, http.MethodGet, paths[0]+"/stream", paths[1], rangeHeader("bytes=0-1"))
		download := streamRequest(s, http.MethodGet, paths[0], paths[1], nil)
		if stream.Code != http.StatusNotFound || stream.Code != download.Code || stream.Body.String() != download.Body.String() {
			t.Fatalf("%s: stream = %d %q, download = %d %q; want the same 404", paths[0], stream.Code, stream.Body.String(), download.Code, download.Body.String())
		}
	}
	store.assertUntouched(t)
}

// A bundled blob that is gone answers the download route's 404 on GET and HEAD alike, before a
// status line could promise bytes that do not exist.
func TestShareStreamRefusesAMissingBlobLikeDownload(t *testing.T) {
	for _, tier := range shareTiers() {
		t.Run(tier.name, func(t *testing.T) {
			s, store := newShareStreamRig(t)
			if err := store.Delete(context.Background(), streamShareRef(t, streamShareLink, streamVideoID)); err != nil {
				t.Fatal(err)
			}
			download := streamRequest(s, http.MethodGet, tier.asset(streamVideoID), tier.principal, nil)
			for _, method := range []string{http.MethodGet, http.MethodHead} {
				stream := streamRequest(s, method, tier.asset(streamVideoID)+"/stream", tier.principal, rangeHeader("bytes=0-99"))
				if stream.Code != http.StatusNotFound || stream.Code != download.Code || stream.Header().Get("Content-Range") != "" {
					t.Fatalf("%s stream = %d (Content-Range %q), download = %d; want the same plain 404",
						method, stream.Code, stream.Header().Get("Content-Range"), download.Code)
				}
				if method == http.MethodGet && stream.Body.String() != download.Body.String() {
					t.Fatalf("stream body %q, download body %q; want the same", stream.Body.String(), download.Body.String())
				}
			}
			if len(store.offsets) != 0 {
				t.Fatalf("a missing blob was opened at %v", store.offsets)
			}
		})
	}
}

func TestShareStreamLogsAStoreFailureAfterTheStatusLine(t *testing.T) {
	logs := captureWarnings(t)
	s, store := newShareStreamRig(t)
	store.getFromErr = errors.New("garage connection reset")
	rec := streamRequest(s, http.MethodGet, shareTiers()[0].asset(streamVideoID)+"/stream", "", nil)
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Fatalf("status = %d with %d bytes, want the 200 already sent and nothing after it", rec.Code, rec.Body.Len())
	}
	for _, want := range []string{"media stream read failed", "asset_id=" + streamVideoID, "garage connection reset"} {
		if !strings.Contains(logs.String(), want) {
			t.Fatalf("log %q does not contain %q", logs.String(), want)
		}
	}
	if strings.Contains(logs.String(), streamShareToken) {
		t.Fatalf("the public token reached the log: %q", logs.String())
	}
}

func TestShareStreamRequiresAServiceAndTheInternalTierAPrincipal(t *testing.T) {
	bare := NewServer(&scriptedRunner{}, &fakeConvStore{}, ServerConfig{})
	for _, tier := range shareTiers() {
		if rec := streamRequest(bare, http.MethodGet, tier.asset(streamVideoID)+"/stream", tier.principal, nil); rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s without a share service = %d, want 503", tier.name, rec.Code)
		}
	}
	s, _ := newShareStreamRig(t)
	if rec := streamRequest(s, http.MethodGet, "/api/shares/"+streamShareID+"/asset/"+streamVideoID+"/stream", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("internal stream without a principal = %d, want 401", rec.Code)
	}
}

// The download routes keep their inert attachment for every artifact, video included: streaming
// lives on its own sibling route and changes nothing here.
func TestShareDownloadStaysAnInertAttachmentOnBothTiers(t *testing.T) {
	for _, tier := range shareTiers() {
		t.Run(tier.name, func(t *testing.T) {
			s, _ := newShareStreamRig(t)
			rec := streamRequest(s, http.MethodGet, tier.asset(streamVideoID), tier.principal, rangeHeader("bytes=0-99"))
			if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), streamClip()) {
				t.Fatalf("download = %d with %d bytes, want 200 and the whole clip", rec.Code, rec.Body.Len())
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/octet-stream" {
				t.Fatalf("Content-Type = %q, want application/octet-stream", ct)
			}
			if cd := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment;") {
				t.Fatalf("Content-Disposition = %q, want attachment", cd)
			}
			if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Content-Length") != "2048" {
				t.Fatalf("nosniff = %q, Content-Length = %q", rec.Header().Get("X-Content-Type-Options"), rec.Header().Get("Content-Length"))
			}
			if rec.Header().Get("Accept-Ranges") != "" {
				t.Fatalf("download advertised Accept-Ranges %q", rec.Header().Get("Accept-Ranges"))
			}
		})
	}
}
