"""The CocoIndex app: the ONLY entry point, `python -m ingest.app`.

CocoIndex reconciles one identity's Garage bucket into ArcadeDB (FINDINGS.md's "S3
incrementale" already proved add/modify/delete with zero code of ours). This file wires
that proven behaviour to OUR extractor, chunker and passage identity.

amazon_s3 has no live mode, so the bucket is mounted through live_source.ChangeFeed: a full
pass at start and every AURA_INGEST_FULL_PASS_SEC, and between passes the changes Aura
recorded in aura.object_changes (changes.py). In catch-up mode the feed makes that first pass
and nothing else, and its mark_ready ends the run.
"""

import asyncio
import dataclasses
import datetime
import functools
import hashlib
import json
import os
import pathlib
import re
import subprocess
import sys
import tempfile

import cocoindex as coco
from cocoindex.connectors import amazon_s3, neo4j

from ingest import arcade, changes, chunk, embed, extract, identity, live_source, media, outline, rows, source
from ingest.status_dedup import OnChange

ARCADE_HTTP = os.environ.get("ARCADE_HTTP", "http://aura-arcadedb:2480")
ARCADE_BOLT = os.environ.get("ARCADE_BOLT", "bolt://aura-arcadedb:7687")
ARCADE_PASSWORD = os.environ["ARCADEDB_PASSWORD"]

_S3_CONFIG = source.config_from_env()

# Derived contracts shared with Aura's Go retriever; neither accepts an environment override.
ARCADE_DB = identity.database_for(_S3_CONFIG.identity_id)
SCHEMA_VERSION = arcade.schema_version(embed.DIMENSIONS)
_LIVE = os.environ.get("AURA_INGEST_LIVE", "").strip().lower() in {"1", "true", "yes", "on"}
_FULL_PASS_S = float(os.environ.get("AURA_INGEST_FULL_PASS_SEC", "1800"))
# The daemon's aura_app DSN, inherited from the supervisor's environment. Read with .get: a
# catch-up run reads no change rows and needs none; __main__ refuses live mode without it.
_DB_URL = os.environ.get("AURA_DB_URL", "")

KG_DB = coco.ContextKey[neo4j.ConnectionFactory]("kg_db")
S3 = coco.ContextKey[object]("s3_client")



@coco.lifespan
async def coco_lifespan(builder: coco.EnvironmentBuilder):
    # Schema BEFORE any write: a Cypher MERGE against an untyped property makes
    # LSM_VECTOR refuse to index it (measured live in Task 5; arcade.py docstring).
    arcade.ensure_schema(ARCADE_HTTP, ARCADE_DB, ("root", ARCADE_PASSWORD), embed.DIMENSIONS)
    builder.provide(KG_DB, neo4j.ConnectionFactory(
        uri=ARCADE_BOLT, auth=("root", ARCADE_PASSWORD), database=ARCADE_DB))
    async with source.create_client(_S3_CONFIG) as client:
        builder.provide(S3, client)
        yield


@dataclasses.dataclass(frozen=True, slots=True)
class IndexedDocument:
    """One record per object indexed, in the SAME database as its passages.

    Mirrors arcade.py's IndexedDocument DDL. The per-identity database owns tenancy, while
    the record carries only source coordinates, content identity and searchable description.
    """

    search_document_id: str
    source_kind: str
    source_key: str
    # The base name -- how a person refers to a file, and the title retrieval falls back to.
    file_name: str
    # The same name PLUS its non-alphanumeric runs turned into spaces. Mirrors
    # aura.searchable_text (migration 0081) because the analyzer has the same blind spot
    # here as there: "clienti_complesso.xlsx" is a single token, so without this a search
    # for "clienti" cannot find it.
    file_name_words: str
    raw_sha256: str
    # The hash of the EXTRACTED TEXT, beside the hash of the bytes. Two files can differ
    # byte for byte and still say exactly the same thing -- measured 2026-09-09, three
    # artifact-workspace-check.html of 6092, 6020 and 6037 bytes carried one identical
    # text -- and with only raw_sha256 recorded, retrieval had no way to tell that from
    # two genuinely different documents, so each copy spent one of the caller's results.
    normalized_text_sha256: str
    size_bytes: int
    passage_count: int
    # What filecard measured about the file. Empty when it could not be described --
    # never an error, because a card is how a document is found, not whether it exists.
    card: str
    # The vector of the card's description, so a document found by its description competes
    # with one found by its text on the same scale instead of by a precedence rule.
    embedding: list[float]
    # The space `embedding` was produced in (spec §2). The documents gate compares it with the
    # reader's, so a vector from another model is never ranked.
    embed_space: str
    indexed_at: datetime.datetime
    # The label-value rows above a workbook's tables, "<Key>: <Value>", an invoice's
    # "Cliente: ACME SpA": what Aura's document fields suggest a counterparty and a date from.
    header_pairs: list[str]


