"""Client scope guard: a deterministic regex built from the run's brief, never a model opinion.

A client can rule topics out of its content (a legal-risk topic, a service it retired). The brief carries the rule:

    "business": {"scope": {"terms": ["regex", ...], "allow": ["regex", ...], "label": "why these terms are out"}}

`terms` are matched at a word start, case-insensitive; text matching `allow` is removed before matching (the site's own
scope line may say what it does not do). No `scope` in the brief means no guard: nothing is ruled out by default.
"""
from __future__ import annotations

import re
from dataclasses import dataclass


@dataclass(frozen=True)
class Scope:
    terms: tuple[str, ...]
    allow: tuple[str, ...] = ()
    label: str = "outside the client's stated scope"

    def __post_init__(self):
        object.__setattr__(self, "_rx", re.compile(r"\b(?:" + "|".join(f"(?:{t})" for t in self.terms) + ")", re.I))
        object.__setattr__(self, "_allow_rx", re.compile("|".join(f"(?:{a})" for a in self.allow), re.I) if self.allow else None)

    @classmethod
    def from_config(cls, cfg: dict | None) -> "Scope | None":
        terms = (cfg or {}).get("terms") or []
        if not terms:
            return None
        kw = {"label": cfg["label"]} if cfg.get("label") else {}
        return cls(tuple(terms), tuple(cfg.get("allow") or ()), **kw)

    def hits(self, text: str) -> list[str]:
        t = self._allow_rx.sub("", text or "") if self._allow_rx else (text or "")
        return sorted({m.group(0).lower() for m in self._rx.finditer(t)})
