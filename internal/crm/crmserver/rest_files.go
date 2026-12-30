package crmserver

// The two routes on signed links: the bytes of a file on their way in, and a file opened. Neither has a token,
// as Aura's daemon calls them (internal/agui/crm_media_api.go): the signature is the permission, and nothing
// is read before it is checked.

import (
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/unicode/norm"

	"github.com/chetto1983/aura/internal/crm"
)

const (
	linkOver    = "Il link non è valido o è scaduto: ricarica la pagina."
	noSuchFile  = "Il file non c'è più."
	uploadTaken = "Questo caricamento è già stato fatto o è scaduto: ricomincia dal file."
	tooHeavy    = "Il file supera 10 MB."
	notWhole    = "Il file non è arrivato intero: riprova."
)

// uploadPatience is how long the bytes of a file may take to arrive.
var uploadPatience = time.Minute

func addFileRoutes(mux *http.ServeMux, store *crm.Store) {
	mux.HandleFunc("PUT /mcp/uploads/{upload}", func(w http.ResponseWriter, r *http.Request) {
		if !signedFor(w, r, store, crm.PurposeUpload) {
			return
		}
		body := &timedBody{Reader: r.Body, connection: http.NewResponseController(w)}
		_ = body.connection.SetReadDeadline(time.Now().Add(uploadPatience))
		if err := store.ReceiveFile(r.Context(), r.PathValue("upload"), body); err != nil {
			// A sender that stops halfway, or is too slow, is no failure of the CRM.
			if body.cut != nil {
				slog.Warn("crm: a file did not arrive whole", "error", body.cut)
				writeMessage(w, http.StatusRequestTimeout, notWhole)
				return
			}
			refuseFile(w, r, err, http.StatusConflict, uploadTaken)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /media/{uuid}", func(w http.ResponseWriter, r *http.Request) {
		if !signedFor(w, r, store, crm.PurposeRead) {
			return
		}
		file, err := store.OpenFile(r.Context(), r.PathValue("uuid"))
		if err != nil {
			refuseFile(w, r, err, http.StatusNotFound, noSuchFile)
			return
		}
		defer func() { _ = file.Body.Close() }()
		disposition := "attachment"
		if file.Shown {
			disposition = "inline"
		}
		header := w.Header()
		header.Set("Content-Type", file.Mime)
		header.Set("Content-Disposition", dispositionOf(disposition, file.Name))
		header.Set("Content-Length", strconv.FormatInt(file.Size, 10))
		// A file never runs as a page of the person who opens it, whatever is in it.
		header.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Cache-Control", "no-store, private")
		if _, err := io.Copy(w, file.Body); err != nil && r.Context().Err() == nil {
			slog.Warn("crm: a file was not sent whole", "error", err)
		}
	})
}

// timedBody takes the deadline off once the body is read to its end: the server would take it for a caller
// who hung up. Of one cut short it stays, or the server would wait for the rest before it answers.
type timedBody struct {
	io.Reader
	connection *http.ResponseController
	// cut is why the body ended before its end, if it did.
	cut error
}

func (b *timedBody) Read(into []byte) (int, error) {
	n, err := b.Reader.Read(into)
	switch {
	case err == io.EOF:
		_ = b.connection.SetReadDeadline(time.Time{})
	case err != nil:
		b.cut = err
	}
	return n, err
}

// signedFor lets through a request whose link was signed for this, and answers the others.
func signedFor(w http.ResponseWriter, r *http.Request, store *crm.Store, purpose string) bool {
	// A query that does not read whole has something else in it.
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err == nil {
		err = store.CheckLink(purpose, r.URL.EscapedPath(), query)
	}
	if err != nil {
		refuseFile(w, r, err, http.StatusForbidden, linkOver)
		return false
	}
	return true
}

// refuseFile answers why a file was not taken or given: with status and message when it is not there or the
// link is not good.
func refuseFile(w http.ResponseWriter, r *http.Request, err error, status int, message string) {
	refused, isSaid := errors.AsType[*crm.InputError](err)
	switch {
	case crm.IsTooHeavy(err):
		writeMessage(w, http.StatusRequestEntityTooLarge, tooHeavy)
	case crm.IsUnavailable(err):
		w.Header().Set("Retry-After", "5")
		writeMessage(w, http.StatusServiceUnavailable, refused.Text)
	case isSaid:
		writeMessage(w, http.StatusUnprocessableEntity, refused.Text)
	case errors.Is(err, crm.ErrFileGone) || status == http.StatusForbidden:
		writeMessage(w, status, message)
	default:
		if r.Context().Err() == nil {
			slog.Error("crm: a file was not served", "method", r.Method, "error", err)
		}
		writeMessage(w, http.StatusInternalServerError, errInternal.Error())
	}
}

// dispositionOf is the header that names a file: once in ASCII, for whoever reads no more, and once as it is.
func dispositionOf(disposition, name string) string {
	plain := strings.NewReplacer("%", "", "‘", "'", "’", "'").Replace(norm.NFD.String(name))
	plain = runes.Remove(runes.Predicate(func(r rune) bool { return r > unicode.MaxASCII })).String(plain)
	written := mime.FormatMediaType(disposition, map[string]string{"filename": plain})
	if plain == name {
		return written
	}
	return written + "; filename*=utf-8''" + strings.ReplaceAll(url.QueryEscape(name), "+", "%20")
}
