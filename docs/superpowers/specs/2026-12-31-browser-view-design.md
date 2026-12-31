# The browser view, usable on a phone

Approved as a drawing by the operator on 2026-12-31. The drawing is a picture outside the
repository; the section "What a person sees" is its text.

## Why

The operator, 2026-12-31: Aura's browser on the phone is unusable, look at how Muse does it.
Reproduced the same day on the Android phone:

- the page is a 1280-pixel desktop page shrunk to about a quarter of the screen, under two
  blocks of text;
- a finger does not scroll it;
- a tap on a page's field does not open the keyboard, and the keyboard button shrinks the page
  further;
- a tap by mistake takes control, and moves the page under the finger;
- `click 800 × 28` and `open · wikipedia` are shown to a person.

The view exists so that a person can watch Aura work on a site, and step in where only they can
act: a sign-in, a captcha, a choice. On a phone that has to work with one thumb.

## Goals

1. A person on a phone can read, scroll, tap, type and sign in on the page Aura has open.
2. Who is in control is always clear, and changes only on a deliberate press.
3. The chat shows what the browser is on without opening it.
4. The desktop panel gets the same view: page first, one button.

**Not goals:** tabs, an address bar to type in, bookmarks, downloads from the view, sharing the
view, recording, a mobile user agent, and Muse's "stop the activity" menu (Stop is in the chat).
Apple devices are not proven here: there is none to test on.

**It fails if** the agent's own work gets worse: dearer screenshots for the model, lost sign-ins,
or a browser left at the size of a phone after the person has gone.

## What a person sees

**In the chat, one card.** A picture of the page, "Navigatore", one line in plain words, one
button.

| State | Line | Button |
|---|---|---|
| Aura is working | "Sta leggendo it.wikipedia.org" (or "Sta aprendo …", "Sta compilando …") | Apri |
| The view is open beside the chat | the same line | none |
| The person is in control | "In pausa: il controllo è tuo" | none while the view is open |
| Turn over, browser still open | "Aperto su it.wikipedia.org" | Apri |
| Closed | "Chiuso" | none |
| A step failed and nothing is open | "Non è riuscita ad aprire la pagina" | none |

On a phone the view never opens by itself: only "Apri" opens it. On the desktop the panel still
opens beside the chat when Aura starts browsing, as today, and that alone never resizes the page.

A tool name is never shown. A step with no wording of its own reads "Sta usando <site>".

**On the phone, full screen.**

- Aura in control: a bar with X, "Navigatore" and the site; the page, at the phone's width; at the
  bottom a floating strip with "In mano ad Aura" and **Prendi il controllo** (the drawing said "Lavora Aura", which
  was still there after she had finished). Touching the page does
  nothing.
- The person in control: X, a back arrow for the page, the site, **Riconsegna**. The strip is
  gone. A finger scrolls with its own momentum, a tap taps. A tap on a text field opens the
  phone's keyboard in that same tap. The keyboard lies over the page, which is not resized; the
  field being typed in stays visible above it.
- A round keyboard button appears only while the focus is inside another site's frame, whose
  fields Aura cannot see. It opens and closes the keyboard.
- **Riconsegna** means "go on". It hands the page back and, once Aura's turn is over, sends "Ho
  finito nel navigatore, continua." in the chat as the person's message, so Aura picks up where the
  sign-in stopped her. On a phone it also goes back to the chat, where her answer comes. If her turn is still running and goes on by itself, nothing is sent. Today the page is released and nothing happens until the person writes.
- **X** closes the view and hands the page back, and sends nothing.

**On the desktop.** While Aura works the page keeps its own size and is drawn to the panel's width. When
the person takes control it takes the panel's size, up to 1280 wide, and follows it. The bar has the back arrow
(only in control), the title ("In mano ad Aura" or "Il controllo è tuo"), the site, one button that
changes name ("Prendi il controllo", "Riconsegna ad Aura") and X.

**The notice, once.** The permanent security notice goes. The first time a person takes control
on a device, a small sheet says once: "Quello che scrivi va alla pagina, non al modello. Se
accedi a un sito, l'accesso resta salvato nel tuo spazio, dove gli strumenti di Aura possono
usarlo." with one button, "Ho capito", which also takes control. Remembered on the device.

**Removed:** the click log and coordinates, the drawn window around the page, the state pill, the
always-visible keyboard button, English step names.

The English texts say the same things. Names above are the Italian copy.

## Muse, seen live on 2026-12-31 (web and Android app)

- Its card has a live thumbnail and one button.
- On the phone the remote browser itself is resized to the screen, so the page reflows. One bar,
  one blue button; a finger scrolls; a field opens the keyboard over the page.
- No security notice and no coordinates.
- Aura takes all of this. It leaves out the remote browser's own tabs and address bar: Aura's
  frames are the page alone, so the bar carries the site and a back arrow instead.

## LibreChat / Hermes / OpenBot

- **LibreChat** (`1587bdc62`) and **Hermes** (`19c95cd160`): searched for a live, drivable view of
  the agent's browser; none found.