@dataclasses.dataclass(frozen=True, slots=True)
class Passage:
    """The complete passage contract shared by CocoIndex and Aura's Go reader."""

    passage_key: str
    search_document_id: str
    source_kind: str
    source_key: str
    raw_sha256: str
    schema_version: str
    ordinal: int
    text: str
    normalized_text_sha256: str
    heading_path: list[str]
    # None for a workbook's row passage: PassageLocator anchors in the extractor's text and a
    # workbook has none, so the citation falls back to the ordinal (spec 2026-10-17, decision 4).
    char_start: int | None
    char_end: int | None
    embedding: list[float]
    embed_space: str


def _name_words(file_name: str) -> str:
    """The name as written plus its non-alphanumeric runs split, for the full-text index."""
    return file_name + " " + re.sub(r"[^0-9A-Za-z]+", " ", file_name)


def _card_name(file_name: str, converted_path: str) -> str:
    """The real stem under the extension filecard will actually parse.

    The name filecard is given does TWO jobs and both have to be served here.

    It ROUTES: Request.ext() prefers FileName over Path, so carding a converted .ods under
    the name "x.ods" falls through to "file, 12 KB" -- the conversion happens and is then
    thrown away. MEASURED: 12/12 fixture formats card structurally when the CONVERTED
    extension is used, against 4/12 before.

    And it is DISPLAYED: the card opens with this name, that first line is indexed, and the
    agent reads it back. Passing the converted temp file's whole basename served the routing
    and lost the name -- measured 2026-08-16, a chat attachment carded as "tmptq9teunw.pdf"
    while the file_name stored beside it was already correct.

    LibreOffice keeps the stem, so this only ever changes the extension, which is an honest
    statement of what was parsed. source_key on the row still carries the true original key.
    """
    return pathlib.PurePosixPath(file_name).stem + pathlib.PurePosixPath(converted_path).suffix


@dataclasses.dataclass(frozen=True, slots=True)
class Card:
    """filecard's two renderings of one file, the card a reader opens and its description, and
    a workbook's rows (empty for every other file).

    The description is the card without its caveats, its cut notice and its trailer, which
    are true sentences about Aura that every card shares. The card is stored and the
    description is embedded: measured 2026-10-16, embedding it instead of the card raised
    r@8 on all five question sets (prd.md §11, "The card's vector").
    """

    text: str
    description: str
    rows: list[rows.Row]
    header: list[str]


_NO_CARD = Card(text="", description="", rows=[], header=[])


def _card(path: str, file_name: str) -> Card:
    """Describe the file, by calling Aura's own filecard rather than reimplementing it.

    A card is how a document is FOUND, and for a spreadsheet it is how one is ANSWERED:
    measured on a 500-row, 3-sheet workbook it locates the real header under a merged
    banner, types every column and reports value distributions -- "Citta: most common
    Torino (98), Milano (94)". That is precisely the aggregate that scores 0% at every k
    when asked of passages (internal/documents/open.go), so a document reconciled from the
    bucket without a card loses the only thing that could answer it.

    Subprocess for the same reason extract.py runs `soffice`: the logic exists, in Go, and
    a Python port would be a second implementation to keep in step. Failure is not fatal --
    Service.writeCard does not fail an ingest over a card either -- so a file that cannot
    be described simply has none, and the reason is printed.
    """
    try:
        done = subprocess.run(
            ["aura-filecard", "-json", "-name", file_name, path],
            check=False, capture_output=True, timeout=120,
        )
    except (OSError, subprocess.SubprocessError) as exc:
        print(f"[card] {file_name}: {exc}", flush=True)
        return _NO_CARD
    if done.stderr:
        print(f"[card] {file_name}: {done.stderr.decode('utf-8', 'replace').strip()}", flush=True)
    if done.returncode != 0:
        print(f"[card] {file_name}: aura-filecard exited {done.returncode}", flush=True)
        return _NO_CARD
    rendered = json.loads(done.stdout)
    return Card(
        text=rendered["card"], description=rendered["description"],
        rows=[rows.Row(sheet=row["sheet"], number=row["row"], text=row["text"])
              for row in rendered["rows"]],
        header=[f"{pair['key']}: {pair['value']}" for pair in rendered["header"]],
    )


