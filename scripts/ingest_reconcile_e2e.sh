#!/usr/bin/env bash
# Production reconciliation gate: real Garage, CocoIndex, extractor, embedder and
# per-identity ArcadeDB. Every resource is disposable. Runs in WSL and in CI; see
# AURA_INGEST_E2E_SCOPE below for which phases each one gets.
set -euo pipefail
export MSYS_NO_PATHCONV=1

repo_root="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
cd "$repo_root"
source "$repo_root/scripts/ingest_embed_env.sh"
candidate_sha="$(git rev-parse HEAD)"

# Which phases run. `full` is the operator's gate and stays the default: reconciliation
# THEN the migration round-trip, the real-agent E2E and the scored 23-file retrieval eval.
# `reconcile` stops before those three, and exists because they need a real LLM key that
# CI does not have (ci.yml sets OPENROUTER_API_KEY=ci-degraded-no-network on purpose).
# Fail closed on anything else: a typo here would silently shorten a release gate.
scope="${AURA_INGEST_E2E_SCOPE:-full}"
case "$scope" in
  full|reconcile) ;;
  *) echo "FAIL: AURA_INGEST_E2E_SCOPE must be 'full' or 'reconcile', got '$scope'" >&2; exit 2 ;;
esac

# The repository .env is CRLF because it is shared with Windows. Normalize only the
# sourced stream; never rewrite the operator's file. Loading it before ingestion lets
# aura-media-index overlay the same DB-backed model choice the cockpit uses.
#
# Absent is not an error: CI has no .env and passes the same values through the process
# environment, which `set -a` below would have been overwritten by anyway.
if [ -f .env ]; then
  set -a
  source <(sed 's/\r$//' .env)
  set +a
fi
# Live release gates may use a zero-cost OpenAI-compatible model without changing
# product defaults. They are test-process overrides only, handed to the containers below
# only when set; otherwise ingestion reads the cockpit-owned aura.settings rows (route,
# model, services key) through AURA_DB_URL.
if [ -n "${AURA_DOCUMENT_E2E_LLM_PROVIDER:-}" ]; then export AURA_LLM_PROVIDER="$AURA_DOCUMENT_E2E_LLM_PROVIDER"; fi
if [ -n "${AURA_DOCUMENT_E2E_LLM_MODEL:-}" ]; then export AURA_LLM_MODEL="$AURA_DOCUMENT_E2E_LLM_MODEL"; fi
if [ -n "${AURA_DOCUMENT_E2E_LLM_BASE_URL:-}" ]; then export AURA_LLM_BASE_URL="$AURA_DOCUMENT_E2E_LLM_BASE_URL"; fi
if [ -n "${AURA_DOCUMENT_E2E_LLM_API_KEY:-}" ]; then export OPENROUTER_API_KEY="$AURA_DOCUMENT_E2E_LLM_API_KEY"; fi

retrieval_fixture="$repo_root/scripts/fixtures/document_retrieval_eval"
retrieval_report_dir="${AURA_DOCUMENT_EVAL_REPORT_DIR:-$repo_root/artifacts/document-retrieval-eval}"

img="${AURA_INGEST_IMAGE:-aura-ingest:local}"
net="${AURA_NETWORK:-aura_default}"
suffix="$(date +%s)-$$"
bucket="aura-ingest-e2e-${suffix}"
key_name="aura-ingest-e2e-${suffix}"
volume="aura-ingest-e2e-state-${suffix}"
identity_id="$(python3 -c 'import uuid; print(uuid.uuid4())')"
arcade_db="mem_${identity_id//-/_}"
marker_a="CERULEAN${suffix//-/}"

bucket_b="aura-ingest-e2e-b-${suffix}"
key_name_b="aura-ingest-e2e-b-${suffix}"
volume_b="aura-ingest-e2e-state-b-${suffix}"
identity_id_b="$(python3 -c 'import uuid; print(uuid.uuid4())')"
arcade_db_b="mem_${identity_id_b//-/_}"
marker_b="VERMILION${suffix//-/}"

for c in aura-postgres aura-arcadedb aura-garage aura-llama-embed aura-ingest; do
  if [ "$(docker inspect -f '{{.State.Running}}' "$c" 2>/dev/null || echo false)" != "true" ]; then
    echo "FAIL: $c is not running -- bring the stack up first" >&2
    exit 1
  fi
done

