# Changing a page from a box beside the part: live checks

Spec: `docs/superpowers/specs/2026-12-24-change-a-page-design.md`. The plan is closed and read from git. 2026-12-24 on the
lab VM, on a `kpi.html` Aura had made: the operator's Chrome at 1920 px, and the operator's Android phone (the installed
app, 360×726 CSS px) with real taps over ADB. `aura:lab-4ae9e109d` for the first run, `aura:lab-b20756620` with what that
run and the review found, `aura:lab-7c8393c4f` and `aura:lab-0ebe46868` for the phone. The test texts are `[aura-misura]`. One card was raised, a mail to the
operator's own address, and declined: nothing was sent.

## On a desktop

| Check | Result |
|---|---|
| A title pointed at | The box opens under it, named "Titolo «Indicatori chiave di prestazione (KPI)»", with the cursor in it |
| Escape on a box with no words | The box and its mark go, the written one stays as a row |
| Two marks and a note on the page, sent with one press | One message in the chat, "Modifiche a kpi.html", as a readable list; the half-written text in the composer is still there |
| What Aura made of it | Version 2 in under a minute with the three changes, and the panel moved to it |
| Another change sent while Aura worked | "Messaggio inviato — il turno è stato reindirizzato"; it is in version 3 with the rest |
| A note of eight lines on a part near the bottom | The box grows up from the part, arrow in sight |
| The page scrolled | The box follows its part, and goes under it when there is room |
| Another conversation, then the page loaded again | The written mark and its row are there |
| A mail card waiting in the chat | Nothing is sent, the note stays, the panel says why |
| The request for the run refused, as with no signal | After the retries the change is back in the panel, with the reason; the composer keeps what was typed and nothing else |

## On the phone

| Check | Result |
|---|---|
| "Modifica", then the title touched | The keyboard opens, the box is right above it with the cursor in it, the title is in sight |
| A second part touched, its words written | The first is a row over the box, the arrow says 2 |
| Sent | The panel closes and the chat shows "Modifiche a kpi.html" with both; the new version had them after 45 seconds |
| A part low in the page touched | **Failed**, then fixed: the keyboard covered the part. The page now scrolls to it, seen on the next build |
| Back with the keyboard open | It closes the keyboard, the box stays |

## Found by the first run, and fixed

- Two marks with no words, left by the panel's earlier version, came back as rows with nothing in them. They go now.
- The number covered the first letter of the part. It stands clear of it now.

The review found four more before the second run, listed in the commit that closes them. One of them, a mark that stayed
on the first part when another was pointed at, was then tried live: the mark and the box are on the second one.

## Not proven

- An iPhone.
- A real loss of signal: the request was refused in the page.
- A page with a layout of its own that hides or moves the marks.

## Seen on the way

The tab froze for up to 58 seconds twice. It was the PC, not the panel: 1.2 GB free of 32 and the processor at 91% while
Go compiled in WSL, and Chrome's own records show no script running in that time. At rest the panel and the page
exchange no message and the page draws 54 frames a second.
