# Single-image semantic validation — candidate experiment

Date: 2026-11-30. Status: proposed experiment, not an accepted production design.
Evidence first: [source inventory and offline results](../verification/2026-11-30-visual-intelligence-inventory.md).
Executable contract: [spike and reproduction instructions](../../../spikes/visual-semantic-gate/README.md).

## Problem, goal and non-goals

Private editorial skills require pixels to support mandatory scene requirements. A fluent
description or a successful image tool invocation does not prove that the final model
request carried the image, or that the required subject was present. The reported private
Reel failures have not been reproduced; this experiment does not assign their cause.

Evaluate one image against explicit required statements, returning PASS, FAIL or UNVERIFIED
with observations. Do not infer date, locality or event authenticity from pixels alone.
No video, audio timing, final export approval, new indexer, private agent implementation,
paid routing change, MCP endpoint, automatic correction loop or production deployment here.

## Alternatives considered and decisions

1. **Existing skill + direct vision question (baseline).** One authorized image call asks
   for the verdict and reasons. Cheapest integration; keep this if the candidate adds no
   measured benefit. Existing selected-model vision remains the first reuse target.
2. **Structured observations + deterministic reduction (candidate).** Same image/model,
   one observation per required statement; runtime guards then deterministic status. This
   separates missing transport evidence from semantic disagreement, but still depends on
   model accuracy. The offline spike tests this contract, not its superiority.
3. **Independent judge/agent or local VLM service.** Deferred: additional cost, latency,
   resident memory and correlated errors are unjustified without a baseline comparison.

Choose only an offline candidate experiment now. Promotion to a native feature requires
the comparison below and a separately reviewed integration increment. No global change to
normal chat fallback behavior and no new retrieval-description prompt.

## Contract and proposed integration points

Input: authorized asset reference and a nonempty map of stable requirement IDs to statements.
Model output: one `SUPPORTED`, `CONTRADICTED` or `UNCERTAIN` observation and evidence per ID.
Malformed/missing observations, missing visual capability, forbidden routing, missing actual
image payload, textual fallback or incomplete requests produce UNVERIFIED. With valid visual
evidence, any contradiction produces FAIL; otherwise any uncertainty produces UNVERIFIED;
only support for every requirement produces PASS. Aesthetic scores cannot change this.

The spike consumes simulated trusted receipts. It is not a security API: callers can forge
those inputs. A future adapter must construct evidence internally and bind it to identity,
asset digest, requirements digest, prompt/policy version, run and actual provider request.
Source hash and transmitted-payload hash differ when images are resized. Never accept the
model's assertion that it received an image as transport evidence. No persisted PASS or
cross-user cache is implemented in this experiment.

Before coding that adapter, measure the existing route on the lab:

- Reuse `TurnMediaLoader.LoadContentPart` ownership/thread/allowlist/digest checks. Confirm
  the intended Documenti asset path supports the same authorization boundary; do not use
  arbitrary filesystem paths supplied by an MCP caller.
- Reuse image preparation and selected-model routing. At projection, pass
  `ProjectionRequirement{Mandatory:true}` for this operation; propagate
  `ErrMandatoryModalityUnavailable` as UNVERIFIED. Trace provider serialization as well:
  setting Mandatory in one helper does not prove the final request retained pixels.
- Inspect the `read_file`/ToolMedia route separately. Do not change all chat requests or
  merely add a prompt instruction. Test dropped, invalid and oversized payloads explicitly.
- Reuse the registry only if the experiment justifies a tool. `docs_mcp.go` currently
  exposes document tools; tool registration alone is not MCP publication. Specify and
  test the actual authorized MCP surface before promising cross-agent availability.
- Extend existing Documenti/Garage derivations only in a later spec. Future cache identity
  must include owner, asset hash, requirement digest, analysis/prompt version and model;
  reauthorize reads and invalidate approval after content or requirement changes. Preserve
  original content deduplication and existing ingest memoization.

## 16 GB appliance and optional remote inference

16 GB is the reference **whole appliance**, not a new model's RAM allowance. Initial
experiment: one image and one inference in flight; existing configured image limits and
bounded decode/downscale. No new resident model and no parallel Whisper/indexing workload.
Measure baseline and candidate process/cgroup peak memory, CPU, wall time and effects on
existing services before choosing numeric production budgets. Remote inference still
requires local download/decode/serialization memory; reject/defer oversized work safely.

Use a configured, authorized multimodal provider, including OpenRouter when permitted.
Local inference is optional when actually adequate; a 16 GB device need not host the VLM.
Text-only, unavailable or unauthorized routes yield UNVERIFIED. Never silently activate
a billed fallback. Record provider/model, pixel-delivery evidence, token usage and cost
(unknown values remain null), and enforce an operator-approved budget before live trials.
Capability metadata is useful for routing but requires an actual image probe for acceptance.
64/128 GB hosts may be measured later; no unmeasured speed or concurrency promises.

## Baseline, fixtures and acceptance

The spike supplies 3 generated PNGs and 8 labeled geometric cases. Four are development
cases and four are reserved public cases. They verify elementary semantics/protocol only;
they are not a hidden photographic benchmark. Run both frozen prompts on identical inputs
and generation settings, without expected labels, descriptive filenames or split metadata.
Use independently human-labeled licensed photographic holdouts for domain acceptance.

Report every case, confusion matrix, unsafe PASS, false rejection, abstention, latency,
memory and cost. Failed requests count as UNVERIFIED, never disappear from denominators.
Promotion requires no unsafe PASS on agreed critical cases, fewer unsafe approvals than
baseline (or a demonstrated transport defect fixed), no extra false rejection/abstention,
and resource/cost budgets agreed before evaluation. Expand the small corpus before claims
of superiority. If no benefit is demonstrated, drop the custom candidate and keep baseline.

Public fixtures/contract tests need no credentials. Live model runs are opt-in lab work,
not required network calls in CI. Private Reel 03/04 assets never enter the public repo;
record authorized lab outcomes, runtime SHA, sanitized hashes and limitations under
`docs/superpowers/verification/`. Synthetic tests do not satisfy the private Reel acceptance.

## Delivery increments and current result

1. Inventory: recorded, including private/public boundary and existing reuse points.
2. Offline contract, synthetic fixtures and scorer: implemented; 16 local tests pass.
3. Freeze benchmark and measure direct baseline/candidate on authorized lab: pending.
4. If justified, design/implement the native adapter with real transport, identity and MCP
   tests; then separately specify persistence, video/audio and exported-file gate: pending.

Rollback of this experiment is removing the spike/docs commit; it changes no runtime,
configuration, schema or service. No migration, model invocation or live project edit.
