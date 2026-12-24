# Files on a phone, 2026-12-24

Asked by the operator the same day: on the phone the Craft apps are not for them, a file is only
downloaded; and the downloaded file should open in the phone's own apps. Commits: "Download office files
on a phone instead of opening their app" to "Rebuild the cockpit with files downloaded on a phone and
pages shown whole".

## Measured on the operator's Android phone, over ADB, with the installed app

Lab VM, `aura:lab-857a4c22d`. The test file is `prova.xlsx`, 4.83 kB.

| What | Result |
|---|---|
| Before: opening the spreadsheet for the first time | over 30 s, then GridCraft with its toolbar overlapping and the file's name hidden by two buttons |
| Its preview now | the name, "Aura apre questo file sul computer. Sul telefono scaricalo, poi aprilo con le tue app.", one download button; the header shows the whole name |
| Download, then *Apri* in Chrome's message | Android's choice of apps |
| The same after two downloads in a row | Chrome's own list of downloads |
| A generated page (`kpi.html`, `faro.html`) from Documents | failed: "Anteprima limitata a 256 KiB". After the render route, `aura:lab-b20756620`, desktop Chrome: `kpi.html` opens whole; the route answers 200 with the sealed policy for the four pages (266-267 kB) and 415 for the `.xlsx` and the `.md` |
| A shared link to such a page, `aura:lab-7c8393c4f`, internal tier, desktop Chrome | The four pages of the chat answer 200 (267-268 kB) and show; the `.xlsx` answers 415. **Failed:** the frame was 150 px high. Fixed in "Give a shared page its height" |
| A shared link to a page of 260 kB after that fix, `aura:lab-72dc10858`, internal tier, desktop Chrome | The page shows whole in a frame 742 px wide and 554 px high, sandboxed with scripts only; the link was then revoked: 404 |
| The same link revoked | 404 for the snapshot and for the page |

The copies downloaded by the run were deleted from the phone.

## Tests

- Vitest on the previews, the documents and the file manager; Go on the render route and its route table;
  Playwright `file-manager`, `tool-media-displays`, `stale-chunk` and `artifacts` on `chrome` and
  `mobile-chrome` against a disposable `aura serve`: 23 passed. The 11 cases that upload real files need an
  object store and run in CI.
- Two reviews (opus), one for each new route: no way found for a page served there to run with the person's
  session, or to reach another identity's file or one outside the shared snapshot.

## What this does not prove

- An iPhone, where the download goes to the share sheet.
- An image or a video on the phone without *Modifica*: only the unit tests say it.
- A public link: only its tests, and the internal link that shares its code.
- A phone held sideways: wider than 48rem, it still opens the Craft app.

Seen on the way, for the small faults: a shared chat shows the answer's raw `**` and backticks, and the file
manager is purple in the dark theme.