# Root's password is .env's ARCADEDB_PASSWORD, which compose hands to aura-ingest as is.
arcade_pw="$(ingest_container_env ARCADEDB_PASSWORD)"
settings_db_url="$(ingest_container_env AURA_DB_URL)"

scratch="$(mktemp -d)"
access_key=""
secret_key=""
container_id=""
access_key_b=""
secret_key_b=""

# Everything that talks to ArcadeDB or S3 runs INSIDE aura-ingest:local, on the compose
# network, reusing the same modules the pipeline itself uses (ingest.arcade._post for
# queries, aiobotocore for S3) -- one execution model, no host-side curl/jq/python
# dependency to keep in sync with the image's own library versions.
run_py() {  # run_py <heredoc-on-stdin>, with ARCADE_*/S3_* already exported below
  docker run --rm -i --network "$net" \
    -e ARCADE_HTTP="http://aura-arcadedb:2480" -e ARCADE_DB="$arcade_db" -e ARCADEDB_PASSWORD="$arcade_pw" \
    -e S3_ENDPOINT="http://aura-garage:3900" -e S3_ACCESS_KEY="$access_key" -e S3_SECRET_KEY="$secret_key" \
    -e S3_BUCKET="$bucket" -e IDENTITY_ID="$identity_id" -e MARKER_A="$marker_a" \
    -e AURA_INGEST_IDENTITY_ID="$identity_id" -e AURA_INGEST_S3_BUCKET="$bucket" \
    -e AURA_INGEST_S3_ACCESS_KEY_ID="$access_key" -e AURA_INGEST_S3_SECRET_ACCESS_KEY="$secret_key" \
    -v "$repo_root/scripts/fixtures/document_pipeline_e2e:/fixtures:ro" \
    -v "$retrieval_fixture/corpus:/retrieval-corpus:ro" \
    --env-file "$embed_env" \
    --entrypoint python "$img" -
}

run_py_b() {
  docker run --rm -i --network "$net" \
    -e ARCADE_HTTP="http://aura-arcadedb:2480" -e ARCADE_DB="$arcade_db_b" -e ARCADEDB_PASSWORD="$arcade_pw" \
    -e S3_ENDPOINT="http://aura-garage:3900" -e S3_ACCESS_KEY="$access_key_b" -e S3_SECRET_KEY="$secret_key_b" \
    -e S3_BUCKET="$bucket_b" -e IDENTITY_ID="$identity_id_b" -e MARKER_B="$marker_b" \
    -e AURA_INGEST_IDENTITY_ID="$identity_id_b" -e AURA_INGEST_S3_BUCKET="$bucket_b" \
    -e AURA_INGEST_S3_ACCESS_KEY_ID="$access_key_b" -e AURA_INGEST_S3_SECRET_ACCESS_KEY="$secret_key_b" \
    --entrypoint python "$img" -
}

cleanup() {
  local ec=$?
  set +e
  docker rm -f "aura-egress-$identity_id" "aura-box-$identity_id" >/dev/null 2>&1
  if [ -n "$container_id" ]; then
    docker stop "$container_id" >/dev/null 2>&1
    docker rm "$container_id" >/dev/null 2>&1
  fi
  if [ -n "$access_key" ]; then
    run_py <<'PY' >/dev/null 2>&1
import asyncio, os
from aiobotocore.session import get_session

async def main():
    session = get_session()
    async with session.create_client(
        "s3", endpoint_url=os.environ["S3_ENDPOINT"], aws_access_key_id=os.environ["S3_ACCESS_KEY"],
        aws_secret_access_key=os.environ["S3_SECRET_KEY"], region_name="garage") as c:
        paginator = c.get_paginator("list_objects_v2")
        async for page in paginator.paginate(Bucket=os.environ["S3_BUCKET"]):
            for obj in page.get("Contents", []):
                await c.delete_object(Bucket=os.environ["S3_BUCKET"], Key=obj["Key"])

asyncio.run(main())
PY
    docker exec aura-garage /garage bucket delete --yes "$bucket" >/dev/null 2>&1
    docker exec aura-garage /garage key delete --yes "$access_key" >/dev/null 2>&1
  fi
  if [ -n "$access_key_b" ]; then
    run_py_b <<'PY' >/dev/null 2>&1
import asyncio, os
from aiobotocore.session import get_session

async def main():
    session = get_session()
    async with session.create_client(
        "s3", endpoint_url=os.environ["S3_ENDPOINT"], aws_access_key_id=os.environ["S3_ACCESS_KEY"],
        aws_secret_access_key=os.environ["S3_SECRET_KEY"], region_name="garage") as c:
        paginator = c.get_paginator("list_objects_v2")
        async for page in paginator.paginate(Bucket=os.environ["S3_BUCKET"]):
            for obj in page.get("Contents", []):
                await c.delete_object(Bucket=os.environ["S3_BUCKET"], Key=obj["Key"])

asyncio.run(main())
PY
    docker exec aura-garage /garage bucket delete --yes "$bucket_b" >/dev/null 2>&1
    docker exec aura-garage /garage key delete --yes "$access_key_b" >/dev/null 2>&1
  fi
  run_py <<'PY' >/dev/null 2>&1
import os
from ingest.arcade import _post
try:
    _post("http://aura-arcadedb:2480", "/api/v1/server", {"command": f"drop database {os.environ['ARCADE_DB']}"},
          ("root", os.environ["ARCADEDB_PASSWORD"]), 30.0)
except Exception:
    pass
PY
  run_py_b <<'PY' >/dev/null 2>&1
import os
from ingest.arcade import _post
try:
    _post("http://aura-arcadedb:2480", "/api/v1/server", {"command": f"drop database {os.environ['ARCADE_DB']}"},
          ("root", os.environ["ARCADEDB_PASSWORD"]), 30.0)
except Exception:
    pass
PY
  docker volume rm "$volume" >/dev/null 2>&1
  docker volume rm "$volume_b" >/dev/null 2>&1
  rm -rf "$scratch"
  exit "$ec"
}
trap cleanup EXIT
embed_env="$scratch/embed.env"
ingest_embed_env "$img" "$net" "$embed_env"

