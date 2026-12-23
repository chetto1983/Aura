# Phone fixes: live checks

Plan: `docs/superpowers/plans/2026-12-23-phone-fixes.md`. Phone: realme, Android 15, Chrome 159, three-button
navigation, Aura installed, signed in.

## Before Task 1: Back reaches a `CloseWatcher`

2026-12-23. Each watcher was created in the page by a tap on the screen, over DevTools. Back was pressed on
the phone's own navigation bar.

| Case | Result |
|---|---|
| One watcher, one Back | It closes. The address and the history length do not change |
| Two watchers, two Backs | The last one closes first, then the other |
| One watcher, keyboard open | The first Back closes the keyboard, the second the watcher |
| Nothing open, history of one entry | Back leaves the app |

Verdict: Tasks 3 and 4 go on as designed.

**Not proven:** gesture navigation, another phone or browser, and the real drawer, which Task 3 checks.

## Task 1: the cockpit survives a deploy

2026-12-23, lab VM, two deploys in a row: `82806d358`, then `9c41c25e5` with every page chunk renamed. The
installed Aura was open on the chat, on the first build, with no other page loaded.

| Step | Result |
|---|---|
| Second deploy, then CRM | It opens with no reload: the service worker still holds the old chunk |
| `registration.update()` run in the page; the old chunks leave the cache | The page stays on the first build |
| Tap on Grafo, whose old chunk is gone from cache and server | One reload by itself, then Grafo on the new build, about 3 s in all. The raw error page never shows |

Before this task the last step showed React Router's "Unexpected Application Error!".

**Not proven:** the page with the "Ricarica" button on a real phone (only in the browser test, `chrome` and
`mobile-chrome`), a draft in the composer when the reload comes, WebKit. The browser's own moment for updating
the service worker was forced, not waited for.

## Task 2: sign-in tells the truth

2026-12-23, a disposable stack: its own Postgres, `aura serve` built from the commit, Chrome with a phone's
profile. "Before" is `02a8a5919`, "after" is `54b9c22a2`.

| Case | Before | After |
|---|---|---|
| Wrong password | 401 `invalid credentials` | The same |
| Unknown address | 401 `invalid credentials` | The same, byte for byte |
| Postgres stopped, right password | 401 with `dial tcp …: connect: connection refused`; the page blames the password and marks both fields | 503 `sign-in unavailable`; "Aura non riesce a verificare l'accesso in questo momento. Riprova tra poco."; no field marked, the password stays |
| Postgres back, same password | Enters | Enters |
| Back after signing in | `/login` | The page from before Aura |
| Signing in to return to the mail client, then Back (`2e28b313e`, a stand-in page at `/MailClient/`) | Not measured | The page from before Aura |
| The first configuration read fails, then signing in (`2e28b313e`) | Not measured | Reads it again and enters |

The original error is in the server's log, as a warning.

**Not proven:** the live two-factor sign-in (the package's integration tests cover it) and a real lockout (429).

**A limit, left as it is:** with Postgres frozen instead of stopped, nothing answers. Neither the page's
configuration nor the sign-in had answered after 60 s, so the page stays on "Accesso in corso..." until the
database is back.

Seen and left alone: Authula answers an unknown address in about 1 ms and a wrong password in about 118 ms, so
the time still tells them apart.
