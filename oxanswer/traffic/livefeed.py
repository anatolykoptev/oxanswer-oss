"""`python3 -m oxanswer.traffic.livefeed --log FILE --out live.json`: the live AI-traffic file of one site.

Reads the server's Caddy access log and keeps only requests from the agents in ai_sources.json. What it
writes per request is the time (UTC), the agent id, the kind (deep / home / files) and the request PATH
with the query string and fragment cut off. Nothing else leaves this module: no address, no user-agent
string, no query, no referer, no cookie. The file is replaced atomically, so a reader never sees half of it.

Standard library only: it runs on the host with the system python3, from a cron entry as root."""
from __future__ import annotations

import argparse
import gzip
import json
import os
import sys
import tempfile
from collections import defaultdict, deque
from datetime import datetime, timedelta, timezone
from pathlib import Path

from . import sources

SCHEMA = 1
DEEP_EVENTS = 50  # newest on-demand deep fetches kept: a person's questions
OTHER_EVENTS = 10  # newest home / file fetches kept, so the file still shows the machine cadence
WINDOWS = {"24h": timedelta(hours=24), "7d": timedelta(days=7)}
PAGE_SPAN = timedelta(days=30)  # per-page deep-fetch counts reach back this far (7d, prev7d and 30d windows)
MAX_PAGES = 300  # paths kept per page window, busiest first
MAX_PATH = 200
TAIL_BYTES = 64 * 1024 * 1024  # a log bigger than this is read from its end only


def _when(ts) -> datetime | None:
    try:
        if isinstance(ts, (int, float)):
            return datetime.fromtimestamp(ts, timezone.utc)
        return datetime.fromisoformat(str(ts).replace("Z", "+00:00")).astimezone(timezone.utc)
    except (ValueError, OverflowError, OSError):
        return None


def _lines(path: Path):
    if path.suffix == ".gz":
        with gzip.open(path, "rt", encoding="utf-8", errors="replace") as f:
            yield from f
        return
    with open(path, "rb") as f:
        size = f.seek(0, os.SEEK_END)
        if size > TAIL_BYTES:
            f.seek(size - TAIL_BYTES)
            f.readline()  # the first line is cut in the middle
        else:
            f.seek(0)
        for raw in f:
            yield raw.decode("utf-8", errors="replace")


def _path(uri: str) -> str:
    return (uri.split("?", 1)[0].split("#", 1)[0] or "/")[:MAX_PATH]


def _page_key(uri: str) -> str:
    """The path a page count is kept under: query cut, trailing slash dropped (the Go panel keys pages alike)."""
    return _path(uri).rstrip("/") or "/"


def _page_windows(pages: dict[str, dict[str, int]]) -> dict[str, dict[str, int]]:
    return {w: dict(sorted(c.items(), key=lambda kv: (-kv[1], kv[0]))[:MAX_PAGES]) for w, c in pages.items()}


def build(paths: list[Path], lst: dict, now: datetime) -> dict:
    cutoff = now - max(*WINDOWS.values(), PAGE_SPAN)
    on_demand = {a["id"] for a in lst["agents"] if a.get("on_demand")}
    counts = {w: defaultdict(lambda: {"total": 0, sources.HOME: 0, sources.DEEP: 0, sources.FILES: 0, sources.PROBE: 0}) for w in WINDOWS}
    pages: dict[str, dict[str, int]] = {"7d": defaultdict(int), "prev7d": defaultdict(int), "30d": defaultdict(int)}
    deep: deque = deque(maxlen=DEEP_EVENTS)
    other: deque = deque(maxlen=OTHER_EVENTS)
    seen = set()
    for p in paths:
        for line in _lines(Path(p)):
            try:
                rec = json.loads(line)
                req = rec["request"]
                at = _when(rec["ts"])
                ua = " ".join(req.get("headers", {}).get("User-Agent", []))
                uri = req.get("uri", "/")
            except (ValueError, KeyError, TypeError, AttributeError):
                continue
            if at is None or at < cutoff or at > now:
                continue
            agent = sources.agent_for(lst, ua)
            if agent is None:
                continue
            kind = sources.path_kind(lst, uri, sources.status_of(rec))
            key = (rec["ts"], agent["id"], uri)  # the newest rotated file and the current one may overlap
            if key in seen:
                continue
            seen.add(key)
            for w, span in WINDOWS.items():
                if at >= now - span:
                    c = counts[w][agent["id"]]
                    c["total"] += 1
                    c[kind] += 1
            if kind == sources.DEEP and agent["id"] in on_demand:  # a person's question; PROBE never lands here
                k = _page_key(uri)
                if at >= now - PAGE_SPAN:
                    pages["30d"][k] += 1
                if at >= now - timedelta(days=7):
                    pages["7d"][k] += 1
                elif at >= now - timedelta(days=14):
                    pages["prev7d"][k] += 1
            if agent["id"] in on_demand and at >= now - max(WINDOWS.values()):  # the feed keeps its 7-day reach
                ev = {"t": at.strftime("%Y-%m-%dT%H:%M:%SZ"), "agent": agent["id"], "kind": kind, "path": _path(uri)}
                (deep if kind == sources.DEEP else other).append((at, ev))
    events = sorted(list(deep) + list(other), key=lambda x: x[0])
    return {"schema": SCHEMA, "generated_at": now.strftime("%Y-%m-%dT%H:%M:%SZ"),
            "events": [e for _, e in events],
            "counts": {w: dict(sorted(c.items())) for w, c in counts.items()},
            "pages": _page_windows(pages)}


def write_atomic(out: Path, doc: dict) -> None:
    out.parent.mkdir(parents=True, exist_ok=True)
    fd, tmp = tempfile.mkstemp(dir=out.parent, prefix=".live-", suffix=".tmp")
    try:
        with os.fdopen(fd, "w") as f:
            json.dump(doc, f, separators=(",", ":"))
        os.chmod(tmp, 0o644)
        st = out.parent.stat()
        try:
            os.chown(tmp, st.st_uid, st.st_gid)  # run as root from cron: the panel's user must own it
        except PermissionError:
            pass
        os.replace(tmp, out)
    except BaseException:
        Path(tmp).unlink(missing_ok=True)
        raise


def newest_rotated(log: Path) -> list[Path]:
    """Caddy's size rotation names the old file <stem>-<stamp>.log.gz; the newest one holds the days
    before the current file began, which the 7-day counts need."""
    return sorted(log.parent.glob(f"{log.stem}-*{log.suffix}.gz"))[-1:]


def main(argv: list[str]) -> int:
    ap = argparse.ArgumentParser(prog="oxanswer.traffic.livefeed")
    ap.add_argument("--log", type=Path, required=True, help="Caddy JSON access log (the current file)")
    ap.add_argument("--out", type=Path, required=True, help="live.json to write")
    a = ap.parse_args(argv)
    if not a.log.is_file():
        print(f"livefeed: no such log {a.log}", file=sys.stderr)
        return 1
    doc = build(newest_rotated(a.log) + [a.log], sources.load(), datetime.now(timezone.utc))
    write_atomic(a.out, doc)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
