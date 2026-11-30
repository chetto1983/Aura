# Single-image semantic gate — offline experiment

2026-11-30. **PARTIAL: contract tested; semantic accuracy and Aura integration unmeasured.**
This is a reviewable experiment for PR #307, not an installed MCP tool or production gate.
It imports no Aura credentials, opens no network connection and never calls a model.

## Run

Python 3.9+ standard library only, from this directory:

```sh
python3 -m unittest discover -p 'test_*.py' -v
python3 make_fixtures.py
python3 evaluate.py /path/to/recorded-results.json reserved
```

`gate.verdict(requirements, asset_hash, receipt, response)` is the candidate's executable
contract. `requirements` maps stable IDs to required statements. The model returns exactly
one observation per ID; it cannot supply the final verdict or compensate with aesthetics.
After transport guards, any contradiction yields FAIL; otherwise uncertainty yields
UNVERIFIED; only complete support yields PASS. Malformed or stale evidence is UNVERIFIED.

The runtime receipt schema is demonstrated in `test_gate.py`. Its booleans and identifiers
are **trusted simulated inputs**, not a real access-control boundary. In production the
authorized runtime, not the caller/model, must create this receipt from the actual outbound
request and completion. This prototype cannot prove that pixels were sent or understood,
does not authenticate a receipt, and does not protect against a forged/replayed receipt.
Source and transmitted-payload hashes are distinct because resizing changes bytes.
The future runtime must bind the result to owner, asset, requirement digest, run and version.

## Baseline before building

Use `baseline-prompt.txt` with one image and the required statements through the existing
authorized vision route. Record its explicit status and raw answer. Use the same model,
same input pixels, same requirements, same generation settings and equivalent budget with
`candidate-prompt.txt`; record raw observations and reduce them with `gate.verdict`.
The baseline gets the same transport/authorization preconditions; do not handicap it with
a text-only model. No independent judging model is required: humans label expected results.

The supplied corpus has 3 original generated PNGs and 8 cases (4 dev, 4 reserved).
The generator and images are contributed under this repository's MIT license; no private
media or third-party downloads. Strip `expected`, `split`, IDs that reveal the answer and
file names before presenting a case to the model. The labels belong only to the scorer.
Use opaque asset references. Record image hashes, prompt hash, model/provider, runtime SHA,
raw answers, exact token/cost data when available (otherwise null), and wall time separately.

These geometric cases test the protocol and elementary spatial semantics, **not** culinary
recognition, natural photography, video actions or the private Reels. The reserved split is
public and is not a hidden benchmark. Before a performance claim, freeze both prompts and
add independently labeled, licensed photographic holdouts not used for prompt tuning;
include domain mistakes, occlusion, ambiguous scenes and text that tries to instruct the
model. Do not claim the current 8 cases are a representative real-world benchmark.

`evaluate.py` accepts a JSON list of `{ "id": "...", "status": "PASS|FAIL|UNVERIFIED" }`.
Missing, duplicate, extra or invalid outcomes fail; do not drop failures from the denominator.
Report confusion matrix, unsafe PASS count, false rejections and abstentions. Its output
always says `live_accuracy_verified: false`: provenance of a run needs independent review.
An always-UNVERIFIED candidate is not a success. Promotion requires zero unsafe PASS in the
agreed critical set, fewer unsafe PASS than baseline (or a separately demonstrated concrete
transport failure fixed), no increased false rejections/abstentions, and declared cost/time
within the operator's agreed budget. If no advantage is measured, keep the simple baseline.
The 8-case suite cannot establish statistical superiority; expand and repeat before promotion.

## Scope and safety

- No adapter, parallel database, queue, new paid service or model selection policy.
- No private skill bodies, voice recordings, original Reel assets or account details.
- No claim that tests of simulated receipts demonstrate identity isolation in Aura.
- CI contract checks need no secrets or API calls. This branch documents the command;
  it does not add a workflow or claim that the existing CI discovers these spike tests.
- Live acceptance, 16 GB host/whole-stack resource measures, persistence, and real model
  evaluation remain pending. See the dated inventory and candidate design in `docs/`.
