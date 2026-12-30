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

**Left open, and closed with Task 2.** The sheet's name and close button scrolled out of view; the calls of a
spreadsheet server one by one; an internal path in her answer; the worker's report in the files panel.

## Task 2: the result waits its turn, and comes once with its files

`aura:lab-108730aad`, then `aura:lab-9ab50e24e` (documents 2 inside), database 0208, 21:07-21:40.

**On the desktop, a job and two questions meanwhile.** "In sottofondo: confronta tre macchine del caffè automatiche sotto
i 500 euro… e preparami un foglio di calcolo."
- The job ran 21:08:12-21:10:55. "Apri <a company's site> e dimmi in cinque righe…" was answered at 21:08:55, in 6 s and
  one step; 900 words on bread at 21:10:03. Neither holds a word of the job.
- The result's answer began by itself on the open page and ended at 21:12:05, with the sheet's card. No path, no id. After a
  reload: one answer, one card, one file in the panel.
- The job's sheet kept its title, state, close and Stop in view.

**`aura` restarted while a job ran.** Three museums of Turin, with a Markdown file: the job started at 21:14:04, `aura`
restarted at 21:14:18. The second attempt ended at 21:20:13 and one answer with the file was stored at 21:20:40. While two jobs
ran, the words under the figure were "2 lavori in corso".

**On Telegram.** Three breads without kneading: job 21:16:22-21:17:22, text and file in the chat at 21:18, once, and no
notice on the phone.

**The line to Telegram cut** (a firewall rule on the VM, 21:33:04-21:38:25). The job ended at 21:36:00. No model call was
made while the line was cut, one warning every 30 s; the answer began 15 s after the line was back, with its file, once. Its last
words were replaced by "Errore: memory capture durability barrier…": see below.

**On the phone.** One "Lavoro finito" for each of the two jobs of the cockpit, none for Telegram's. A tap opened that job's
chat and the notice went away.

**Faults found and corrected after these runs, by tests only:**
- The Artefatti panel, already open, did not list a job's file until a reload.
- A slow memory turned a stored answer into an error.

**Cards.** No approval card was raised.

**Not proved.** A card open when a job ends, two devices on one answer: tests only. An answer that runs out of time
while it still thinks: tests only. Any Apple device.

**Left open.** The first tap on a notice right after a deployment opened the main chat, because the phone's app was updating
itself, and lost four files to a network error. While she prepares the sheet herself she says "il confronto è pronto…" four
times; the sentences go away with a reload. She sent out the search and kept the sheet for herself: whether a job should be
sent out whole is Task 4's.

**After the publication, 23:57-00:08, `aura:lab-e628333f0`** (master 204613492 and documents 2), in the operator's Chrome,
in one chat with the files panel open all the time.
- **A job of two workers, and Stop.** A museum's file and ten recipes. The sheet showed "Parte 1" and "Parte 2"; Stop was
  pressed at 23:58:19, after the first had ended and while the second searched. The sheet said "Fermato", one answer at
  23:58:27 gave the museum's file and said that the recipes were interrupted. The file came into the open panel with no reload.
- **The memory frozen** (its container paused 23:59:18-00:00:33). A question sent at 23:59:49 was answered at 00:00:27, before
  the memory was back, with no error. The next answers were normal. The price was the wait: the turn's recall gave up after
  about 32 s.
- **The model out of reach** (a firewall rule on the VM, 00:03:33-00:04:24). The job failed three times and ended at 00:04:09.
  The answer about it could not be made either, and the chat said by itself, at 00:04:11: "Il lavoro «Otto polente a
  confronto» non è riuscito. Vuoi che riprovi?" After "Sì, ma bastano tre ricette" a new job ran 00:05:11-00:07:48 and its
  answer, with its file, came at 00:07:56.

No approval card was raised. **Left open:** with the memory frozen a turn waits half a minute before it goes on without it.