@coco.fn
async def process_chunk(
    item: tuple[int, chunk.Chunk], search_document_id: str,
    source_kind: str, source_key: str, raw_sha256: str, table: neo4j.TableTarget[Passage],
) -> None:
    ordinal, piece = item
    table.declare_record(row=Passage(
        passage_key=f"{search_document_id}:{ordinal}",
        search_document_id=search_document_id,
        source_kind=source_kind,
        source_key=source_key,
        raw_sha256=raw_sha256,
        schema_version=SCHEMA_VERSION,
        ordinal=ordinal,
        text=piece.text,
        normalized_text_sha256=hashlib.sha256(piece.text.encode("utf-8")).hexdigest(),
        heading_path=list(piece.heading_path),
        char_start=piece.start,
        char_end=piece.end,
        embedding=await embed.embed_text(piece.text),
        embed_space=embed.SPACE,
    ))


def _text_fingerprint(text: str) -> str:
    """The extracted text's hash, and EMPTY when there is no text.

    Hashing nothing is not evidence that two files say the same thing, and every file
    routed away from text extraction has none: a spreadsheet is answered from its card, its
    rows and the file itself, so media.index_text returns "" for all of them. Hashed anyway,
    all of them carry sha256("") = e3b0c442... -- measured 2026-09-09 on the live corpus,
    four unrelated .xlsx did -- and retrieval, which collapses documents that share this
    hash, would have shown one spreadsheet in place of every other.
    """
    if not text:
        return ""
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


@dataclasses.dataclass(frozen=True, slots=True)
class Extracted:
    """What one file says: its text, its card, the card's description, where its sections start
    and, for a workbook, its rows and the label-value pairs above its tables."""

    text: str
    card: str
    description: str
    anchors: list[outline.Anchor]
    rows: list[rows.Row]
    header: list[str]


@coco.fn(memo=True)
def _extract(content: bytes, suffix: str, file_name: str, content_type: str | None) -> Extracted:
    """Read a file once per content, apart from embedding it.

    embed.embed_text carries the embedding space as its dependency, so a route change re-runs
    process_file for every document. Before this split that re-ran every vision and
    speech-to-text call with it, the billed ones included (audit F7). This memo is keyed by
    the bytes, the key's suffix -- which names the temporary file the extractors route on --
    the name and the content type, and none of them moves with the route. A change to this
    body re-runs it for every file, and the billed calls inside it do not run again: they are
    memoized on the bytes and the name (media.py, tests/test_billed_media_memo.py).

    The print runs only when this body does: "[extract]" in the log counts real extractions
    (scripts/ingest_reconcile_e2e.sh asserts on the count).
    """
    print(f"[extract] {file_name}", flush=True)
    with tempfile.NamedTemporaryFile(suffix=suffix) as tmp:
        tmp.write(content)
        tmp.flush()
        # ONE conversion, both consumers. extract.prepared yields the OOXML form for the
        # formats LibreOffice has to normalise, so the extractor and the card read the same
        # converted file -- and, crucially, the card is built from the CONVERTED file: a
        # .xls or .ods carded raw yields "file, 6 KB" and nothing else, because filecard
        # routes .xlsx/.docx/.pptx only.
        with extract.prepared(tmp.name) as ready:
            # Routed by family, not attempted-and-caught. Tika raises on a format it
            # cannot parse, and the raise killed the whole component -- one photo in the
            # bucket and that file never got indexed. The library's own image and audio
            # examples do the same thing one level up, choosing the processor from the
            # path; this is that choice made where the extension is already known.
            #
            text = media.index_text(ready, file_name, content_type)
            # Read inside the block because `ready` is the converted file and stops
            # existing after it. A document with no usable outline yields no anchors and
            # every chunk keeps the empty heading_path it has today.
            anchors = outline.anchors_in(text, outline.titles_of(ready))
            card = _card(ready, _card_name(file_name, ready))
    return Extracted(text=text, card=card.text, description=card.description, anchors=list(anchors),
                     rows=card.rows, header=card.header)


