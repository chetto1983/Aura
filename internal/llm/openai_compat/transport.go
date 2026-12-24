package openai_compat

import (
	"net"
	"net/http"
	"time"
)

// newModelTransport keeps the connection to the model open and pings it. On the lab VM
// (2026-12-24) a new connection sometimes went silent for good while the NAT in between still
// acknowledged its TCP keep-alives; only the peer that holds the TLS session can answer an
// HTTP/2 PING. A plain http:// route has no HTTP/2, so it gets the reuse without the check.
func newModelTransport(connectTimeoutSec int) *http.Transport {
	connectTimeout := time.Duration(connectTimeoutSec) * time.Second
	return &http.Transport{
		DialContext:         (&net.Dialer{Timeout: connectTimeout}).DialContext,
		TLSHandshakeTimeout: connectTimeout,
		IdleConnTimeout:     90 * time.Second,
		// net/http turns HTTP/2 off next to a custom DialContext unless it is asked for.
		ForceAttemptHTTP2: true,
		HTTP2: &http.HTTP2Config{
			SendPingTimeout:  15 * time.Second,
			PingTimeout:      10 * time.Second,
			WriteByteTimeout: 15 * time.Second,
		},
	}
}
