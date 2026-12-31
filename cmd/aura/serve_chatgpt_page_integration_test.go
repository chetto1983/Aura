//go:build docker_integration

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/browserlogin"
	"github.com/chetto1983/aura/internal/sandbox/usersandbox"
)

// signInPagesFixture stands in for auth.openai.com. What the start should meet is in `state`:
// a page whose picture never comes, so its load event never does, as OpenAI's own page was
// measured to do on 2026-12-31 (4.6 s, 11.1 s, over 25 s); an account that is sent straight to
// the callback; a server that never answers, or only the second time. /asked says how often each was asked.
const signInPagesFixture = `import https from 'node:https';
import { readFileSync } from 'node:fs';
const asked = {};
https.createServer({ key: readFileSync('/tmp/passkey-fixture.key'), cert: readFileSync('/tmp/passkey-fixture.crt') }, (req, res) => {
  const url = new URL(req.url, 'https://auth.openai.com');
  const state = url.searchParams.get('state');
  if (url.pathname === '/asked') { res.end(String(asked[state] ?? 0)); return; }
  if (state) asked[state] = (asked[state] ?? 0) + 1;
  if (url.pathname === '/hanging.png' || state === 'silent' || (state === 'silent-once' && asked[state] === 1)) return;
  if (url.pathname === '/api/accounts/authorize' && state === 'returning')
    res.writeHead(302, { Location: url.searchParams.get('redirect_uri') + '?code=fixture-code&state=returning' }).end();
  else if (url.pathname === '/api/accounts/authorize') res.writeHead(302, { Location: '/log-in' }).end();
  else res.writeHead(200, { 'Content-Type': 'text/html' }).end('<!doctype html><title>Sign in</title><body style="background:#0a0"><h1>Sign in</h1><img src="/hanging.png">');
}).listen(8443, '127.0.0.1', () => process.stdout.write('ready\n'));
process.stdin.on('end', () => process.exit(0)).resume();
`

// signInHelper starts the shipped login helper in the box with auth.openai.com served by the
// fixture. Only the name resolution, the TLS pin and env are added.
func signInHelper(t *testing.T, ctx context.Context, router *usersandbox.SandboxRouter, h usersandbox.BoxHandle, authority, pin string, env ...string) (login *chatGPTBrowserSession, session string, agent []string) {
	t.Helper()
	var random [12]byte
	_, _ = rand.Read(random[:])
	session = "chatgpt-" + hex.EncodeToString(random[:])
	agent = append(env, "AGENT_BROWSER_ARGS=--disable-blink-features=AutomationControlled,"+
		"--host-resolver-rules=MAP auth.openai.com "+authority+","+
		"--ignore-certificate-errors-spki-list="+pin)
	in, commands := io.Pipe()
	out, output := io.Pipe()
	handle, err := router.ExecStream(ctx, h, usersandbox.ExecRequest{
		Command: "node /tmp/chatgpt-browser.mjs " + session, Dir: "/workspace", Env: agent,
	}, in, output)
	if err != nil {
		t.Fatalf("start login helper: %v", err)
	}
	login = newChatGPTBrowserSession(handle, commands, out, output)
	t.Cleanup(func() { _ = login.Close() })
	ready, err := login.next(ctx, "listening")
	if err != nil {
		t.Fatalf("login helper did not listen: %v", err)
	}
	login.redirectURI = ready.RedirectURI
	if err = login.Launch(ctx); err != nil {
		t.Fatalf("launch: %v", err)
	}
	return login, session, agent
}

func authorizeURL(login *chatGPTBrowserSession, state string) string {
	u := url.URL{Scheme: "https", Host: "auth.openai.com", Path: "/api/accounts/authorize",
		RawQuery: url.Values{"redirect_uri": {login.redirectURI}, "state": {state}}.Encode()}
	return u.String()
}

// signInPage asks the session's own browser about its page, as a later agent-browser command does.
func signInPage(t *testing.T, ctx context.Context, router *usersandbox.SandboxRouter, h usersandbox.BoxHandle, session string, agent []string, script string) string {
	t.Helper()
	res, err := router.Exec(ctx, h, usersandbox.ExecRequest{Env: agent, Command: "agent-browser --session " + session +
		" --profile /tmp/.aura-chatgpt-profile-" + session + " --restore-save never eval '" + script + "'"})
	if err != nil {
		t.Fatalf("eval: %v", err)
	}
	return strings.TrimSpace(string(res.Stdout))
}