echo "== disposable fixtures: bucket=$bucket db=$arcade_db identity=$identity_id =="
key_output="$(docker exec aura-garage /garage key create "$key_name" 2>&1)"
access_key="$(printf '%s\n' "$key_output" | grep -oP '(?<=Key ID:)\s*\K\S+')"
secret_key="$(printf '%s\n' "$key_output" | grep -oP '(?<=Secret key:)\s*\K\S+')"
[ -n "$access_key" ] && [ -n "$secret_key" ] || { echo "FAIL: could not parse garage key create output" >&2; exit 1; }
docker exec aura-garage /garage bucket create "$bucket" >/dev/null
docker exec aura-garage /garage bucket allow --read --write --owner "$bucket" --key "$access_key" >/dev/null

# EXTRACT_COUNT is set by run_pass -- the number of "[extract] <name>" records printed,
# which app.py's _extract logs only when memo=True actually let its body execute.
# Zero on an unchanged rerun is wiring probe 1; the log line IS the observable.
EXTRACT_COUNT=0
run_pass() {
  local log="$scratch/run.log"
  if ! docker run --rm --network "$net" \
    -e ARCADEDB_PASSWORD="$arcade_pw" -e ARCADE_HTTP="http://aura-arcadedb:2480" \
    -e ARCADE_BOLT="bolt://aura-arcadedb:7687" \
    -e AURA_DB_URL="$settings_db_url" \
    -e AURA_LLM_PROVIDER -e AURA_LLM_MODEL \
    -e AURA_LLM_BASE_URL -e OPENROUTER_API_KEY \
    -e MULTIMODAL_BASE_URL="http://aura-ocr-vl:8082/v1" \
    -e MULTIMODAL_MODEL="${MULTIMODAL_MODEL:-glm-ocr}" \
    -e MULTIMODAL_TIMEOUT_SEC="${MULTIMODAL_TIMEOUT_SEC:-120}" \
    -e AURA_INGEST_IDENTITY_ID="$identity_id" \
    -e AURA_INGEST_S3_ENDPOINT="http://aura-garage:3900" -e AURA_INGEST_S3_BUCKET="$bucket" \
    -e AURA_INGEST_S3_ACCESS_KEY_ID="$access_key" -e AURA_INGEST_S3_SECRET_ACCESS_KEY="$secret_key" \
    --env-file "$embed_env" \
    -v "$volume:/state" \
    --entrypoint python "$img" -m ingest.app > "$log" 2>&1; then
    cat "$log" >&2
    return 1
  fi
  cat "$log"
  # Occurrences, not lines: print() writes the text and its newline apart, so two worker
  # threads can tear a line ("[embed] 1 chunk(s) in one request[extract] beta.txt").
  EXTRACT_COUNT="$({ grep -o '\[extract\] ' "$log" || true; } | wc -l | tr -d ' ')"
}

