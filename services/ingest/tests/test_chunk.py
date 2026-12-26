"""Token-boundedness of chunk(): the embedding server (google/embeddinggemma-300m)
refuses anything past 2048 tokens with HTTP 500, so "no chunk exceeds the ceiling"
is a correctness test, not a style preference.
"""

import itertools

from cocoindex.resources.chunk import Chunk as CoreChunk
from cocoindex.resources.chunk import TextPosition

from ingest.chunk import (
    EMBED_DOC_PREFIX,
    MODEL_MAX_TOKENS,
    _window_split,
    chunk,
    count_tokens,
    document_budget,
)


def test_no_chunk_exceeds_the_model_ceiling():
    text = "parola " * 20000
    for c in chunk(text, max_tokens=2048):
        assert count_tokens(c.text) <= 2048


def test_the_embedded_payload_fits_the_ceiling_including_the_task_prefix():
    # The server is sent PREFIX + text, never text alone, so budgeting the ceiling for
    # the text spends it twice: the request overflows by exactly the prefix.
    #
    # This is the invariant the test above does NOT state, and the gap was not
    # theoretical. Measured live 2026-08-08 against 25 legal PDFs: the prefix tokenizes
    # to 7 tokens (the server's own /tokenize), and six chunks reached it at 2050-2056
    # tokens against a 2048 ceiling, each answered HTTP 500 and each passage therefore
    # never indexed. Production runs one-shot runs from
    # aura-ingest-supervisor, where CocoIndex swallows that exception -- so the loss is silent, which is why the invariant
    # has to be asserted here rather than trusted to surface.
    #
    # add_special=True is not decoration and this assertion was WRONG without it. It
    # counted what /tokenize reports, and /tokenize omits by default the BOS/EOS pair
    # the embeddings endpoint always adds -- so the test asserted a payload two tokens
    # smaller than the one the server is handed. Measured 2026-08-09 on the Italian
    # corpus: a chunk /tokenize called 2047 cleared the then-2041 budget and the server
    # refused it as "input (2049 tokens) is too large to process". The document left no
    # passage and the run still exited 0.
    text = "parola " * 20000
    for c in chunk(text, max_tokens=document_budget()):
        assert count_tokens(EMBED_DOC_PREFIX + c.text, add_special=True) <= MODEL_MAX_TOKENS


def test_offsets_reconstruct_the_source():
    text = "alpha beta gamma delta " * 500
    for c in chunk(text, max_tokens=64):
        assert text[c.start:c.end] == c.text


def test_a_single_oversized_paragraph_is_split_not_dropped():
    text = "x" * 200000
    out = chunk(text, max_tokens=2048)
    assert len(out) > 1
    assert sum(len(c.text) for c in out) >= len(text) * 0.99


def test_empty_input_yields_no_chunks():
    assert chunk("", max_tokens=2048) == []


def test_window_split_offsets_reconstruct_a_boundary_less_source():
    # "y" * 5000 has no paragraph/sentence/word boundary at all, so
    # RecursiveSplitter returns it whole and the fixed-window SeparatorSplitter
    # is what cuts it. The offsets it reports are relative to the text it was
    # given, so the rebasing onto the parent's position is ours and is exactly
    # what this asserts -- embedded at a nonzero offset, as chunk() calls it.
    prefix = "PREFIX " * 3
    body = "y" * 5000
    document = prefix + body
    piece = CoreChunk(
        text=body,
        start=TextPosition(byte_offset=len(prefix), char_offset=len(prefix), line=1, column=len(prefix)),
        end=TextPosition(byte_offset=len(document), char_offset=len(document), line=1, column=len(document)),
    )
    out = _window_split(piece, max_tokens=64)

    assert len(out) > 1
    for c in out:
        assert document[c.start:c.end] == c.text
    assert out[0].start == len(prefix)
    assert out[-1].end == len(document)
    for prev, nxt in itertools.pairwise(out):
        assert prev.end == nxt.start, "window chunks must be contiguous, no gap or overlap"


def test_a_boundary_less_document_is_covered_exactly_by_chunk():
    text = "w" * 200000
    out = chunk(text, max_tokens=2048)

    assert len(out) > 1
    for c in out:
        assert text[c.start:c.end] == c.text
    assert out[0].start == 0
    assert out[-1].end == len(text)
    for prev, nxt in itertools.pairwise(out):
        assert prev.end == nxt.start, "chunks must be contiguous, no gap or overlap"


def test_chunks_carry_cocoindex_text_position_not_just_char_offsets():
    # start_pos/end_pos preserve cocoindex's own line/column provenance
    # alongside the plain int offsets this module's contract requires --
    # nothing from RecursiveSplitter's own TextPosition should be discarded.
    text = "alpha beta gamma delta " * 500
    for c in chunk(text, max_tokens=64):
        assert c.start_pos.char_offset == c.start
        assert c.end_pos.char_offset == c.end
        assert c.start_pos.line >= 1
        assert c.start_pos.byte_offset <= c.end_pos.byte_offset


