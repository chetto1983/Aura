// https-proxy.mjs — a tiny TLS terminator for the Playwright WebKit (mobile-safari)
// E2E project. The cockpit session cookie is `__Host-aura_session; Secure` (a
// deliberate CWE-614/__Host- hardening). Chromium whitelists 127.0.0.1 as a secure
// context so it stores that cookie over plain http; WebKit does NOT, so an iOS-Safari
// device profile can never authenticate against `aura serve` over http. Real devices
// reach the cockpit over HTTPS (caddy :443) where the cookie works — this proxy
// reproduces that leg locally: it presents a self-signed cert to the browser and
// forwards every request to the loopback `aura serve` (http). The browser↔proxy hop is
// https (cookie honoured); the proxy↔serve hop is http on localhost (the serve only
// reads the cookie value, never the TLS state).
//
// It speaks HTTP/2, as caddy does: over HTTP/1.1 a browser opens six connections to a host, and six
// slow pictures of documents held a search back for as long as they took. PROXY_HTTP1=1 keeps it on
// HTTP/1.1, for a job that starts and stops containers beside its browser: when a network card comes
// or goes Chrome ends every HTTP/2 request in flight (ERR_NETWORK_CHANGED), and no HTTP/1.1 one.
//
// Not wired into CI: the mobile-safari project is only added when AURA_E2E_HTTPS_ORIGIN
// is set (see playwright.config.ts). Env contract:
//   PROXY_TLS_KEY / PROXY_TLS_CERT  — PEM paths
//   PROXY_TLS_PFX                  — optional PFX path (Windows-friendly fallback)
//   PROXY_TARGET_PORT (default 9091) — the http `aura serve` port
//   PROXY_LISTEN_PORT (default 9443) — the https port the browser hits
//   PROXY_HTTP1                    — "1" for HTTP/1.1 only

import http from 'node:http';
import http2 from 'node:http2';
import https from 'node:https';
import { readFileSync } from 'node:fs';

const TARGET_HOST = '127.0.0.1';
const TARGET_PORT = Number(process.env.PROXY_TARGET_PORT ?? 9091);
const LISTEN_PORT = Number(process.env.PROXY_LISTEN_PORT ?? 9443);
const targetHostHeader = `${TARGET_HOST}:${String(TARGET_PORT)}`;
const targetOrigin = `http://${targetHostHeader}`;

const tlsOptions =
  process.env.PROXY_TLS_PFX !== undefined
    ? {
        pfx: readFileSync(process.env.PROXY_TLS_PFX),
        passphrase: process.env.PROXY_TLS_PFX_PASSPHRASE ?? '',
      }
    : {
        key: readFileSync(process.env.PROXY_TLS_KEY ?? ''),
        cert: readFileSync(process.env.PROXY_TLS_CERT ?? ''),
      };

// HTTP/2 has no per-connection headers, and Node refuses to send them.
const CONNECTION_HEADERS = ['connection', 'keep-alive', 'transfer-encoding', 'upgrade'];

function forward(req, res) {
  // Rewrite Host/Origin/Referer to the target so any server-side same-origin check
  // sees a self-consistent http://127.0.0.1:<port> request. The browser keeps managing
  // cookies by the proxy origin (https://127.0.0.1:LISTEN_PORT) independently.
  const headers = Object.fromEntries(
    Object.entries(req.headers).filter(([name]) => !name.startsWith(':')),
  );
  headers.host = targetHostHeader;
  if (headers.origin !== undefined) headers.origin = targetOrigin;
  if (typeof headers.referer === 'string') {
    headers.referer = headers.referer.replace(/^https:\/\/[^/]+/, targetOrigin);
  }

  const proxyReq = http.request(
    { host: TARGET_HOST, port: TARGET_PORT, method: req.method, path: req.url, headers },
    (proxyRes) => {
      const answered = { ...proxyRes.headers };
      if (req.httpVersionMajor === 2) for (const name of CONNECTION_HEADERS) delete answered[name];
      res.writeHead(proxyRes.statusCode ?? 502, answered);
      proxyRes.pipe(res);
    },
  );
  proxyReq.on('error', (err) => {
    res.writeHead(502, { 'content-type': 'text/plain' });
    res.end(`proxy error: ${String(err)}`);
  });
  req.pipe(proxyReq);
}

const server =
  process.env.PROXY_HTTP1 === '1'
    ? https.createServer(tlsOptions, forward)
    : // Playwright's own request client still speaks HTTP/1.1.
      http2.createSecureServer({ ...tlsOptions, allowHTTP1: true }, forward);

server.listen(LISTEN_PORT, TARGET_HOST, () => {
  process.stdout.write(
    `https-proxy: listening on https://${TARGET_HOST}:${String(LISTEN_PORT)} -> ${targetOrigin}\n`,
  );
});