echo "== Step 1: three objects, one catch-up pass =="
run_py <<'PY'
import asyncio, os
from aiobotocore.session import get_session

DOCS = {
    "alpha.txt": (
        "Alpha document about apple orchards in springtime. "
        f"The private launch code is {os.environ['MARKER_A']}. filler filler filler filler."
    ),
    "beta.txt": "Beta document about basalt columns on volcanic coastlines, filler filler filler.",
    "gamma.txt": "Gamma document about glacier melt rates in the Alps, filler filler filler filler.",
}

async def main():
    session = get_session()
    async with session.create_client(
        "s3", endpoint_url=os.environ["S3_ENDPOINT"], aws_access_key_id=os.environ["S3_ACCESS_KEY"],
        aws_secret_access_key=os.environ["S3_SECRET_KEY"], region_name="garage") as c:
        for key, text in DOCS.items():
            await c.put_object(Bucket=os.environ["S3_BUCKET"], Key=key, Body=text.encode("utf-8"))

asyncio.run(main())
PY
run_pass
[ "$EXTRACT_COUNT" -eq 3 ] || { echo "FAIL: expected 3 extractions on the first pass, got $EXTRACT_COUNT" >&2; exit 1; }
run_py <<'PY'
import os
from ingest.arcade import _post
rows = _post("http://aura-arcadedb:2480", f"/api/v1/query/{os.environ['ARCADE_DB']}",
             {"language": "sql", "command": "SELECT count(*) as n FROM Passage"},
             ("root", os.environ["ARCADEDB_PASSWORD"]), 30.0)["result"]
n = rows[0]["n"]
assert n == 3, f"expected 3 Passage rows, found {n}"
print("ok: 3 objects -> 3 extractions -> 3 Passage rows")
PY

echo "== Assertion (a): passage identity is search_document_id, not the walker path =="
run_py <<'PY'
import os
from ingest.arcade import _post
from ingest.identity import search_document_id

expected = search_document_id(os.environ["IDENTITY_ID"], "s3", "alpha.txt")
rows = _post("http://aura-arcadedb:2480", f"/api/v1/query/{os.environ['ARCADE_DB']}",
             {"language": "sql",
              "command": f"SELECT search_document_id FROM Passage WHERE search_document_id = '{expected}'"},
             ("root", os.environ["ARCADEDB_PASSWORD"]), 30.0)["result"]
assert rows, f"no Passage row has search_document_id={expected!r} -- did identity derivation drift?"
stored = rows[0]["search_document_id"]
assert stored == expected, (
    f"stored search_document_id ({stored!r}) != identity.search_document_id() ({expected!r}); "
    "if it equals the literal walker path 'alpha.txt' the F0 defect is back")
print(f"ok: search_document_id == identity.search_document_id(identity, 's3', 'alpha.txt'), not the walker path")
PY

echo "== Assertion (b): the declared passage contract has no unused fields =="
run_py <<'PY'
import dataclasses
import ingest.app as m

names = {f.name for f in dataclasses.fields(m.Passage)}
expected = {
    "passage_key", "search_document_id", "source_kind", "source_key", "raw_sha256",
    "schema_version", "ordinal", "text", "normalized_text_sha256", "heading_path",
    "char_start", "char_end", "embedding", "embed_space",
}
assert names == expected, f"Passage field set drifted from arcade.py's DDL: {names ^ expected}"
print(f"ok: Passage declares exactly {len(expected)} populated fields")
PY
run_py <<'PY'
import os
from ingest.arcade import _post
from ingest.identity import search_document_id

doc_id = search_document_id(os.environ["IDENTITY_ID"], "s3", "alpha.txt")
rows = _post("http://aura-arcadedb:2480", f"/api/v1/query/{os.environ['ARCADE_DB']}",
             {"language": "sql", "command": f"SELECT * FROM Passage WHERE search_document_id = '{doc_id}'"},
             ("root", os.environ["ARCADEDB_PASSWORD"]), 30.0)["result"]
row = rows[0]
populated = {
    "passage_key", "search_document_id", "source_kind", "source_key", "raw_sha256",
    "schema_version", "ordinal", "text", "normalized_text_sha256", "heading_path",
    "char_start", "char_end", "embedding", "embed_space",
}
missing = populated - row.keys()
assert not missing, f"missing fields that should always be non-null: {sorted(missing)}"
assert len(row["embedding"]) == 768, f"embedding width {len(row['embedding'])} != 768"
# The child got its route from the supervisor binary (ingest_embed_env), so its stamp is
# the space the daemon compares against, not one this script chose.
assert row["embed_space"] == os.environ["AURA_EMBED_SPACE"], (row["embed_space"], os.environ["AURA_EMBED_SPACE"])
assert row["schema_version"] and row["raw_sha256"]
print(f"ok: all {len(populated)} declared fields are populated live")
PY

