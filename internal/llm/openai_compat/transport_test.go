package openai_compat

import (
	"net/http"
	"testing"
	"time"
)

func TestModelClientsKeepAndCheckTheirConnection(t *testing.T) {
	t.Parallel()
	cfg := testConfig("https://openrouter.ai/api/v1")
	cfg.ConnectTimeoutSec = 7
	for name, hc := range map[string]*http.Client{"New": New(cfg).httpClient, "NewCredentialHTTPClient": NewCredentialHTTPClient(7)} {
		transport := hc.Transport.(*http.Transport)
		if transport.DisableKeepAlives || transport.IdleConnTimeout != 90*time.Second || transport.TLSHandshakeTimeout != 7*time.Second || !transport.ForceAttemptHTTP2 {
			t.Errorf("%s: keep-alives off %v, idle %s, handshake %s, HTTP/2 %v", name, transport.DisableKeepAlives, transport.IdleConnTimeout, transport.TLSHandshakeTimeout, transport.ForceAttemptHTTP2)
		}
		h2 := transport.HTTP2
		if h2 == nil {
			t.Errorf("%s: no HTTP/2 health check", name)
			continue
		}
		if h2.SendPingTimeout != 15*time.Second || h2.PingTimeout != 10*time.Second || h2.WriteByteTimeout != 15*time.Second {
			t.Errorf("%s: ping after %s, lost after %s, write %s", name, h2.SendPingTimeout, h2.PingTimeout, h2.WriteByteTimeout)
		}
	}
}