def test_default_overlap_produces_overlapping_chunks():
    # chunk_overlap is retrieval quality, not decoration: without it a fact
    # straddling a chunk boundary is unreachable from either side.
    text = "alpha beta gamma delta epsilon zeta eta theta iota kappa " * 400
    out = chunk(text, max_tokens=64)
    assert len(out) > 1
    assert any(out[i + 1].start < out[i].end for i in range(len(out) - 1)), (
        "default overlap_ratio should produce at least one overlapping pair"
    )


def test_a_dense_script_run_still_respects_the_ceiling():
    # Han runs near one character per token, where Latin runs near five. A window
    # sized by the Latin constant would be three times too wide here, and this is
    # the one path whose output nothing downstream re-checks. Boundary-less on
    # purpose: it must reach _window_split.
    text = "\u6cd5" * 40000
    out = chunk(text, max_tokens=2048)

    assert len(out) > 1
    for c in out:
        assert count_tokens(c.text) <= 2048
        assert text[c.start:c.end] == c.text


def test_window_split_verifies_its_own_output_on_locally_dense_text(monkeypatch):
    # The regression this exists for: _window_split sized its window from the piece's
    # AVERAGE chars-per-token and emitted the result unmeasured. An average is not a
    # bound -- where the text is locally denser the window overshoots -- and nothing
    # downstream re-checks this path, so the overflow surfaced only as an HTTP 500 the
    # reconciler printed and walked past, losing the document. Measured 2026-08-09 over
    # 60 open_ragbench arXiv papers: 2 of 1419 chunks at 2116 and 2350 tokens against
    # the 2048 ceiling.
    #
    # The live tokenizer is not reachable from a unit test, and the char FALLBACK is
    # uniform by construction, so neither can express "locally denser than average".
    # This stubs a tokenizer that is: one token per character in the dense tail, one
    # per five elsewhere. A window sized on the average therefore lands well over the
    # ceiling on the tail, exactly as the real corpus did.
    dense_from = 4000

    def uneven_count(text: str, add_special: bool = False) -> int:
        # Counted per character so the answer depends on WHERE the slice came from,
        # which a length-only estimate cannot capture.
        return sum(1 if c == "#" else 0.2 for c in text).__ceil__()

    monkeypatch.setattr("ingest.chunk.count_tokens", uneven_count)
    body = ("y" * dense_from) + ("#" * 4000)
    piece = CoreChunk(
        text=body,
        start=TextPosition(byte_offset=0, char_offset=0, line=1, column=0),
        end=TextPosition(byte_offset=len(body), char_offset=len(body), line=1, column=len(body)),
    )

    out = _window_split(piece, max_tokens=500)

    assert len(out) > 1
    for c in out:
        assert uneven_count(c.text) <= 500, "a window may not exceed the ceiling it was sized for"
    assert out[0].start == 0
    assert out[-1].end == len(body)
    for prev, nxt in itertools.pairwise(out):
        assert prev.end == nxt.start, "window chunks must stay contiguous while shrinking"
    assert "".join(c.text for c in out) == body


def test_dense_multiline_text_preserves_words_and_absolute_positions(monkeypatch):
    monkeypatch.setattr("ingest.chunk.count_tokens", lambda text: len(text))
    text = ("Indici vettoriali nella citt\u00e0 di Tokyo: \u6771\u4eac.\n" * 80)
    pieces = chunk(text, max_tokens=64)
    covered = set()
    for piece in pieces:
        assert len(piece.text) <= 64
        assert text[piece.start:piece.end] == piece.text
        assert piece.start == 0 or text[piece.start - 1].isspace()
        assert piece.end == len(text) or text[piece.end].isspace()
        for offset, position in ((piece.start, piece.start_pos), (piece.end, piece.end_pos)):
            assert position.byte_offset == len(text[:offset].encode())
            assert position.line == text[:offset].count("\n") + 1
            assert position.column == offset - text.rfind("\n", 0, offset)
        covered.update(range(piece.start, piece.end))
    assert all(i in covered for i, char in enumerate(text) if not char.isspace())


def test_dense_prose_keeps_overlap_when_words_fit_the_overlap_budget(monkeypatch):
    monkeypatch.setattr("ingest.chunk.count_tokens", lambda text: len(text))
    text = "alpha beta gamma delta epsilon zeta eta theta iota kappa " * 100
    pieces = chunk(text, max_tokens=64)
    assert any(b.start < a.end for a, b in itertools.pairwise(pieces))


def test_tokens_are_counted_by_the_local_sidecar_whatever_route_embeds(monkeypatch):
    """Chunk boundaries follow the tokenizer, so they must not follow the embedding route: a
    model change would otherwise re-chunk every document (audit F9)."""
    import io
    import json

    from ingest import chunk as chunk_module

    seen = []

    def urlopen(req, *_args, **_kwargs):
        seen.append(req.full_url)
        return io.BytesIO(json.dumps({"tokens": [1, 2, 3]}).encode())

    monkeypatch.setenv("AURA_EMBED_TOKENIZER_URL", "http://tokenizer.test:8081")
    monkeypatch.setenv("AURA_EMBED_BASE_URL", "https://openrouter.ai/api")
    monkeypatch.setattr(chunk_module, "_server_reachable", None)
    monkeypatch.setattr(chunk_module.urllib.request, "urlopen", urlopen)

    assert count_tokens("ciao") == 3
    assert seen == ["http://tokenizer.test:8081/tokenize"]
