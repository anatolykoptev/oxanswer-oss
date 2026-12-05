"""Tiny BM25-style retrieval over facts.json (no dependencies)."""
from __future__ import annotations

import math
import re
from collections import Counter

STOP = set("a an the and or of to in on at for with is are was were be been it its this that these those as by from "
           "i we you your our my me do does did can will would should how what which who whom where when why not no yes "
           "if so than then also any all more most into out up down over per".split())


def toks(s: str) -> list[str]:
    return [w for w in re.findall(r"[a-z0-9$]+", s.lower()) if w not in STOP and len(w) > 1]


class Index:
    def __init__(self, facts: list[dict]):
        self.facts = facts
        self.blob = " ".join(f["text"] for f in facts).lower()
        self.docs = [Counter(toks(f["text"] + " " + f.get("section", ""))) for f in facts]
        self.n = len(facts)
        df: Counter = Counter()
        for d in self.docs:
            df.update(d.keys())
        self.idf = {w: math.log(1 + (self.n - c + 0.5) / (c + 0.5)) for w, c in df.items()}
        self.avg = sum(sum(d.values()) for d in self.docs) / max(1, self.n)

    def search(self, query: str, k: int = 10, kinds: set[str] | None = None) -> list[dict]:
        q = toks(query)
        scored = []
        for f, d in zip(self.facts, self.docs):
            if kinds and f["kind"] not in kinds:
                continue
            ln = sum(d.values()) or 1
            s = 0.0
            for w in q:
                tf = d.get(w, 0)
                if tf:
                    s += self.idf.get(w, 0) * tf * 2.2 / (tf + 1.2 * (0.25 + 0.75 * ln / self.avg))
            if s > 0:
                scored.append((s, f))
        scored.sort(key=lambda x: -x[0])
        return [f for _, f in scored[:k]]

    def evidence(self, query: str, k: int = 10) -> list[dict]:
        """Top-k overall plus the best structured (site/price) facts, deduped, order kept."""
        out, seen = [], set()
        for f in self.search(query, k) + self.search(query, 3, {"site", "price"}):
            if f["id"] not in seen:
                seen.add(f["id"])
                out.append(f)
        return out
