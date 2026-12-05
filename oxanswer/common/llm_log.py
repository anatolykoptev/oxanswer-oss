"""Every LLM call leaves one trace event (runs/<id>/trace.jsonl): which provider and model did which role.

A stage binds the run it works on (`bind`); transports call `record` after each call. With no run bound
(or OXANSWER_NO_LLM_TRACE=1, used by the eval) nothing is written.
"""
from __future__ import annotations

import os
from pathlib import Path

from .trace import trace

_bound: dict = {"run_dir": None, "stage": ""}


def bind(run_dir: Path | None, stage: str) -> None:
    _bound["run_dir"], _bound["stage"] = run_dir, stage


def record(role: str, provider: str, model: str, tokens_in: int, tokens_out: int, duration_ms: int,
           cost_usd: float, cache_hit: bool, step: str = "") -> None:
    if not _bound["run_dir"] or os.environ.get("OXANSWER_NO_LLM_TRACE"):
        return
    trace(_bound["run_dir"], _bound["stage"], f"llm:{role}", f"{provider}:{model}",
          step or ("cache hit" if cache_hit else "call"), None, cost_usd, duration_ms,
          role=role, provider=provider, model=model, tokens_in=tokens_in, tokens_out=tokens_out, cache_hit=cache_hit)
