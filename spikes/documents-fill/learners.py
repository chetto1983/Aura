"""The three learners on one bag of words. `mlp` is scikit-learn's, as Paperless-ngx uses it. `nb` and `lr` are
written out in numpy with nothing Go could not do in a page: counts, logarithms, sums."""
import numpy as np
from sklearn.neural_network import MLPClassifier
from sklearn.utils.class_weight import compute_sample_weight


class MLP:
    """One label per document. As in Paperless, a single known label is always the answer."""

    def fit(self, x, y):
        self.model = MLPClassifier(tol=0.01, random_state=0)
        self.model.fit(x, y, sample_weight=compute_sample_weight("balanced", y))
        return self

    def scores(self, x):
        p = self.model.predict_proba(x)[0]
        if len(self.model.classes_) == 1:  # scikit-learn returns [1 - p, p] for one class
            p = [max(p)]
        return {str(c): float(v) for c, v in zip(self.model.classes_, p)}


class NB:
    def fit(self, x, y):
        x, y = x.toarray().astype(float), np.array(y)
        self.classes = sorted(set(y))
        counts = np.array([x[y == c].sum(axis=0) + 1 for c in self.classes])
        self.logs = np.log(counts / counts.sum(axis=1, keepdims=True))
        return self

    def scores(self, x):
        x = x.toarray()[0]
        joint = self.logs @ x / max(1.0, np.sqrt(x.sum()))
        p = np.exp(joint - joint.max())
        return {str(c): float(v) for c, v in zip(self.classes, p / p.sum())}


def _rows(x):
    x = np.log1p(x.toarray().astype(float))
    return x / np.maximum(np.linalg.norm(x, axis=1, keepdims=True), 1e-9)


def _descend(x, target):
    """Balanced logistic regression: one weight per word and a bias, for one yes/no label."""
    yes = target.sum()
    if yes in (0, len(target)):
        return np.zeros(x.shape[1]), 5.0 if yes else -5.0
    weight = np.where(target == 1, len(target) / (2 * yes), len(target) / (2 * (len(target) - yes)))
    w, b = np.zeros(x.shape[1]), 0.0
    for _ in range(200):
        error = (1 / (1 + np.exp(-(x @ w + b))) - target) * weight / len(target)
        w -= 5 * (x.T @ error + 0.001 * w)
        b -= 5 * error.sum()
    return w, b


class LR:
    def fit(self, x, y):
        x, y = _rows(x), np.array(y)
        self.classes = sorted(set(y))
        self.models = [_descend(x, (y == c).astype(float)) for c in self.classes]
        return self

    def scores(self, x):
        x = _rows(x)[0]
        return {str(c): float(1 / (1 + np.exp(-(x @ w + b)))) for c, (w, b) in zip(self.classes, self.models)}


class MLPTags:
    """All tags in one network, as Paperless trains them."""

    def fit(self, x, y):
        self.model = MLPClassifier(tol=0.01, random_state=0)
        self.model.fit(x, y.ravel() if y.shape[1] == 1 else y)
        return self

    def scores(self, x, names):
        p = self.model.predict_proba(x)[0]
        if len(names) == 1:
            single = len(self.model.classes_) == 1
            p = [float(self.model.classes_[0])] if single else [p[-1]]
        return {n: float(v) for n, v in zip(names, p)}


class OneByOneTags:
    """One yes/no learner per tag."""

    def __init__(self, learner):
        self.learner = learner

    def fit(self, x, y):
        self.models = [self.learner().fit(x, ["yes" if v else "no" for v in y[:, i]]) for i in range(y.shape[1])]
        return self

    def scores(self, x, names):
        return {n: m.scores(x).get("yes", 0.0) for n, m in zip(names, self.models)}


LEARNERS = {"mlp": (MLP, MLPTags), "nb": (NB, lambda: OneByOneTags(NB)), "lr": (LR, lambda: OneByOneTags(LR)),
            "lr-plain": (LR, lambda: OneByOneTags(LR))}  # on lowercased words: no stemmer, no stop words