@coco.fn(memo=True)
async def process_file(
    file: amazon_s3.S3File, identity_id: str, table: neo4j.TableTarget[Passage],
    documents: neo4j.TableTarget[IndexedDocument],
) -> None:
    # The walker's iteration key is the PREFIX-RELATIVE path (F0: the spike used exactly
    # that as the passage identity, breaking find->open). resolve() is the raw S3 object
    # key, stable regardless of any prefix scoping -- that is the source_key identity.py
    # hashes into search_document_id.
    key = file.file_path.resolve()
    content = await file.read()
    # The object's own name when it carries one, the key's tail when it does not.
    #
    # A chat attachment's key is `chat/<assetID>.pdf` on purpose -- a key travels into
    # presigned URLs and access logs, so the filename is deliberately kept out of it -- and
    # with nothing else carrying the name, every attachment reached this index as
    # "019f8a2b-....pdf". That name is not just displayed: it goes into file_name_words
    # below, so searching for a document by the name the operator gave it found nothing.
    #
    # The fallback is not a stopgap: a file the operator dropped into the bucket directly
    # has no metadata and its key IS its name.
    facts = await source.object_facts(coco.use_context(S3), _S3_CONFIG, key)
    file_name = facts.file_name or pathlib.PurePosixPath(key).name
    extracted = _extract(content, pathlib.PurePosixPath(key).suffix, file_name, facts.content_type)
    await index_object(identity_id, key, file_name, content, extracted, table, documents)


async def index_object(
    identity_id: str, key: str, file_name: str, content: bytes, extracted: Extracted,
    table: neo4j.TableTarget[Passage], documents: neo4j.TableTarget[IndexedDocument],
) -> None:
    """Chunk, embed and declare one object's records, every vector stamped with embed.SPACE.

    A workbook has no extracted text (media.index_text), so its passages are its rows.
    """
    source_kind = "s3"
    search_document_id = identity.search_document_id(identity_id, source_kind, key)
    if extracted.rows:
        pieces = rows.group(extracted.rows, file_name)
    else:
        # document_budget(), not the bare ceiling: embed sends EMBED_DOC_PREFIX + text, so a
        # chunk sized to the full ceiling overflows by the prefix and the request 500s.
        pieces = chunk.chunk(extracted.text, max_tokens=chunk.document_budget(),
                             anchors=extracted.anchors)
    raw_sha256 = hashlib.sha256(content).hexdigest()
    await coco.map(
        process_chunk, list(enumerate(pieces)),
        search_document_id, source_kind, key, raw_sha256, table,
    )
    # One row per OBJECT, declared beside the passages so both targets are reconciled from
    # the same pass over the same source. That is the whole reason this row is not a
    # catalog: when the object leaves the bucket, CocoIndex removes the passages AND this
    # row together, so the two can never disagree about what exists.
    documents.declare_record(row=IndexedDocument(
        search_document_id=search_document_id,
        source_kind=source_kind,
        source_key=key,
        file_name=file_name,
        file_name_words=_name_words(file_name),
        raw_sha256=raw_sha256,
        normalized_text_sha256=_text_fingerprint(extracted.text),
        size_bytes=len(content),
        passage_count=len(pieces),
        card=extracted.card,
        # The card describes the file; embedding its description is what makes "which file
        # knows this?" answerable for a document that has no passages at all.
        embedding=(await embed.embed_text(extracted.description) if extracted.description.strip()
                   else [0.0] * embed.DIMENSIONS),
        embed_space=embed.SPACE,
        indexed_at=datetime.datetime.now(datetime.UTC),
        header_pairs=list(extracted.header),
    ))


async def _after_full_pass(change_rows: changes.ChangeRows) -> None:
    """The audit, then the pruning of old change rows; the feed runs it in live mode only.

    Catch-up runs the audit once from __main__, where its count becomes the exit code; live
    never returns, so without this the only thing that can tell a lost document from an empty
    one never executes at all — which is how two documents went missing on 2026-08-09 under
    a clean-looking log. update_all() has returned, so the pass's work is done and nothing in
    flight can be mistaken for something lost. In a thread: the audit's listing and its reads
    of every indexed key block, and would otherwise hold the event loop CocoIndex runs on.
    """
    await asyncio.to_thread(audit_cycle)
    pruned = await change_rows.prune()
    if pruned:
        print(f"[changes] {change_rows.identity_id}: {pruned} pruned", flush=True)


