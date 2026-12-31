# The browser view on a phone: live checks

Spec: `docs/superpowers/specs/2026-12-31-browser-view-design.md`. Lab VM, the operator's Android phone (360 px wide) and signed-in
Chrome, model mistral-5-flash. Aura opened every page herself, with her own browser tools.

## Task 1: the page at the phone's size, and a finger

`aura:lab-809303705` and `aura:lab-87c994173`, each with its own sandbox image, 16:36-18:33.

**On the phone.** Aura opened a long Wikipedia page; nothing opened by itself. "Apri" gave the page at 360 × 674, drawn 720
pixels wide: it fills the screen and reads without zooming.
- Touching it before "Prendi il controllo" did nothing.
- In control, four swipes went 6,365 px down, and the page went on after the finger lifted.
- Control was taken in 0.09-0.15 s and given back in 0.10-0.15 s (four times each).
- After X the page was 1280 × 577 again.
- 614 frames in 64 s of scrolling a page full of pictures. The tab's memory went 318, 404, 362 MB: no leak.

**On the desktop.** The view opened beside the chat at the page's own size. The notice came once. In control the page took the
panel's width, followed it when the panel was dragged from 787 to 570 px, and the wheel scrolled. "Riconsegna ad Aura" gave the
desktop page back.

**Found there and corrected.**
- **A browser with a window.** The model could ask for one (`headed`). It gave a page of 620 × 197, and such a browser never
  closes when idle. The argument is gone: the browser never has a window, as prd.md §12 had chosen.
- **A scroll bar of 12 px.** A page half a pixel taller than its space got one. The height is rounded down.

**Memory of one browser,** throwaway boxes, `anon + shmem` each second:

| | before | twice the pixels |
|---|---|---|
| one Wikipedia page, scrolled | 432 MiB | 537 MiB |
| BBC News, scrolled at 1280 and 360 px, second of five sites in one tab | 527 MiB | 595 MiB |
| the most, with five sites in one tab | 930 MiB | 833 MiB, the fifth did not load |

The count for each browser goes from 600 to 700 MiB. The last row says that long scrolling of news pages costs much more than
the 2026-12-26 run saw, with or without the change.

**The line of the lab VM lost packets that evening.** From the host, outside every container, 1 request of 6 to the same page
timed out. One open failed with `ERR_CONNECTION_RESET`, and four of the nine in the memory run timed out, two on each image.

## Task 2: the phone's keyboard

`aura:lab-cd5ea1cf3`, 19:44-19:50, with the phone's own keyboard (Gboard), on Wikipedia's search and on a sign-in form.
- Tapping a field of the page opens the keyboard, with its suggestions: "perché" was taken from the strip and arrived whole.
- A tap on the search lens opens the keyboard too, because the page moves the cursor to its field.
- Backspace held down deletes on; the keyboard's own search key searches.
- A password field gets the password keyboard and dots, and Chrome does not offer Aura's saved password.
- The page moves up so the field stays above the keyboard.

**Typing falls behind the fingers.** Each key was two posts of 85-105 ms, one at a time: ten letters typed at once were complete
0.9 s after the last one, a suggestion 3.1 s, a Backspace held for 1.5 s ended after 3.4 s. Task 3 sends what is waiting in one post.

## Task 4: the card in the chat

Same build. The answer shows a small card with the page's picture, "Sta aprendo it.wikipedia.org", then "Aperto su
it.wikipedia.org" and "Apri". The words of the other steps were read in the tests, not live.

An old conversation (20:55, `aura:lab-a7ff405b1`), opened again after the browser had stopped by itself: the card says "Chiuso" with no
picture and no button, and the browser's box stayed off.

## Found beside the plan: a white page after an update

A phone holding an older page asks for start files the new image no longer has, and stayed white. Now the page starts again by
itself. On the phone, with the start file blocked: once, Aura was open 1.6 s later; always, it tried at 1.8, 4.2 and 7.6 s and
then showed a sentence and "Riprova".
On `aura:lab-4fc66dc55` it says "Sto riaprendo Aura…" at once instead of staying white, tries again only when Aura answers, and gives up as before
(three tries, 7.8 s). Blocked once, it was open after 1.6 s.