- **OpenBot** (`7fce7ae17`, MIT) has solved the phone keyboard:
  `app/src/components/computer/screen-keyboard.ts` and `live-screen.tsx`. A phone opens its
  keyboard only for a real field focused inside the tap, so the view must know where the page's
  fields are *before* the tap. The page reports its fields' boxes, a hidden field is laid over the
  one tapped, and what was typed is worked out by comparing the hidden field before and after.
  Where the fields cannot be seen (another site's frame) the keyboard comes from a button, because
  raising it on every tap once covered a captcha. Aura takes this behaviour, written for its own
  stream.

## Measured on 2026-12-31

agent-browser 0.45.1 from the published sandbox image, in throwaway containers on the lab VM;
not yet through Aura's relay, the cockpit or a phone.

| Question | Result |
|---|---|
| Resize the open page (`set viewport 360 676`) | first frame at the new size after 65-190 ms |
| Same through the daemon's `POST /api/command` | 5-84 ms, needs a loopback `Origin` header |
| Frame sharpness at viewport scale 2 or 3 | none gained: frames stay 360 wide |
| With `--force-device-scale-factor=2` and `AGENT_BROWSER_STREAM_MAX_WIDTH=1600`, `…_MAX_HEIGHT=3200` | frames 720 wide for a 360 page |
| Scroll by `input_touch` | scrolls, and keeps its momentum after the finger lifts (224 → 1506 px in about 0.8 s) |
| Tap by `input_touch` on a text field | the field takes the focus |
| Reading the fields' boxes and the focus by `evaluate` | 4-10 ms |
| `back` | 35-120 ms |
| Weight while scrolling a page full of pictures, 2x | 73 Mbit/s with no cap; at 15 fps, 14 at quality 60 and 9 at quality 30 |
| A second client's first frame, on a still page | 3-5 ms, the first client undisturbed |
| The agent's screenshot with the scale flag | **2560 × 1154 until a viewport is set**, 1280 × 720 after `viewport 1280 720 1` |
| The agent's screenshot while the page is phone size | 360 × 676 |
| Memory of one browser, same page scrolled, one run each | 432 MiB today, 537 MiB with the scale flag; at phone size 421 and 485 |
| Does watching keep the browser alive (idle limit cut to 8 s) | no: closed after 8.1 s |
| Do commands such as `evaluate` keep it alive | yes: twice a second, still open after 14 s |

## Approaches

1. **Resize the real page, real touch events** (picked). It is what Muse does and what the
   engine's own dashboard does with its canvas. The page reflows, so nothing has to be zoomed.
   Cost: the agent sees the narrow page while a person is watching on a phone.
2. **Keep the desktop page and let the person zoom and pan the picture.** No effect on the agent,
   but every form needs pinching, and it is not what was approved.
3. **A VNC-style desktop** (noVNC with a whole browser window). Tabs and address bar for free, but
   a second display server and stream in the box, and a desktop window on a phone is the fault
   being fixed.

## How it works

### The box

- `docker/aura-sandbox/agent-browser.sh` starts the browser with the scale flag, the two frame
  limits and stream quality 60.
- **The model pays nothing more for the sharper page** (operator, 2026-12-31: "per le foto basta
  ridimensionarle prima di mandarle al modello"). That step exists: a browser screenshot reaches
  Aura as a file, its bytes never go to the model by themselves, and `read_file` shrinks every
  picture to 1024 px on its long edge (`internal/agent/tools/read_file_image.go`,
  `multimodal.DownscaleForVision`). A 2560 × 1154 screenshot and a 1280 × 577 one reach the model
  at the same size. What can change: a full-page screenshot of a very long page passes the reader's
  pixel cap sooner, about 2,000 px of page height instead of 7,900, and is refused with the message
  it already has. That holds only for a session nobody has opened in the view.
- **As built (2026-12-31):** each viewport is asked at scale 2, for every session: at 1 another site's frame is laid out twice as wide
  as its box, and a captcha in it is cut. So a long full-page screenshot reaches the reader's pixel cap in every session, not only in
  those nobody opened.
- `browser-relay.mjs` learns four messages, sent by Aura's server and never by the browser page:
  - `view {width, height}`: resize the page.
  - `view_reset`: back to 1280 × 577.
  - `back`: the page's back.
  - `hold {on, touch}`: a person has taken control or given it back. While it is on, the relay
    keeps the browser alive, and with `touch` it reads the page's fields.
- It also reports the page's fields, `fields {focused, editable}`: boxes and the kind of field,
  **never a value**. It reads them after each input, every 500 ms while the page is used and every 2.5 s when it is not: the engine saves the
  sign-ins only after two seconds without a command. After ten minutes without input it stops.
- `browser-relay.mjs <session> --once` prints one frame and exits. It is what the card's picture
  uses, so the card never takes the session from an open view.

- `browserPeakMemory` (600 MiB) is measured again with the flag on the page it was first measured
  with, and raised if the number says so. It decides how many browsers a host admits.

### The server (`internal/agui/browser_live.go`)

- `POST /api/browser/sessions/{session}/view {width, height, touch}` sets the size. It does **not**
  take control. Width 320-1280, height 240-1280, anything else is refused. A larger
  window draws the page larger.
- `POST …/back` needs control, as input does.
- `GET …/picture` returns the one frame as a JPEG, `no-store`. It never starts a box: with no
  running browser box (`RunningBrowserBoxes`) or no such session it answers 404, and the card says
  "Chiuso". Only the latest turn's card asks. Refused for the private ChatGPT
  sign-in sessions, and while a person is in control.
- **Input no longer takes control.** `POST …/input` is refused with 409 `not_in_control` unless
  `…/control {"held": true}` came first. Today any input takes the hold, which is how a stray tap
  stops Aura.
- `config` is no longer accepted from the page. The server sets the rate: 15 frames per second for
  a touch viewer, 30 for the others.
- For a slow viewer the newest frame replaces the one waiting; today up to 16 old ones queue, which
  at the new weight is seconds of delay.
- **Handing back at once:** X and Riconsegna release the control and send `view_reset`.
- **A stream that just drops keeps the control and the size for two minutes.** On a phone, going to
  an authenticator or to the messages for a code can cut the stream in the middle of a sign-in; the
  page must not reflow, nor Aura start writing in it. Coming back within that time finds the page
  as it was, still in control. After two minutes it is handed back and reset.
- **Not built, by the operator's cut of 2026-12-31; after the week of use, if somebody misses it:** the ten-minute end of control on the
  server, the sentence on `/browser/{session}`, and sending the hand-back's message again when the chat refused it. What follows is the
  design as written. **Control with no touch for ten minutes ends by itself**, the same way. Until then the server
  keeps the browser alive, on every kind of device: someone waiting for a code must not lose the
  page. After that the engine's own three minutes apply. A forgotten phone therefore holds a
  browser for about thirteen minutes at most.
- A viewer replaced by a newer one does not reset the page.
- `view` and `view_reset` do not mark the agent's references stale. A reference belongs to an
  element, not to a position; if a page rebuilds itself at the new width the engine says the element
  is gone or hidden and the agent takes a new snapshot.

### The cockpit (`web/src/browserLive/`)

- The view measures the space for the page and sends its size 150 ms after it stops
  changing: on a phone from the moment it opens, on the desktop while in control. The phone's keyboard opening is not a change of size.
- One finger goes out as `input_touch`, moves merged so that only the latest waits for the network.
  Mouse, wheel and keys stay as they are.
- The hidden field over the tapped one follows OpenBot's rules: focused inside the tap, text worked
  out from the value before and after (corrections, suggestions, a password filled in by the phone),
  the right keyboard for mail, number, address and search.
- The panel, the phone's full screen and the `/browser/{session}` page (the link sent on Telegram)
  are the same component. That page has no chat beside it: there "Riconsegna" sends nothing and says
  "Torna alla chat e dille di continuare." The private ChatGPT sign-in opens already in control, because nobody else
  drives there.
- The card reads who is in control from the side panel, and asks for a new picture when the turn's
  browser step changes, not on a timer.

## What stays true

- One viewer at a time; a second window takes the view and the first says so.
- While a person is in control the agent's writes are refused, and after the handover its first
  action by reference waits for a fresh snapshot (prd.md §12, 2026-10-09).
- What is typed never passes through the model. No page content, address or typed text goes in the
  logs.
- An inactive browser still closes after three minutes. Watching does not keep it alive.

## Errors, in a person's words

| Case | What the view says |
|---|---|
| Aura closed the browser | "Aura ha chiuso il navigatore." |
| The connection dropped | "Collegamento interrotto." with "Riprova" |
| Opened in another window | "Aperto in un'altra finestra." with "Riportalo qui" |
| The page cannot be resized | shown at the size it has, fitted to the width; nothing is said |
| The fields cannot be read | the keyboard button is shown |

## How it is accepted

On the lab VM, driven by the real agent, on the operator's Android phone and in their Chrome:

1. Aura opens a page; the card shows its picture and site, and no tool name.
2. On the phone the page fills the width and reads without zooming; a finger scrolls it with
   momentum.
3. Touching the page before "Prendi il controllo" does nothing, and Aura goes on.
4. In control: a tap on a search field opens the keyboard, a word typed with the phone's
   suggestions arrives right, back works, "Riconsegna" gives the page back, and Aura goes on
   with the task without the person writing anything.
5. After X the page is 1280 × 577 again, and the screenshot Aura then reads reaches the
   model at 1024 px on its long edge, as today.
6. On the desktop the page follows the panel's width while in control.
7. A sign-in made in the view is still there at the next open. In the middle of it, a minute in
   another app and back finds the page as it was.
8. Scrolling a page full of pictures on the phone's mobile network stays usable. The rate and the
   weight are written down, not gated.

## Left to the builder

- The wording of each step ("Sta leggendo", "Sta compilando", …) within the rules above.
- Where the picture sits in the card on a very narrow screen.
- The split into tasks, each one ending in something seen on the VM.
