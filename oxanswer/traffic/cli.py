"""`oxanswer traffic pull <domain> [--log FILE ...]`: write one dated snapshot of a company's AI traffic.

The company record is runs/companies/<domain>/company.json (`traffic.ga4_property`,
`traffic.access_log`); snapshots go to runs/companies/<domain>/traffic/<UTC stamp>.json, one file per
pull, never rewritten. GA4 is read with Application Default Credentials, read-only. The access log is
a local file path (copy it first; this code never opens an ssh connection)."""
from __future__ import annotations

import argparse
import re
import sys
from datetime import date, datetime, timedelta, timezone
from pathlib import Path

from oxanswer.common.run import company_dir, load_company, read_json, runs_root, write_json

from . import accesslog, ga4, sources

SCHEMA = 1
DOMAIN_RE = re.compile(r"^[a-z0-9][a-z0-9.-]*$")
DEFAULT_DAYS = 120


def build_snapshot(domain: str, lst: dict, *, ga4_block: dict | None, agents_block: dict | None, now: datetime) -> dict:
    return {"schema": SCHEMA, "company": domain, "pulled_at": now.strftime("%Y-%m-%dT%H:%M:%SZ"),
            "list_version": lst["version"], "ga4": ga4_block, "agents": agents_block}


def write_snapshot(domain: str, snap: dict, runs: Path | None = None) -> Path:
    stamp = datetime.strptime(snap["pulled_at"], "%Y-%m-%dT%H:%M:%SZ").strftime("%Y%m%d-%H%M%S")
    path = company_dir(domain, runs) / "traffic" / f"{stamp}.json"
    if path.exists():
        raise FileExistsError(path)  # snapshots are immutable: the deploy copies new files only
    write_json(path, snap)
    return path


def pull(domain: str, *, runs: Path | None = None, logs: list[Path] | None = None, start: str | None = None,
         end: str | None = None, use_ga4: bool = True, client=None, now: datetime | None = None) -> Path:
    now = now or datetime.now(timezone.utc)
    lst = sources.load()
    traffic = load_company(domain, runs).get("traffic", {})
    ga4_block = agents_block = None
    if use_ga4:
        prop = str(traffic.get("ga4_property") or "")
        if not prop:
            raise SystemExit(f"{domain}: no traffic.ga4_property in company.json (use --no-ga4 to pull the log only)")
        end_d = end or (now.date() - timedelta(days=1)).isoformat()
        start_d = start or (date.fromisoformat(end_d) - timedelta(days=DEFAULT_DAYS)).isoformat()
        try:
            ga4_block = ga4.fetch(client or ga4.make_client(), prop, start_d, end_d, lst)
        except Exception as e:  # noqa: BLE001 - credentials, quota and network errors all end the pull the same way
            raise SystemExit(f"GA4 read failed, nothing written ({type(e).__name__}): {e}") from e
    if logs:
        agents_block = accesslog.parse(logs, lst)
    if ga4_block is None and agents_block is None:
        raise SystemExit("nothing to pull: give a GA4 property in company.json or at least one --log")
    return write_snapshot(domain, build_snapshot(domain, lst, ga4_block=ga4_block, agents_block=agents_block, now=now), runs)


def main(argv: list[str]) -> int:
    if not argv or argv[0] != "pull":
        print("usage: oxanswer traffic pull <domain> [--log FILE ...] [--start D] [--end D] [--no-ga4] [--runs DIR]", file=sys.stderr)
        return 2
    ap = argparse.ArgumentParser(prog="oxanswer traffic pull")
    ap.add_argument("domain")
    ap.add_argument("--log", action="append", type=Path, default=[], help="Caddy JSON access log (repeatable; .gz ok)")
    ap.add_argument("--start", help="GA4 start date YYYY-MM-DD (default: 120 days before --end)")
    ap.add_argument("--end", help="GA4 end date YYYY-MM-DD (default: yesterday UTC)")
    ap.add_argument("--no-ga4", action="store_true")
    ap.add_argument("--runs", type=Path)
    a = ap.parse_args(argv[1:])
    path = pull(a.domain, runs=a.runs, logs=a.log, start=a.start, end=a.end, use_ga4=not a.no_ga4)
    print(f"snapshot: {path}")
    return 0
