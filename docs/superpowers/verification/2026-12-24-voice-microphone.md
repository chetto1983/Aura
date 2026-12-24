# The voice mode's microphone, 2026-12-24

**Asked by the operator:** in the full-screen voice mode Aura cut herself off while speaking; the
microphone goes off while she speaks.

**Commits:** "Switch the microphone off while Aura thinks and answers", "Open the microphone again when
the person tries again".

## Measured on the operator's phone (Android, Chrome; numbers only, nothing recorded)

Levels are Aura's own scale: the loudness (RMS) times four.

| What | Level |
|---|---|
| Quiet room, three runs of 12 to 20 s | near 0; one sound in the room reached 0.49 |
| Aura's voice from the phone's speaker, at its loudest | 0.02 to 0.10 |
| The operator's voice | 0.15 to 1.0, and 0.00 between phrases |
| The operator's pauses inside one thought | 2 to 9 s |
| The old limit for "the person is talking over her" | 0.18 for three samples, a sixth of a second |

So her own echo alone does not explain the cuts; a sound in the room or the person's own voice does.

## Checked

- **Unit tests:** the voice folder, 101 pass. With a loud room the answer goes on until "Interrompi" is
  pressed; the microphone hears again on the person's turn and after an answer that ends by itself; it is
  off after an error; "Riprova" after a refused permission opens it.
- **Browser** (`web/e2e/voice.spec.ts`, a disposable Aura): 50 of 50, five rounds on a desktop and on a
  phone's size, one at a time. In an earlier run with eight at once on a loaded computer, one dictation
  test ran out of time.
- **Review:** the microphone change approved, no fault in it. The refused permission was an older fault
  that the review found.

## Not proven

- The operator's own run of the voice mode on the lab VM: asked for, not yet answered.
- "Riprova" on a real phone, a noisy room, an iPhone.
- The phone may keep its recording mark lit while the microphone is off: the device stays open, so that
  the first syllable of the next turn is not lost.
