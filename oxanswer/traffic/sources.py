"""The shared list (ai_sources.json) and the two matchers that read it."""
from __future__ import annotations

import json
from pathlib import Path

LIST_PATH = Path(__file__).with_name("ai_sources.json")

HOME, DEEP, FILES, PROBE = "home", "deep", "files", "probe"


def load(path: Path = LIST_PATH) -> dict:
    return json.loads(Path(path).read_text())


def ga4_sources(lst: dict) -> list[str]:
    """Every raw GA4 sessionSource value the list names (the medium is checked in `referrer_for`)."""
    return sorted({m["source"] for r in lst["referrers"] for m in r["ga4"]})


def contact_event_ids(lst: dict) -> list[str]:
    return [e["id"] for e in lst["contact_events"]]


def referrer_for(lst: dict, source: str, medium: str) -> str | None:
    """The referrer id a GA4 (source, medium) row belongs to, or None. A list entry without a
    medium matches any medium."""
    for r in lst["referrers"]:
        for m in r["ga4"]:
            if m["source"].lower() == source.lower() and (not m.get("medium") or m["medium"].lower() == medium.lower()):
                return r["id"]
    return None


def agent_for(lst: dict, user_agent: str) -> dict | None:
    """The first agent whose token is in the declared user agent (case-insensitive). List order wins."""
    ua = user_agent.lower()
    for a in lst["agents"]:
        if any(tok.lower() in ua for tok in a["ua"]):
            return a
    return None


def path_kind(lst: dict, uri: str, status: int = 0) -> str:
    """home page, a machine file (robots, sitemaps, assets), a probe or a deep page.

    A probe is a scanner looking for secrets or backups (/.env, /.git/HEAD, /backup.sql.gz) under
    a borrowed AI user agent: no page of the site has a dot segment or a backup suffix, so it is
    never counted as a person's question. A request the site answered 404 or 410 asked for a page
    that does not exist: whatever its path, it is a probe too."""
    path = uri.split("?", 1)[0].split("#", 1)[0] or "/"
    if path in lst["paths"]["home"]:
        return HOME
    if status in (404, 410):
        return PROBE
    low = path.lower()
    if any(seg.startswith(".") and seg != ".well-known" for seg in low.split("/")) or low.endswith(tuple(lst["paths"]["probe_suffixes"])):
        return PROBE
    if path.lower().endswith(tuple(lst["paths"]["file_suffixes"])):
        return FILES
    return DEEP


def status_of(rec: dict) -> int:
    """The HTTP status of a Caddy JSON log record, 0 when absent or malformed."""
    st = rec.get("status")
    return st if isinstance(st, int) else 0