async def mount_targets() -> tuple[neo4j.TableTarget[Passage], neo4j.TableTarget[IndexedDocument]]:
    """The two record targets; arcade.ensure_schema owns their DDL and they only reconcile rows.

    The SAME target connector writes the passages and, pointed at a second type, the
    documents. One writer, one store, one query language -- and a record and its passages
    can never end up in different databases.
    """
    table = await neo4j.mount_table_target(
        KG_DB, arcade.PASSAGE_TYPE,
        await neo4j.TableSchema.from_class(Passage, primary_key="passage_key"),
        primary_key="passage_key",
    )
    documents = await neo4j.mount_table_target(
        KG_DB, arcade.DOCUMENT_TYPE,
        await neo4j.TableSchema.from_class(IndexedDocument, primary_key="search_document_id"),
        primary_key="search_document_id",
    )
    return table, documents


# Where every file's component lives: the path auto_refresh(reconcile) gave them. The memo is
# kept per path, so mounting the feed under its default path re-extracted every file on the
# first run (measured 2026-12-16: 3 of 3 on a state the auto_refresh app had written).
_FILES_PATH = coco.component_subpath(coco.Symbol("reconcile"), coco.Symbol("process_file"))


@coco.fn
async def app_main(identity_id: str, full_pass_s: float) -> None:
    table, documents = await mount_targets()
    client = coco.use_context(S3)
    change_rows = changes.ChangeRows(_DB_URL, identity_id, _S3_CONFIG.bucket)
    feed = live_source.ChangeFeed(
        source.walk(client, _S3_CONFIG), change_rows,
        functools.partial(source.head_file, client, _S3_CONFIG),
        functools.partial(source.included_key, _S3_CONFIG),
        full_pass_s, functools.partial(_after_full_pass, change_rows), live=_LIVE,
    )
    await coco.mount_each(_FILES_PATH, process_file, feed, identity_id, table, documents)


app = coco.App(
    coco.AppConfig(name=f"aura-ingest/{_S3_CONFIG.identity_id}"),
    app_main, _S3_CONFIG.identity_id, _FULL_PASS_S,
)

def audit_pass(errors: int) -> int:
    """Compare the bucket against the index and name every object that produced no row.

    This exists because an ingest that loses documents and exits 0 is not a hypothetical:
    on 2026-08-09 two separate defects did exactly that on the same corpus, and both were
    found by running this comparison BY HAND. CocoIndex catches a component failure, prints
    "component build failed" and carries on, so a lost document looks identical to a
    document with nothing to say -- in catch-up mode as well as live, whatever compose.yaml
    claims. Reconciliation is the only thing that can tell them apart, so it ships.

    `errors` is CocoIndex's own failure count for the run, printed beside the comparison
    because a complete index does not make a run clean: on 2026-10-17 an upgrade reported
    19 errors while the audit counted every object indexed.

    Returns the number of missing objects; the caller decides what that is worth.
    """
    expected, indexed = _bucket_versus_index()
    missing = sorted(expected - indexed)
    print(f"[audit] {len(expected)} objects in {_S3_CONFIG.bucket}, "
          f"{len(indexed)} indexed, {len(missing)} missing, {errors} errors", flush=True)
    for key in missing:
        print(f"[audit] MISSING {key}", flush=True)
    return len(missing)


def _bucket_versus_index() -> tuple[set[str], set[str]]:
    """The two sets every audit compares, in one place so the two callers cannot drift."""
    return (
        source.expected_keys(_S3_CONFIG),
        arcade.indexed_source_keys(ARCADE_HTTP, ARCADE_DB, ("root", ARCADE_PASSWORD), 60.0),
    )


_missing_previous_cycle: set[str] = set()
_orphaned_previous_cycle: set[str] = set()


