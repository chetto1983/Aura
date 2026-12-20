package agui

import (
	"io"
	"net/http"
)

// readCappedBody reads the request body bounded by maxRunBodyBytes (T-12-12 DoS guard) so a hostile
// oversized body can't exhaust memory. A read failure is a sanitized 400.
func readCappedBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRunBodyBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "request body too large"})
		return nil, false
	}
	return body, true
}