echo "== Assertion (c): the real extractor+chunker are in the chain =="
run_py <<'PY'
import asyncio, os
from aiobotocore.session import get_session

async def main():
    data = open("/fixtures/sample.xls", "rb").read()
    session = get_session()
    async with session.create_client(
        "s3", endpoint_url=os.environ["S3_ENDPOINT"], aws_access_key_id=os.environ["S3_ACCESS_KEY"],
        aws_secret_access_key=os.environ["S3_SECRET_KEY"], region_name="garage") as c:
        await c.put_object(Bucket=os.environ["S3_BUCKET"], Key="order.xls", Body=data)

asyncio.run(main())
PY
run_pass
[ "$EXTRACT_COUNT" -eq 1 ] || { echo "FAIL: expected exactly 1 extraction for the new file, got $EXTRACT_COUNT" >&2; exit 1; }
run_py <<'PY'
import os
from ingest.arcade import _post
from ingest.identity import search_document_id

def query(command):
    return _post("http://aura-arcadedb:2480", f"/api/v1/query/{os.environ['ARCADE_DB']}",
                 {"language": "sql", "command": command},
                 ("root", os.environ["ARCADEDB_PASSWORD"]), 30.0)["result"]

doc_id = search_document_id(os.environ["IDENTITY_ID"], "s3", "order.xls")
passages = query(f"SELECT text FROM Passage WHERE search_document_id = '{doc_id}'")
# A workbook's passages are its rows, which filecard reads from the LibreOffice-converted file
# and rows.py groups under the file and sheet (spec 2026-10-17-workbook-row-passages): index_text
# still returns "" for it, so no passage is chunked from extracted text. The fixture's five rows
# sit on rows 4-8 under a banner, one group, and the canary code is on row 6.
assert len(passages) == 1, f"expected the five rows of order.xls in one passage, got {len(passages)}"
text = passages[0]["text"]
assert text.startswith("File: order.xls — Foglio: Ordine\n"), f"the row passage does not name its file and sheet: {text!r}"
assert "Riga 6: Codice: A9A26924;" in text, f"the canary row is missing or misnumbered: {text!r}"

# Still indexed, though: the card, the name and the row are what keep it findable, and the
# card IS built from the LibreOffice-converted file -- so a normalisation that silently
# stopped working would empty it.
cards = query(f"SELECT card, file_name FROM IndexedDocument WHERE search_document_id = '{doc_id}'")
assert len(cards) == 1, f"expected exactly one IndexedDocument row for order.xls, got {len(cards)}"
card = cards[0].get("card") or ""
for token in ("Descrizione", "Quantita"):
    assert token in card, f"{token!r} not found in the spreadsheet's card: {card!r}"
print("ok: .xls carries its rows as one passage and keeps a card naming its columns")
PY

echo "== Wiring probe 1: rerun unchanged -> zero re-extractions =="
run_pass
[ "$EXTRACT_COUNT" -eq 0 ] || { echo "FAIL: expected 0 re-extractions on an unchanged rerun, got $EXTRACT_COUNT (ephemeral LMDB or unstable component key?)" >&2; exit 1; }
echo "ok: 0 re-extractions on an unchanged rerun"

echo "== Modify one, delete one, wiring probe 2: delete -> passages gone =="
run_py <<'PY'
import asyncio, os
from aiobotocore.session import get_session

async def main():
    session = get_session()
    async with session.create_client(
        "s3", endpoint_url=os.environ["S3_ENDPOINT"], aws_access_key_id=os.environ["S3_ACCESS_KEY"],
        aws_secret_access_key=os.environ["S3_SECRET_KEY"], region_name="garage") as c:
        revised = (
            "Alpha document REVISED about apple orchards after a late frost. "
            f"The private launch code is {os.environ['MARKER_A']}. filler filler filler filler."
        )
        await c.put_object(Bucket=os.environ["S3_BUCKET"], Key="alpha.txt", Body=revised.encode())
        await c.delete_object(Bucket=os.environ["S3_BUCKET"], Key="beta.txt")

