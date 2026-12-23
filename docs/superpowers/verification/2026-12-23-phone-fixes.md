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
