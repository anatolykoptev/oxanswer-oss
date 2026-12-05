"""Caddy JSON access log -> per-day, per-agent counts. Aggregates only: no address, no user-agent
string and no path leaves this module; a line is read, counted and dropped.

Method (traffic report 2026-11-14): agents are told apart by their declared user agent; days are UTC;
ChatGPT-User is split into the home page (a machine cadence), deep pages (a person's question) and
machine files (robots, sitemaps, assets) so the polling does not read as demand."""
from __future__ import annotations

import gzip
import json
from collections import defaultdict
from datetime import datetime, timezone
from pathlib import Path

from . import sources


def _day(ts) -> str | None:
    """UTC date of a Caddy `ts`: epoch seconds (default) or an ISO-8601 string."""
    try:
        if isinstance(ts, (int, float)):
            return datetime.fromtimestamp(ts, timezone.utc).date().isoformat()
        return datetime.fromisoformat(str(ts).replace("Z", "+00:00")).astimezone(timezone.utc).date().isoformat()
    except (ValueError, OverflowError, OSError):
        return None


def _lines(path: Path):
    opener = gzip.open if path.suffix == ".gz" else open
    with opener(path, "rt", encoding="utf-8", errors="replace") as f:
        yield from f


def parse(paths: list[Path], lst: dict) -> dict:
    """Count requests of the listed agents per UTC day. Returns the snapshot's `agents` block."""
    counts: dict[tuple[str, str], dict[str, int]] = defaultdict(lambda: {"total": 0, sources.HOME: 0, sources.DEEP: 0, sources.FILES: 0, sources.PROBE: 0})
    requests = skipped = 0
    first = last = None
    for p in paths:
        for line in _lines(Path(p)):
            line = line.strip()
            if not line:
                continue
            try:
                rec = json.loads(line)
                req = rec["request"]
                day = _day(rec["ts"])
                ua = " ".join(req.get("headers", {}).get("User-Agent", []))
                uri = req.get("uri", "/")
            except (ValueError, KeyError, TypeError, AttributeError):
                skipped += 1
                continue
            if day is None:
                skipped += 1
                continue
            requests += 1
            first, last = min(first or day, day), max(last or day, day)
            agent = sources.agent_for(lst, ua)
            if agent is None:
                continue
            c = counts[(day, agent["id"])]
            c["total"] += 1
            c[sources.path_kind(lst, uri, sources.status_of(rec))] += 1
    days = [{"date": d, "agent": a, **c} for (d, a), c in sorted(counts.items())]
    return {"start": first, "end": last, "requests": requests, "skipped_lines": skipped, "days": days}