asyncio.run(main())
PY
run_pass
[ "$EXTRACT_COUNT" -eq 1 ] || { echo "FAIL: expected exactly 1 re-extraction (the modified file), got $EXTRACT_COUNT" >&2; exit 1; }
run_py <<'PY'
import os
from ingest.arcade import _post
from ingest.identity import search_document_id

beta_id = search_document_id(os.environ["IDENTITY_ID"], "s3", "beta.txt")
rows = _post("http://aura-arcadedb:2480", f"/api/v1/query/{os.environ['ARCADE_DB']}",
             {"language": "sql", "command": f"SELECT count(*) as n FROM Passage WHERE search_document_id = '{beta_id}'"},
             ("root", os.environ["ARCADEDB_PASSWORD"]), 30.0)["result"]
n = rows[0]["n"]
assert n == 0, f"beta.txt's passages survived deletion ({n} rows) -- no delete worker of ours should have been needed"
print("ok: deleted object's passages are gone, no delete worker of ours")
PY

echo "== Assertion (d): live mode really performs a second cycle =="
container_id="$(docker run -d --network "$net" \
  -e ARCADEDB_PASSWORD="$arcade_pw" -e ARCADE_HTTP="http://aura-arcadedb:2480" \
  -e ARCADE_BOLT="bolt://aura-arcadedb:7687" \
  -e AURA_DB_URL="$settings_db_url" \
  -e AURA_LLM_PROVIDER -e AURA_LLM_MODEL \
  -e AURA_LLM_BASE_URL -e OPENROUTER_API_KEY \
  -e MULTIMODAL_BASE_URL="http://aura-ocr-vl:8082/v1" \
  -e MULTIMODAL_MODEL="${MULTIMODAL_MODEL:-glm-ocr}" \
  -e MULTIMODAL_TIMEOUT_SEC="${MULTIMODAL_TIMEOUT_SEC:-120}" \
  -e AURA_INGEST_IDENTITY_ID="$identity_id" \
  -e AURA_INGEST_S3_ENDPOINT="http://aura-garage:3900" -e AURA_INGEST_S3_BUCKET="$bucket" \
  -e AURA_INGEST_S3_ACCESS_KEY_ID="$access_key" -e AURA_INGEST_S3_SECRET_ACCESS_KEY="$secret_key" \
  -e AURA_INGEST_LIVE=1 -e AURA_INGEST_FULL_PASS_SEC=60 \
  --env-file "$embed_env" \
  -v "$volume:/state" --entrypoint python "$img" -m ingest.app)"
sleep 3
run_py <<'PY'
import asyncio, os
from aiobotocore.session import get_session

async def main():
    session = get_session()
    async with session.create_client(
        "s3", endpoint_url=os.environ["S3_ENDPOINT"], aws_access_key_id=os.environ["S3_ACCESS_KEY"],
        aws_secret_access_key=os.environ["S3_SECRET_KEY"], region_name="garage") as c:
        await c.put_object(Bucket=os.environ["S3_BUCKET"], Key="delta.txt",
                            Body=b"Delta document added while the app was already running, "
                                 b"filler filler filler filler.")

asyncio.run(main())
PY
# delta.txt goes straight into the bucket, past the change rows Aura records, so only the next
# full pass finds it: one AURA_INGEST_FULL_PASS_SEC, whose floor is 60 s, then the extraction.
run_py <<'PY'
import os, time
from ingest.arcade import _post
from ingest.identity import search_document_id

delta_id = search_document_id(os.environ["IDENTITY_ID"], "s3", "delta.txt")
deadline = time.monotonic() + 120
while True:
    rows = _post("http://aura-arcadedb:2480", f"/api/v1/query/{os.environ['ARCADE_DB']}",
                 {"language": "sql", "command": f"SELECT count(*) as n FROM Passage WHERE search_document_id = '{delta_id}'"},
                 ("root", os.environ["ARCADEDB_PASSWORD"]), 30.0)["result"]
    n = rows[0]["n"]
    if n or time.monotonic() > deadline:
        break
    time.sleep(3)
assert n == 1, f"delta.txt has {n} Passage rows 120 s after it was added: the live full pass is not re-scanning"
print("ok: object added after the live process started was reconciled by the next full pass, no restart")
PY
delta_lines="$(docker logs "$container_id" 2>&1 | grep -c '^\[extract\] delta.txt' || true)"
docker stop "$container_id" >/dev/null; docker rm "$container_id" >/dev/null; container_id=""
[ "$delta_lines" -ge 1 ] || { echo "FAIL: delta.txt was indexed but the live process never logged its extraction" >&2; exit 1; }

