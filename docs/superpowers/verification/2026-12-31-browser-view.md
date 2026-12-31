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