func signInBox(t *testing.T) (context.Context, *usersandbox.SandboxRouter, usersandbox.BoxHandle, string) {
	t.Helper()
	ctx, router, h := liveBox(t)
	key, cert, pin := passkeyFixtureCertificate(t)
	for path, content := range map[string][]byte{
		"/tmp/passkey-fixture.key":   key,
		"/tmp/passkey-fixture.crt":   cert,
		"/tmp/passkey-fixture.mjs":   []byte(signInPagesFixture),
		"/tmp/chatgpt-browser.mjs":   chatGPTBrowserScript,
		"/tmp/callback-listener.mjs": callbackListenerScript,
	} {
		if err := router.WriteFile(ctx, h, path, content); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	return ctx, router, h, pin
}

const signInFixtureAuthority = "127.0.0.1:8443"

func TestChatGPTSignInShowsThePageBeforeItHasLoaded(t *testing.T) {
	ctx, router, h, pin := signInBox(t)
	startFixture(t, ctx, router, h)
	login, session, agent := signInHelper(t, ctx, router, h, signInFixtureAuthority, pin)

	if at := signInPage(t, ctx, router, h, session, agent, "location.href"); at != `"about:blank"` {
		t.Fatalf("the browser is at %s before the press, want no page", at)
	}
	began := time.Now()
	if err := login.Navigate(ctx, authorizeURL(login, "slow")); err != nil {
		t.Fatalf("navigate: %v", err)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Fatalf("the page took %s: it waited for its load event", took)
	}
	began = time.Now()
	view := openLiveView(t, ctx, router, session)
	t.Logf("first frame of the live view %s after the page", time.Since(began))
	// The stream shows agent-browser's tab, so the page must be in that one.
	if at := signInPage(t, ctx, router, h, session, agent, "location.pathname + document.readyState"); at != `"/log-ininteractive"` {
		t.Fatalf("the browser's own tab shows %s, want the page still loading", at)
	}
	view.close()
	if err := login.Close(); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
}

func TestChatGPTSignInOfAReturningAccountReachesTheCallback(t *testing.T) {
	ctx, router, h, pin := signInBox(t)
	startFixture(t, ctx, router, h)
	login, _, _ := signInHelper(t, ctx, router, h, signInFixtureAuthority, pin)
	if err := login.Navigate(ctx, authorizeURL(login, "returning")); err != nil {
		t.Fatalf("navigate: %v", err)
	}
	wait, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	query, err := login.Callback(wait)
	if err != nil || query.Get("code") != "fixture-code" || query.Get("state") != "returning" {
		t.Fatalf("callback = %v, %v", query, err)
	}
	if err = login.Close(); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
}

func TestChatGPTSignInWithoutTheSiteFailsAtOnce(t *testing.T) {
	ctx, router, h, pin := signInBox(t)
	login, _, _ := signInHelper(t, ctx, router, h, "127.0.0.1:45555", pin)
	began := time.Now()
	if err := login.Navigate(ctx, authorizeURL(login, "refused")); err == nil {
		t.Fatal("a refused connection opened the sign-in")
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Fatalf("a refused connection was reported after %s", took)
	}
	if err := login.Close(); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
}

// A cancelled start must not wait for a site that never answers, nor call its cleanup a failure.
func TestChatGPTSignInCancelledWhileTheSiteIsSilentCleansUp(t *testing.T) {
	ctx, router, h, pin := signInBox(t)
	startFixture(t, ctx, router, h)
	login, _, _ := signInHelper(t, ctx, router, h, signInFixtureAuthority, pin)
	wait, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if err := login.Navigate(wait, authorizeURL(login, "silent")); err == nil {
		t.Fatal("a silent site opened the sign-in")
	}
	if err := login.Close(); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
}

func timesAsked(t *testing.T, ctx context.Context, router *usersandbox.SandboxRouter, h usersandbox.BoxHandle, state string) string {
	t.Helper()
	res, err := router.Exec(ctx, h, usersandbox.ExecRequest{Command: "curl -sk 'https://" + signInFixtureAuthority + "/asked?state=" + state + "'"})
	if err != nil {
		t.Fatalf("ask the fixture: %v", err)
	}
	return strings.TrimSpace(string(res.Stdout))
}

// OpenAI left an authorize request without an answer 2 times of 6 on the lab VM (2026-12-31), on a
// line that answered every other request at once.
func TestChatGPTSignInAsksAgainWhenTheSiteStaysSilent(t *testing.T) {
	ctx, router, h, pin := signInBox(t)
	startFixture(t, ctx, router, h)
	login, session, agent := signInHelper(t, ctx, router, h, signInFixtureAuthority, pin)
	began := time.Now()
	if err := login.Navigate(ctx, authorizeURL(login, "silent-once")); err != nil {
		t.Fatalf("navigate: %v", err)
	}
	took := time.Since(began)
	t.Logf("navigated after %s", took)
	if took > 7*time.Second {
		t.Fatalf("the page took %s, want it from the second request", took)
	}
	if n := timesAsked(t, ctx, router, h, "silent-once"); n != "2" {
		t.Fatalf("the site was asked %s times, want 2", n)
	}
	// The abandoned request must not take the page away from the one that answered.
	time.Sleep(time.Second)
	if at := signInPage(t, ctx, router, h, session, agent, "location.pathname"); at != `"/log-in"` {
		t.Fatalf("the browser shows %s, want the sign-in page", at)
	}
	if err := login.Close(); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
}

func TestChatGPTSignInGivesUpAfterThreeRequests(t *testing.T) {
	ctx, router, h, pin := signInBox(t)
	startFixture(t, ctx, router, h)
	login, _, _ := signInHelper(t, ctx, router, h, signInFixtureAuthority, pin)
	// Stands for the start limit of browserlogin, late enough for a fourth request to show.
	limit, cancel := context.WithTimeout(ctx, 17*time.Second)
	defer cancel()
	if err := login.Navigate(limit, authorizeURL(login, "silent")); err != context.DeadlineExceeded {
		t.Fatalf("navigate = %v, want the start limit to end it", err)
	}
	if n := timesAsked(t, ctx, router, h, "silent"); n != "3" {
		t.Fatalf("the site was asked %s times, want 3", n)
	}
	if err := login.Close(); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
}

// agent-browser closes a Chrome nobody commands, and DevTools traffic is not a command (measured
// 2026-12-31). A browser that has waited for most of that time must start it again with its page.
func TestChatGPTSignInStartsTheIdleTimeAgain(t *testing.T) {
	ctx, router, h, pin := signInBox(t)
	startFixture(t, ctx, router, h)
	login, _, _ := signInHelper(t, ctx, router, h, signInFixtureAuthority, pin, "AGENT_BROWSER_IDLE_TIMEOUT_MS=8000")
	time.Sleep(6 * time.Second)
	if err := login.Navigate(ctx, authorizeURL(login, "slow")); err != nil {
		t.Fatalf("navigate: %v", err)
	}
	early, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := login.Callback(early); err != context.DeadlineExceeded {
		t.Fatalf("the browser closed under the person: %v", err)
	}
	late, cancelLate := context.WithTimeout(ctx, 10*time.Second)
	defer cancelLate()
	if _, err := login.Callback(late); err == nil || err == context.DeadlineExceeded {
		t.Fatalf("a browser that closed was not noticed: %v", err)
	}
}

// A prepared browser waits for minutes in a box that can go away under it.
func TestChatGPTPreparedBrowserWhoseBoxGoesAwayIsNoticed(t *testing.T) {
	ctx, router, h := liveBox(t)
	launcher := sandboxChatGPTBrowser{router: router}
	open := func(session string) browserlogin.Session {
		t.Helper()
		browser, err := launcher.Open(ctx, session, browserlogin.LaunchOptions{})
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		t.Cleanup(func() { _ = browser.Close() })
		if err = browser.Launch(ctx); err != nil {
			t.Fatalf("launch: %v", err)
		}
		return browser
	}
	waiting := open("chatgpt-0123456789abcdef01234567")
	gone := make(chan error, 1)
	go func() { _, err := waiting.Callback(ctx); gone <- err }()
	if err := router.Destroy(ctx, h.IdentityID); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-gone:
		if err == nil {
			t.Fatal("a browser without its box answered")
		}
	case <-time.After(15 * time.Second):
		t.Fatal("nobody noticed that the box had gone")
	}
	if err := open("chatgpt-abcdef0123456789abcdef01").Close(); err != nil {
		t.Fatalf("the browser opened in the new box did not close: %v", err)
	}
}