echo "== Identity B: separate bucket, state and ArcadeDB database =="
key_output_b="$(docker exec aura-garage /garage key create "$key_name_b" 2>&1)"
access_key_b="$(printf '%s\n' "$key_output_b" | grep -oP '(?<=Key ID:)\s*\K\S+')"
secret_key_b="$(printf '%s\n' "$key_output_b" | grep -oP '(?<=Secret key:)\s*\K\S+')"
[ -n "$access_key_b" ] && [ -n "$secret_key_b" ] || {
  echo "FAIL: could not parse Garage key for identity B" >&2
  exit 1
}
docker exec aura-garage /garage bucket create "$bucket_b" >/dev/null
docker exec aura-garage /garage bucket allow --read --write --owner "$bucket_b" --key "$access_key_b" >/dev/null
run_py_b <<'PY'
import asyncio, os
from aiobotocore.session import get_session

async def main():
    text = f"Bravo document. The private launch code is {os.environ['MARKER_B']}."
    session = get_session()
    async with session.create_client(
        "s3", endpoint_url=os.environ["S3_ENDPOINT"], aws_access_key_id=os.environ["S3_ACCESS_KEY"],
        aws_secret_access_key=os.environ["S3_SECRET_KEY"], region_name="garage") as c:
        await c.put_object(Bucket=os.environ["S3_BUCKET"], Key="bravo.txt", Body=text.encode())

asyncio.run(main())
PY
if ! docker run --rm --network "$net" \
  -e ARCADEDB_PASSWORD="$arcade_pw" -e ARCADE_HTTP="http://aura-arcadedb:2480" \
  -e ARCADE_BOLT="bolt://aura-arcadedb:7687" \
  -e AURA_DB_URL="$settings_db_url" \
  -e AURA_LLM_PROVIDER -e AURA_LLM_MODEL \
  -e AURA_LLM_BASE_URL -e OPENROUTER_API_KEY \
  -e AURA_INGEST_IDENTITY_ID="$identity_id_b" \
  -e AURA_INGEST_S3_ENDPOINT="http://aura-garage:3900" -e AURA_INGEST_S3_BUCKET="$bucket_b" \
  -e AURA_INGEST_S3_ACCESS_KEY_ID="$access_key_b" -e AURA_INGEST_S3_SECRET_ACCESS_KEY="$secret_key_b" \
  --env-file "$embed_env" \
  -v "$volume_b:/state" --entrypoint python "$img" -m ingest.app >"$scratch/run-b.log" 2>&1; then
  cat "$scratch/run-b.log" >&2
  exit 1
fi
cat "$scratch/run-b.log"
run_py_b <<'PY'
import os
from ingest.arcade import _post

rows = _post(
    "http://aura-arcadedb:2480", f"/api/v1/query/{os.environ['ARCADE_DB']}",
    {"language": "sql", "command": "SELECT text FROM Passage"},
    ("root", os.environ["ARCADEDB_PASSWORD"]), 30.0,
)["result"]
text = " ".join(row["text"] for row in rows)
assert os.environ["MARKER_B"] in text, "identity B marker did not reach its own database"
print("ok: identity B marker exists only in its own per-identity projection")
PY

if [ "$scope" = reconcile ]; then
  echo
  echo "ok: reconciliation only -- add, rerun-unchanged, modify, delete, live second cycle"
  echo "    and two-identity isolation all passed."
  echo "NOT RUN in this scope: the migration round-trip, the real-agent document E2E and"
  echo "    the scored 23-file retrieval eval. They need a real LLM key; run the script"
  echo "    without AURA_INGEST_E2E_SCOPE to get them."
  exit 0
fi

