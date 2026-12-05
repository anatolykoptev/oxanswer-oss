"""Append-only trace of every call and decision: runs/<id>/trace.jsonl (see CONTRACT.md)."""
from __future__ import annotations

import time
from datetime import datetime, timezone
from pathlib import Path

from .run import append_jsonl


def trace(run_dir: Path, stage: str, step: str, decision: str, reason: str = "",
          inputs_ref: str | None = None, cost_usd: float = 0.0, duration_ms: int = 0, **extra) -> None:
    append_jsonl(Path(run_dir) / "trace.jsonl", {
        "ts": datetime.now(timezone.utc).isoformat(timespec="seconds"),
        "stage": stage, "step": step, "decision": decision, "reason": reason,
        "inputs_ref": inputs_ref, "cost_usd": round(cost_usd, 6), "duration_ms": duration_ms, **extra,
    })


class timed:
    """with timed() as t: ...; t.ms -> elapsed milliseconds."""
    def __enter__(self):
        self._t0 = time.monotonic()
        return self

    def __exit__(self, *exc):
        self.ms = int((time.monotonic() - self._t0) * 1000)
