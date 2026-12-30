# Background work (main chat, plan 2): live checks

Plan: `docs/superpowers/plans/2026-12-30-background-work.md`. Lab VM, the operator's signed-in
Chrome and Android phone (360 px), model mistral-5-flash. Every request is `[aura-misura]`.

## Task 1: the job leaves the chat and stands in "Attività"

**15:19-15:23, `aura:lab-74f0a938b`.** "Confronta tre mini PC per un server di casa e fammi un foglio
di calcolo. Fallo in sottofondo."
- The chat has her sentence only. Before it she tried the `task` tool, which was refused.
- The job's title stood under the figure 2 s after her answer. Row: title, "In corso", hour.
- The job ran 15:19:54-15:22:44, one attempt, at most 90,212 tokens in a request. "Fatto" was on the
  phone at 15:22:46 and on the desktop at 15:22:47, with no reload. Her answer with the sheet ended
  at 15:23:18.
- Faults: the phone's sheet opened at its top and did not follow; steps in the machine's words;
  "Ragionamento" between steps; equal lines repeated. Corrected in "Follow a job's steps on a phone,
  and say them in a person's words".

**15:43-15:46, `aura:lab-3dc91027b`.** "In sottofondo: cerca tre ricette di lasagne vegetariane, leggi
le pagine e fammi un riassunto con tempi e difficoltà."
- A page already open on the phone showed the title with no reload. The sheet reads as a list a person
  understands ("Lettura di una pagina: lacucinaitaliana.it"), in progress with Stop and then "Fatto".
- The long sheet of the first job opens at its end on the phone and scrolls by finger.
- Desktop in light and dark.

No approval card was raised.

**Not proved.** 320 px on a real device (the mock's tests only). A reader scrolled up while steps
arrive, on a real phone (Playwright only). Stop pressed on a running job. A job with more than one
worker. Any Apple device.

**Left open.** On a long job the sheet's name and close button are scrolled out of view. The calls of
a spreadsheet server stand one by one, in its own words. Her answer still shows a file's internal
path, and the files panel lists the worker's report by an internal name (Task 2).