def audit_cycle() -> None:
    """Name what stayed missing across TWO consecutive live cycles, and remove what stayed orphaned.

    A cycle is one full pass of the change feed, every AURA_INGEST_FULL_PASS_SEC. One cycle is
    not evidence of loss. An object uploaded after this cycle's walker listed
    the bucket has simply not been offered to the pipeline yet, and reporting it would train
    a reader to ignore the line that matters. Two cycles is the cheapest bound that
    distinguishes them, and it is measured in the pipeline's own cadence rather than in a
    wall-clock threshold somebody would have to keep in step with the poll interval.

    The same bound guards the converse: a row whose object left the bucket after the walker
    listed it is still CocoIndex's, and CocoIndex deletes it on the next cycle. A row still
    there a cycle later has no owner -- on 2026-10-19 a wipe had restored the index without
    CocoIndex's state, and Documenti listed nine files the bucket no longer held.

    Never raises. A live ingest that exits on a missing document or a stale row would take
    the pipeline down for the one case where it still has work to do for every other file.
    A comparison it cannot read skips the cycle and keeps the last one that read: nothing is
    named or removed on half of it.
    """
    global _missing_previous_cycle, _orphaned_previous_cycle
    try:
        expected, indexed = _bucket_versus_index()
    except Exception as exc:  # see the docstring
        print(f"[audit] skipped: {exc}", file=sys.stderr, flush=True)
        return
    missing = expected - indexed
    for key in sorted(missing & _missing_previous_cycle):
        print(f"[audit] MISSING {key}", flush=True)
    _missing_previous_cycle = missing
    orphaned = indexed - expected
    _remove_orphans(orphaned & _orphaned_previous_cycle)
    _orphaned_previous_cycle = orphaned


def _remove_orphans(keys: set[str]) -> None:
    """Remove each key's rows; a failure is printed, and the key comes back next cycle."""
    for key in sorted(keys):
        try:
            arcade.remove_document(ARCADE_HTTP, ARCADE_DB, ("root", ARCADE_PASSWORD), key, 60.0)
        except Exception as exc:  # see audit_cycle: one stale row must not stop the cycle
            print(f"[audit] ORPHAN {key} not removed: {exc}", file=sys.stderr, flush=True)
        else:
            print(f"[audit] ORPHAN {key} removed", flush=True)


_status_gate = OnChange()


def _publish_status(snapshot: coco.UpdateSnapshot) -> None:
    """Write one CocoIndex status snapshot where the retriever can read it, if it changed.

    Swallows its own failure on purpose: the passages are the product, and a status row
    that could not be written is not a reason to stop writing them. It is reported on
    stderr so a reader can tell a broken publisher from a reconciler that has never caught
    up; a failed write is not remembered, so the next snapshot retries it.
    """
    total = snapshot.stats.total
    status = getattr(snapshot.status, "value", str(snapshot.status))
    counts = tuple(getattr(total, f"num_{n}", 0) for n in ("in_progress", "finished", "errors"))

    def write() -> None:
        arcade.record_status(
            ARCADE_HTTP,
            ARCADE_DB,
            ("root", ARCADE_PASSWORD),
            _S3_CONFIG.identity_id,
            status,
            observed_at=datetime.datetime.now(datetime.UTC).isoformat(),
            in_progress=counts[0],
            finished=counts[1],
            errors=counts[2],
        )

    try:
        _status_gate.publish((status, *counts), write)
    except Exception as exc:  # see the docstring
        print(f"ingest status not published: {exc}", file=sys.stderr, flush=True)


async def _update_publishing_status() -> coco.UpdateSnapshot | None:
    """Run the update, publish every status it reports and return the last one seen.

    update_blocking() threw the handle away, and the handle is the only thing that says
    whether the reconciler has caught up: watch() yields RUNNING while work is in flight
    and READY once the root component is ready, with the counts beside it. Nothing
    consumed it, so a caller that had just added a document could not tell "not indexed
    yet" from "indexed and has nothing to say" -- and the control plane, which stopped
    writing lifecycle states when this pipeline took them over, had nothing to write.

    In live mode watch() keeps yielding after the first READY, so the row tracks each
    later cycle too rather than freezing on the catch-up. The last snapshot of a catch-up
    carries the run's final error count, which is what the exit code reads.
    """
    last = None
    async for snapshot in app.update(live=_LIVE).watch():
        _publish_status(snapshot)
        last = snapshot
    return last


def _error_count(snapshot: coco.UpdateSnapshot | None) -> int:
    if snapshot is None:
        return 0
    return getattr(snapshot.stats.total, "num_errors", 0)


def _exit_code(missing: int, errors: int) -> int:
    return 1 if missing or errors else 0


def _catch_up() -> int:
    """One catch-up run, as the exit code the container reports."""
    errors = _error_count(asyncio.run(_update_publishing_status()))
    return _exit_code(audit_pass(errors), errors)


if __name__ == "__main__":
    # Live never returns, so there is no pass to audit and no exit code to carry one.
    if _LIVE:
        if not _DB_URL:
            sys.exit("ingest: live mode follows aura.object_changes and needs AURA_DB_URL")
        asyncio.run(_update_publishing_status())
    else:
        sys.exit(_catch_up())
