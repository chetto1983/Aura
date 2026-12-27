"""The arms that learn from confirmed documents: the behaviour of Paperless-ngx's classifier (Italian stemmed words
and word pairs), with its small neural network and with two lighter learners. Retrained after every confirmed
document, which is kinder than Paperless's hourly training.

usage: learn_arm.py check | learn_arm.py <learner> <seed> [...]   (rows are appended, finished ones are skipped)
"""
import json
import pickle
import sys
import time
import warnings

import tantivy
from sklearn.feature_extraction.text import CountVectorizer
from sklearn.preprocessing import MultiLabelBinarizer

import corpus
from learners import LEARNERS

warnings.filterwarnings("ignore")
ANALYZER = (tantivy.TextAnalyzerBuilder(tantivy.Tokenizer.regex(r"\w+")).filter(tantivy.Filter.lowercase())
            .filter(tantivy.Filter.stopword("italian")).filter(tantivy.Filter.stemmer("italian")).build())
PLAIN = (tantivy.TextAnalyzerBuilder(tantivy.Tokenizer.regex(r"\w+")).filter(tantivy.Filter.lowercase()).build())
FIELDS = {"type": "type", "sender": "correspondent"}


def train(learner, known, stems):
    single, many = LEARNERS[learner]
    vectorizer = CountVectorizer(ngram_range=(1, 2), min_df=0.01)
    x = vectorizer.fit_transform([stems[d["file"]] for d in known])
    started = time.perf_counter()
    models = {field: single().fit(x, [d[key] for d in known]) for field, key in FIELDS.items()}
    binarizer = MultiLabelBinarizer()
    y = binarizer.fit_transform([d["tags"] for d in known])
    names = [str(c) for c in binarizer.classes_]
    models["tags"] = many().fit(x, y) if names else None
    return vectorizer, models, names, time.perf_counter() - started


def predict(state, stem):
    vectorizer, models, names, seconds = state
    x = vectorizer.transform([stem])
    row = {}
    for field in FIELDS:
        scores = models[field].scores(x)
        top = max(scores, key=scores.get)
        row[field] = [top, round(scores[top], 4)]
    row["tags"] = {n: round(p, 3) for n, p in models["tags"].scores(x, names).items()} if names else {}
    row["ms"] = round(seconds * 1000, 1)
    return row


def check(docs, stems):
    for learner in LEARNERS:
        state = train(learner, [d for d in docs if d["batch"] == "A"], stems)
        started = time.perf_counter()
        rows = [(predict(state, stems[d["file"]]), d) for d in docs if d["batch"] == "B"]
        took = (time.perf_counter() - started) / len(rows)
        for field, key in FIELDS.items():
            floor = 0.3 if learner == "mlp" else 0
            said = [(r[field][0] if r[field][1] >= floor else None, d[key]) for r, d in rows]
            print(learner, field, "right", sum(v == w for v, w in said), "empty", sum(v is None for v, _ in said),
                  "of", len(said))
        for m in state[1].values():  # Paperless drops what only training needs
            for k in ("_optimizer", "_best_coefs", "_best_intercepts"):
                if hasattr(getattr(m, "model", None), k):
                    delattr(m.model, k)
        print(learner, f"trains on 29 documents in {state[3]:.3f} s, answers in {took * 1000:.1f} ms,",
              len(pickle.dumps(state[1])) // 1024, "KiB,", len(state[0].vocabulary_), "words and pairs", flush=True)


def main():
    docs = corpus.load()
    analyzer = PLAIN if sys.argv[1].endswith("-plain") else ANALYZER
    stems = {d["file"]: " ".join(analyzer.analyze(d["text"])) for d in docs}
    if sys.argv[1] == "check":
        return check(docs, stems)
    learner = sys.argv[1]
    out = corpus.RESULTS / f"learn-{learner}.jsonl"
    done = {(r["seed"], r["n"]) for r in map(json.loads, out.open(encoding="utf-8"))} if out.exists() else set()
    for seed in map(int, sys.argv[2:]):
        ids = corpus.order(docs, seed)
        for n in range(1, len(ids)):
            if (seed, n) in done:
                continue
            row = predict(train(learner, [docs[i] for i in ids[:n]], stems), stems[docs[ids[n]]["file"]])
            with out.open("a", encoding="utf-8") as sink:
                sink.write(json.dumps({"seed": seed, "n": n, "doc": ids[n], **row}, ensure_ascii=False) + "\n")
        print(learner, "seed", seed, "done", flush=True)


main()