## Found beside the plan: the ChatGPT sign-in took from 11 s to more than 25 s to show

The window stayed empty until OpenAI's page had loaded all of itself, which some evenings it does in 25 s or never. Now Chrome is
ready before the press, the window says "Sto aprendo ChatGPT…" at once, and the page shows as it arrives. In the operator's Chrome:
- On `aura:lab-05f1ac3b6`, 19:54, they pressed the button themselves: page up after 2.8 s. "perfetto funziona".
- On `aura:lab-58b044fbb`, eight more starts: 1.1-2.0 s six times, 11.4 s once, once never (21 s, failed). It was not the line: Chrome in
  the same box got an answer from that address 34 times of 34 in under 0.4 s. OpenAI at times leaves the request itself unanswered.
- On `aura:lab-cec0fe27c`, which asks again after 5 s: ten starts, all opened. Eight within 3 s, the four read in the log 0.7-0.8 s; one after 6.2 s on the second request and one after
  11.5 s on the third, starts that before would have hung.
- Pressing again keeps the same window and the same sign-in.

Not proven: the phone, and a sign-in carried to its end on these builds.

## Task 3: hand the page back, and a line that drops

`aura:lab-a7ff405b1` with its own sandbox image, 20:34-20:47, on the phone.
- **Aura goes on by herself.** She opened Wikipedia and left the page; a city was searched on the phone, "Riconsegna" was pressed and
  nothing was written. "Ho finito nel navigatore, continua." appeared in the chat and she answered right (Trieste, its inhabitants) in 7 s.
- **A minute in another app:** same page, same place, still in control. After 2 min 45 s too, because the phone had kept the line open.
  Starting the app again from scratch within two minutes kept the control as well.
- **No network for ten seconds** (airplane mode): "Collegamento interrotto." with "Riprova", which gave back the page with the
  half-typed word, still in control.
- **X:** nothing is sent, the page goes back to the desktop size and the card's picture follows.
- The back arrow goes back. The card opens the view again.
- **The line really gone** (the app moved to another page and nobody came back): the page went back to Aura two minutes later, 20:45:28 to
  20:47:28 in the log.

**Found there and corrected,** seen again on `aura:lab-25300430b` and `aura:lab-4fc66dc55`, 21:17-21:22:
- On the phone the view stayed over the chat after "Riconsegna", still saying "Lavora Aura" when she had finished. Now it goes back to the chat,
  where her answer comes (Udine, 4 s), and the strip says "In mano ad Aura".
- Aura asked to be told in words ("scrivimi «fatto»"). Now she does not.
- On a desktop a new turn of Aura's would have mounted the view again and taken the page from who was typing in it (found by the review).
  Now, with the page in hand, a question in the chat was answered and the page stayed in hand.

**A page that never stops moving** (an aquarium in WebGL, `aura:lab-4fc66dc55`, 21:28-21:32), in control. After 75 s in another app the picture was moving
and the page still in hand. After 50 s with no network: "Collegamento interrotto.", and "Riprova" gave it back moving. The re-review had read
in the code a picture that could freeze in silence there; it did not happen on this phone, which was on its charger.

**Typing keeps up with the fingers,** same phone and same gestures as Task 2's measure:

| last letter arrived after the last touch | before | now |
|---|---|---|
| ten letters typed at once | 0.9 s | 0.09 s |
| a suggestion of ten letters | 3.1 s | 0.13 s |
| Backspace held for 1.5 s | 1.9 s | 0.2 s |

## Published

`336435dc0` on 2026-12-31 at 21:30, with two corrections of tests after it (`aba0fbee2`, `3442c79e6`: the back arrow's route had no entry in the gate on unsafe
routes, and the ChatGPT page test's fixture did not speak the stream's new first line). Measured by CI on `aba0fbee2`: owned coverage 89.3 %, the box tests on a
real image green. The lab VM restarted on the published images at 21:47, healthy, and the phone opened Aura on them.