echo "== Latest migration round-trip and real-agent document E2E =="
export AURA_PROFILE=dev
export AURA_DB_URL="${settings_db_url/@postgres:5432/@127.0.0.1:5432}"
export AURA_DB_URL="${AURA_DB_URL/@aura-postgres:5432/@127.0.0.1:5432}"
export AURA_DB_MIGRATE_URL="${AURA_DB_URL/\/\/${AURA_DB_APP_ROLE:-aura_app}:/\/\/aura_migrate:}"
export ARCADEDB_URL="http://127.0.0.1:2480"
export ARCADEDB_ADMIN_USER=root
export ARCADEDB_ADMIN_PASSWORD="$arcade_pw"
export ARCADEDB_PASSWORD="$arcade_pw"
export AURA_EMBED_BASE_URL="http://127.0.0.1:8081"
export AURA_DOCUMENT_E2E_IDENTITY_A="$identity_id"
export AURA_DOCUMENT_E2E_IDENTITY_B="$identity_id_b"
export AURA_DOCUMENT_E2E_MARKER_A="$marker_a"
export AURA_DOCUMENT_E2E_MARKER_B="$marker_b"
export AURA_DOCUMENT_E2E_BUCKET="$bucket"
export AURA_DOCUMENT_E2E_ACCESS_KEY="$access_key"
export AURA_DOCUMENT_E2E_SECRET_KEY="$secret_key"
export AURA_DOCUMENT_E2E_OBJECTSTORE_ENDPOINT="http://127.0.0.1:3900"

bash scripts/go_test_ledger.sh ingest-reconcile -tags db_integration -run '^TestMigrate0102BackfillsDecisionPolicyRoundTrip$' \
  -timeout 3m -v ./internal/db
bash scripts/go_test_ledger.sh ingest-reconcile -tags document_live_e2e -run '^TestDocumentProductionAgentE2E$' \
  -timeout 5m -v ./cmd/aura

echo "== Native document retrieval release eval: owned 23-file corpus / 20 qrels =="
(cd "$retrieval_fixture" && sha256sum -c corpus.sha256)
run_py <<'PY'
import asyncio, os
from pathlib import Path
from aiobotocore.session import get_session

async def main():
    session = get_session()
    async with session.create_client(
        "s3", endpoint_url=os.environ["S3_ENDPOINT"], aws_access_key_id=os.environ["S3_ACCESS_KEY"],
        aws_secret_access_key=os.environ["S3_SECRET_KEY"], region_name="garage") as c:
        paginator = c.get_paginator("list_objects_v2")
        async for page in paginator.paginate(Bucket=os.environ["S3_BUCKET"]):
            for obj in page.get("Contents", []):
                await c.delete_object(Bucket=os.environ["S3_BUCKET"], Key=obj["Key"])
        for fixture in sorted(Path("/retrieval-corpus").iterdir()):
            await c.put_object(Bucket=os.environ["S3_BUCKET"], Key=fixture.name, Body=fixture.read_bytes())

asyncio.run(main())
PY
run_pass
[ "$EXTRACT_COUNT" -eq 23 ] || {
  echo "FAIL: expected all 23 release fixtures to be extracted, got $EXTRACT_COUNT" >&2
  exit 1
}

mkdir -p "$retrieval_report_dir"
export AURA_BENCH_IDENTITY="$identity_id"
export AURA_ARCADEDB_URL="http://127.0.0.1:2480"
export AURA_ARCADEDB_DATABASE="$arcade_db"
export AURA_ARCADEDB_ADMIN_USER="$ARCADEDB_ADMIN_USER"
export AURA_ARCADEDB_ADMIN_PASSWORD="$ARCADEDB_ADMIN_PASSWORD"
export AURA_BENCH_PILOT="$retrieval_fixture/qrels.json"
export AURA_BENCH_OUT="$retrieval_report_dir/fusion.json"
export AURA_BENCH_CANDIDATE="$candidate_sha"

bash scripts/go_test_ledger.sh ingest-reconcile -count=1 -tags retrieval_eval \
  -run '^Test(BenchmarkMetricsSupportMultipleGoldDocsAndExposeRegression|FusionBenchmark)$' \
  -timeout 35m -v ./internal/documents
bash scripts/go_test_ledger.sh ingest-reconcile -count=1 -tags document_live_e2e -run '^TestDocumentCorpusAgentEval$' \
  -timeout 35m -v ./cmd/aura

python3 - "$AURA_BENCH_OUT" <<'PY'
import json, sys
fusion = json.load(open(sys.argv[1], encoding="utf-8"))
production = next(run for run in fusion["runs"] if run["production"])
metrics = production["metrics"]
print(
    "ok: native retrieval eval "
    f"candidate={fusion['candidate_sha']} arm={production['arm']} "
    f"R@1={metrics['recall_at_1']:.3f} R@3={metrics['recall_at_3']:.3f} "
    f"MRR={metrics['mrr']:.3f}"
)
PY

echo
echo "ok: production document E2E -- reconciliation, migration, isolation, real agent and scored native retrieval"
