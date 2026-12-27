"""EmbeddingGemma vectors of the 62 documents from the running aura-llama-embed, with the prefix Aura's ingest
uses (services/ingest/chunk.py). Only the 62x62 cosine matrix is kept, in results/similarity.json."""
import json
import math
import time
import urllib.request

import corpus

docs = corpus.load()
vectors, seconds = [], []
for d in docs:
    body = json.dumps({"input": "title: none | text: " + d["text"]}).encode()
    request = urllib.request.Request("http://127.0.0.1:8081/v1/embeddings", body, {"Content-Type": "application/json"})
    started = time.monotonic()
    with urllib.request.urlopen(request, timeout=120) as r:
        v = json.load(r)["data"][0]["embedding"]
    seconds.append(time.monotonic() - started)
    norm = math.sqrt(sum(x * x for x in v))
    vectors.append([x / norm for x in v])
matrix = [[round(sum(a * b for a, b in zip(u, v)), 4) for v in vectors] for u in vectors]
(corpus.RESULTS / "similarity.json").write_text(json.dumps(
    {"seconds_per_document": round(sum(seconds) / len(docs), 3), "matrix": matrix}))
print(len(docs), "documents,", round(sum(seconds), 1), "s")
