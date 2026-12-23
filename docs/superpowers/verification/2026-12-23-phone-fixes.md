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

On the phone (`aura:lab-f40415dd9`) the operator pressed "Esci", confirmed, and signed in again: no `/login` is left
in the history, and Back leaves the app instead of showing the sign-in page. Signing out turned this phone's
notifications off, as designed; signing in does not turn them on again.

**A limit, left as it is:** with Postgres frozen instead of stopped, nothing answers. Neither the page's
configuration nor the sign-in had answered after 60 s, so the page stays on "Accesso in corso..." until the
database is back.

Seen and left alone: Authula answers an unknown address in about 1 ms and a wrong password in about 118 ms, so
the time still tells them apart.

## Task 3: Back and the finger close what is open

2026-12-23, the operator's Android phone (Chrome 159, the installed app), `aura:lab-28a1c863f` on the lab VM.
Every tap, swipe and Back was a real input over ADB; the page was only read. Nothing was confirmed or deleted.

| Layer | Back | Swipe |
|---|---|---|
| The navigation drawer, opened by its button | Closes it, same page | Closes it |
| The same, opened by a swipe from the edge | Closes it | - |
| The side panel | Closes it | Closes it |
| Documenti's menu, and the navigation over Documenti | Closes it, still `/documents` | Closes it |
| Studio's history | Closes it | Closes it |
| "Vuoi uscire da Aura?" | Closes it; `/api/me` still answers 200, and the same with "Resta" | - |
| The question that deletes a conversation, over the drawer | The first closes the question, the second the drawer; 73 conversations before and after | - |
| A document's preview, over the side panel | The first closes the preview, the second the panel | - |
| An HTML artifact in the panel | The first returns to the list, the second closes the panel | - |

**Found here, and in no test:** after a tap inside an HTML artifact the focus is in its frame, and Back does not
reach `CloseWatcher`. The page changed under the open panel, 5 times out of 5. In a document editor, which is a
frame too, unsaved edits would go. The browser does announce that change: a `navigate` event of type `traverse`,
cancelable, 3 times out of 3, and preventing it keeps the page.

**The gap, closed** (`aura:lab-535aa1d7e`, the same day): with the focus in the artifact's frame, the first Back
returns to the list, the second closes the panel, the third goes to the page before.

**No page bar at the bottom, one menu button** (the operator's request): the nine tabs are gone and every page
opens from the drawer. Bacheca and CRM have one menu button. Posta keeps Gofer's own, which opens the mail
folders. Nothing sits under Android's buttons: the page ends at 726 of 726 px, on all pages but the chat, which
still has the cost line.

## Task 4: Back returns to the page before

2026-12-23, the same phone and build. Pages were chosen in the drawer.

| Path | Back |
|---|---|
| Chat, Posta, CRM, Impostazioni | CRM, Posta, chat: one press each |
| Posta, then a conversation picked in the drawer | Posta |
| Posta, Documenti, Bacheca | Documenti, Posta; 5 times in 5 |
| Documenti, Governance | Documenti |

Once Back seemed lost on Bacheca. The picture taken just before shows Chrome's own "touch to search" sheet, open
on a word of the page: Back closed that.

**Not proven on the phone:** a member's session (tests cover the gate), Back onto a conversation deleted meanwhile,
and a notification tapped with the app closed.

**Seen, not caused by this:** a page reloaded in the seconds in which the server restarts shows Cloudflare's 502
page. It came back by itself.

## Task 5: the chat keeps its room

2026-12-23, the same phone, `aura:lab-f40415dd9`, a real conversation. Heights in CSS px.

| State | Page | Header | Thread before | Thread after |
|---|---|---|---|---|
| Nothing focused | 726 | 62 | 345 | 466 |
| Keyboard open | 471 | 0 | 90 | 273 (58%) |
| Keyboard open, a three-line draft | 471 | 0 | - | 229 (49%) |
| On its side, nothing focused | 328 | 62 | - | 68 |
| On its side, keyboard open (Android floats it over the page) | 328 | 0 | - | 130 |

- The last answer stays in view when the keyboard opens and while the draft grows. The keyboard's row of
  suggestions was showing.
- The composer's text is 16 px.
- Scrolled up, the arrow button is there (44×44), above the composer, with the keyboard open and closed. One tap
  goes to the end, and there it is gone.
- When the keyboard closes the header comes back. On its side it comes back at the first tap outside the
  field, because there Android's Back closes the keyboard and leaves the field focused.
- **On its side the conversation has 68 px,** less than two lines of text: the two rows on top and the composer take the
  rest. The phone frame's plan gives both back.

**Found here, older than this work:** with the keyboard open, a tap on "Auto" opens its list, then the keyboard
closes, the window changes height, and the list closes by itself within 0.3 s. The old build does the same. Every
drop-down list of the cockpit is that component. And Back over an open list leaves the page.

## After the final review: lists, menus, and a server that does not answer

2026-12-23, the same phone, `aura:lab-228a75cb5`. Real taps and Back presses; `/api/me` was cut off in the
browser only, over DevTools.

| Case | Before | After |
|---|---|---|
| "Auto" tapped with the keyboard open | The list closes by itself within 0.3 s | Still open after 2.4 s, with the keyboard gone |
| Back over an open list: "Auto", Bacheca's priority, Studio's model | Leaves the page | Closes the list, same page |
| Back over Studio's options and the status box | Not measured | Closes it, same page |
| Back over a conversation's menu in the drawer | Not measured | The first closes the menu, the second the drawer |
| `/api/me` does not answer | 10 to 20 requests a second, no message | "Aura non risponde. Riprovo tra poco."; 3 requests in 15 s; the cockpit comes back by itself |

**Found here, in no test:**
- With an ended session the "Aura non risponde" page showed for a moment before the sign-in page.
- CRM's "Nuovo contatto" covers the whole phone, and Back changed page under it: what was typed was lost.
- Bacheca's card editor is wider than the phone (394 px in 360): "Salva" and the fields are cut on the right.

Both of the first two are fixed, and checked on `aura:lab-bbb760c6d`; the third is in the phone frame's plan.

| Case | Result |
|---|---|
| "Nuovo contatto" left empty, Back | The panel closes, still CRM |
| The same with a name typed | Back closes the keyboard, then asks "Scartare quello che hai scritto?"; Back on the question keeps the text; "Scarta" closes the panel. Nothing was saved |
| Back over the CRM's filters, a server in Governance, a card in Bacheca | Each closes, same page |
| A made-up ended session on the first `/api/me` | The skeleton, then the sign-in page: "Aura non risponde" never shows |

**Not proven on the phone:** the same question while an existing record is edited, and from the company link in
its header (the CRM there has no records; tests cover both); the graph's sheets; a sign-in page left open for more
than 24 hours, which now reads a new token and tries once more (tests).
