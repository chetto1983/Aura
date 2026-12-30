# A skill is fetched in the person's own box, lab VM, 2026-12-30

Issue #419, fixed by #420 (`24cc91bd5`). Build `aura:lab-af1b8f651` (`d3d955681` of `documents-2`), the operator's own account. The skill was `anthropics/skills@internal-comms`, which was not installed before. A script on the VM listed the processes of Aura's container and of the box, twice or more a second, for 55 s and 75 s.

| Checked | Result |
|---|---|
| Install from Strumenti, Competenze, "Installa skill" (17:54) | installed in about 28 s |
| Install by asking Aura in a chat (17:57) | installed in 18 s, 2 steps, no card |
| `npx`, `npm`, `node`, `git` in Aura's container, both times | none |
| The same in `aura-box-…` | all of them |
| The variables the fetch saw | no name that looks like a secret, no value with `user:password@` |
| The work folder `/workspace/.aura-skill-install-…` | there during the fetch, gone after it |
| The six files, against the upstream repository | same SHA-256, mode 0600; staging empty |
| A source with an invented user and password in its address | not installed, nothing left behind; it was git that failed, after about 40 s: nothing refuses it before |
| "Elimina la mia skill internal-comms, solo quella", twice | one card each time, approved by the agent; the operator's `marketing-psychology` is still there |

**Found on the way:**

- The panel said the fetch runs in Aura's container, showed the folder on the server with the person's id, and told a failed install as a board that did not load. Fixed in `38e6c1bae`, seen at 18:15 on `aura:lab-938d94c31`: a skill that does not exist is told as not installed, and an installed one by its name.
- The card for the deletion shows the tool's own words: `skill_manage`, `action`, `delete`, `name`. Open, it goes with the last task of the Documents page.

**What it does not prove:** that an install is refused when the person has no box. Only `cmd/aura/skill_fetch_box_test.go` covers it, because Aura starts the box again by itself. Nor a skill whose install script tries to do harm: only a clean one was fetched.
