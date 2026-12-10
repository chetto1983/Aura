package agui

import (
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/redact"
)

// crmMediaMaxBytes is Relaticle's own upload limit (10240 KB), so no file it stores is cut.
const crmMediaMaxBytes = 10 << 20

// crmMediaHeaders are Relaticle's answer headers the browser needs: the file's type, its download
// name, and the sandboxing that keeps a served file from running as a page.
var crmMediaHeaders = []string{
	"Content-Type", "Content-Disposition", "Cache-Control", "Content-Security-Policy", "X-Content-Type-Options",
}

var (
	crmMediaUUID      = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	crmMediaExpires   = regexp.MustCompile(`^[0-9]{1,12}$`)
	crmMediaSignature = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// crmMedia opens a file a CRM rich text references. Relaticle answers a read with links signed
// for the address the MCP call reached, valid 30 minutes (prd.md §13, 2026-12-10): an address the
// browser cannot reach in Compose. The daemon reaches that same address, so it forwards the signed
// request unchanged. The signature is Relaticle's own access check; the route adds the session.
type crmMedia struct {
	base   string
	links  *regexp.Regexp
	client *http.Client
}

// SetCRMMedia points the media route at the CRM base the MCP calls use; empty leaves links as
// Relaticle wrote them and the route at 503.
func (s *Server) SetCRMMedia(base string) {
	base = strings.TrimRight(base, "/")
	if base == "" {
		s.crmMedia = nil
		return
	}
	s.crmMedia = &crmMedia{
		base: base,
		// A signed read link only: a stable /media/<uuid> link is what a write keeps, and stays.
		links: regexp.MustCompile(regexp.QuoteMeta(base) +
			`/media/([0-9a-f-]{36})\?expires=([0-9]+)(&amp;|&)signature=([0-9a-f]{64})`),
		client: &http.Client{
			Timeout: 60 * time.Second,
			// The sidecar is a fixed host: a redirect is not followed anywhere.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// rewrite points every signed link in a CRM answer at the daemon's route, byte for byte, so the
// key order and the separator Relaticle wrote (&amp; in HTML, & elsewhere) stay as they were.
func (m *crmMedia) rewrite(body []byte) []byte {
	if m == nil {
		return body
	}
	return m.links.ReplaceAll(body, []byte(crmBase+"/media/${1}?expires=${2}${3}signature=${4}"))
}

func (s *Server) handleCRMMedia(w http.ResponseWriter, r *http.Request) {
	m := s.crmMedia
	if m == nil {
		writeJSONStatus(w, http.StatusServiceUnavailable, map[string]string{"error": "crm_unavailable"})
		return
	}
	uuid, query := r.PathValue("uuid"), r.URL.Query()
	expires, signature := query.Get("expires"), query.Get("signature")
	if !crmMediaUUID.MatchString(uuid) || !crmMediaExpires.MatchString(expires) || !crmMediaSignature.MatchString(signature) {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_media"})
		return
	}
	// Only the two signed parameters travel: Relaticle refuses a link with any other.
	target := m.base + "/media/" + uuid + "?expires=" + expires + "&signature=" + signature
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil) //nolint:gosec // G704: the CRM sidecar's fixed base; uuid and query pattern-checked.
	if err != nil {
		writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": "crm_unreachable"})
		return
	}
	resp, err := m.client.Do(req) //nolint:gosec // G704: the CRM sidecar's fixed base.
	if err != nil {
		slog.Warn("crm: media fetch failed", "err", redact.Line(err.Error()))
		writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": "crm_unreachable"})
		return
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusForbidden:
		// Relaticle's signed middleware: the link expired (30 minutes) or was altered.
		writeJSONStatus(w, http.StatusForbidden, map[string]string{"error": "crm_media_expired"})
	case resp.StatusCode == http.StatusNotFound:
		writeJSONStatus(w, http.StatusNotFound, map[string]string{"error": "not_found"})
	case resp.StatusCode != http.StatusOK:
		slog.Warn("crm: media answered", "status", resp.StatusCode)
		writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": "crm_unreachable"})
	case resp.ContentLength > crmMediaMaxBytes:
		writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": "crm_media_too_large"})
	default:
		for _, name := range crmMediaHeaders {
			if value := resp.Header.Get(name); value != "" {
				w.Header().Set(name, value)
			}
		}
		if resp.ContentLength >= 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.Copy(w, io.LimitReader(resp.Body, crmMediaMaxBytes))
	}
}
