# Visual Intelligence — source inventory and offline evidence

Date: 2026-11-30. Status: source inspection + offline contract tests, **not live acceptance**.
PR #307 head before this change: `359eff4b12151a3623e563285717993e89391881`;
base: `1a79089234e9f624cb010f6d3b2d448a2fa383ac`.
Current upstream also inspected during review: `65c347179ceed4a44da552b760355229d2606a38`.
Central method read: `Andy-PMS/metodo-andrea@90097b8656bff84e3bf1781cf102a9eac425f466`.
Work is in a separate clean checkout of the PR branch; existing checkouts were not edited.
The checkout is shallow: no conclusions about historical absence are drawn.

## Observed private skill boundary

Read through the authenticated Aura Governance / Competenze UI on this date, without
executing a skill, saving edits, calling a model or reading private Reel assets:

- `social-reel-creator-local`, body title V5.2, active;
- `social-reel-editorial-v6`, body title V6.1, active and always-on;
- `social-reel-visual-intelligence-v61`, body title V6.1, active.

These are operator-authored instruction skills, not public builtins. Social Studio is their
workflow name; Research & Trends, Media Librarian, Image Hunter, Video Hunter, Creative
Director, Quality Reviewer and Social Performance Analyst are roles, not seven measured
independent workers. Human Voice and Platform Intelligence are private workflow policies.
Their full text and project data are not included here. UI content hash was not exposed;
version labels are observed titles, not cryptographic deployment attestations.
The skills prescribe actual pixel inspection, real-export checks and no approval without
critical evidence. That instruction is not proof that a particular run loaded or obeyed it.
The cause of the reported Reel failures remains unmeasured.

## Reuse inventory

| Existing surface | What the code establishes | Boundary / remaining question |
| --- | --- | --- |
| `internal/assets/turn_media_loader.go` / `TurnMediaLoader.LoadContentPart` | Checks allowed IDs, owner, thread, size and digest; admits images/video | A new caller cannot skip these checks; original bytes are loaded in memory |
| `internal/llm/content_projection.go` / `ProjectContentPart` | Optional `ProjectionRequirement{Mandatory:true}` refuses missing modality | Inspected provider call sites in `openai_compat/request.go`, `chatgpt/media.go`, `anthropic/media.go` omit the requirement; existence of the sentinel alone does not make chat mandatory |
| `internal/agent/tools/read_file_image.go` / `attachImage` | Reads, decodes/downscales and adds image bytes to turn media | Outside a chat turn no media carrier exists; a successful tool read is not proof of delivery in the final provider request |
| `internal/llm/tool_media.go` | Holds up to 8 images per turn; nested runs get their own carrier | Images may be resent on later rounds; avoid an unbounded multi-frame conversation |
| `internal/assets/image_processor.go` | Shared `DescribeImageForRetrieval`: factual retrieval text, OCR, model metadata | Retrieval summary is not a per-requirement validation report; do not change its prompt globally |
| `internal/multimodal/vision.go`, `cmd/aura/vision_live.go` | Existing vision routing and runtime-selected reader | Not an automatic permission to switch to a billed external model; failures and no-route are distinct |
| `services/ingest/media.py` | Images/audio derived; CocoIndex content-hash memoization; video metadata only | Video extraction was deliberately disabled to avoid STT saturation; preserve that default |
| `internal/assets/audio_processor.go` | Shared transcription path with bounded retries | This interface returns text, not a timing/confidence contract for subtitles |
| `docs/document-ingestion.md` | Garage originals, identity-scoped ArcadeDB documents/passages and retrieval | Existing document retrieval is not itself a final semantic approval record |
| `cmd/aura/docs_mcp.go` | Publishes registry tools named `document_*` and `read_tool_output` | A new agent tool is not automatically exposed by this document-only MCP surface |
| `internal/skills/embed/filmcraft-aura/SKILL.md` | Timeline, frame rendering and MP4 export through existing MCP | No measured culinary/narrative semantic gate in that skill; command inventory at runtime remains required |

Source searches: `rg -n 'ProjectContentPart|ProjectionRequirement|Mandatory:' internal/llm`;
`rg -n 'memo|video|_content_sha' services/ingest/media.py`; inspect `read_file_image.go`,
`tool_media.go`, the processors and `docs_mcp.go`. Existing Python evaluation pattern:
`scripts/briefing_baseline.py` and its unittest suite; no existing reducer for this new
single-image requirement contract was found in the inspected surfaces.

## Existing measured work, with limits

- `2026-10-25-media-vision-primary-design.md` and its lab verification record demonstrate
  selected-model image reading for the recorded scenarios, not all models or this appliance.
- `2026-09-19-studio-media-editing-design.md` separates editing from native video input.
- `2026-11-28-vision-large-photo-resize-design.md` has measured candidate constraints;
  a design's existence is not proof that every proposed path is deployed. Pixel/decode and
  cgroup limits still matter even when inference is remote.

## Offline run

macOS, Python 3.9.6, standard library only; no Go executable installed on this workstation.
From `spikes/visual-semantic-gate`:

```sh
python3 make_fixtures.py
python3 -m unittest discover -p 'test_*.py' -v
python3 -m trace --count --missing --summary --coverdir /tmp/aura-visual-gate-coverage --module unittest discover -p 'test_*.py' -v
```

16 test methods executed, 0 failures, 0 skips. Checks include transport denial, unavailable
vision, fallback, incomplete requests, stale hashes, malformed observations, contradictory
requirements, abstention accounting, fixture reproduction, and scorer CLI failure on missing
cases. Inputs/receipts/model observations are simulated. PNG pair visually inspected.
Trace line coverage: `gate.py` 77/77 executable lines (100%); `make_fixtures.py` 38/39 (97%).
These are separate file measurements, not Aura coverage; scorer CLI runs in a subprocess
and is tested but is not included in those trace percentages. No branch-coverage claim.
An initial trace invocation of `test_gate.py` discovered zero tests; discarded. The explicit
unittest-discovery command above actually executed 16 tests and is the authoritative run.

`make quality`/`make quality-full`, Go race/coverage, live model evaluation, runtime isolation,
Documenti persistence, 16 GB peak RSS/latency and private Reel acceptance: **not run**.
No application Go/TS code is changed. Spike scripts are excluded by repository `ruff.toml`;
that exclusion is not a lint pass. Remote CI status must be read on the delivered SHA.
This evidence does not close the application's Definition of Done or establish that the
candidate beats the baseline. No model-performance score is reported from simulated outputs.
