"""Run-folder helpers: every stage reads and writes JSON under runs/<run_id>/."""
from __future__ import annotations

import json
import os
import re
import time
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[2]


def runs_root() -> Path:
    return Path(os.environ.get("OXANSWER_RUNS", REPO_ROOT / "runs"))


_DOMAIN_RE = re.compile(r"^[a-z0-9][a-z0-9.-]*$")


def domain_of(url_or_domain: str) -> str:
    """`https://www.Acme.test/x` -> `acme.test` (empty when it is not a domain)."""
    s = (url_or_domain or "").strip().lower()
    s = re.sub(r"^[a-z]+://", "", s).split("/")[0].split(":")[0].removeprefix("www.")
    return s if _DOMAIN_RE.match(s) else ""


def company_dir(domain: str, runs: Path | None = None) -> Path:
    if not _DOMAIN_RE.match(domain):
        raise ValueError(f"not a domain: {domain!r}")
    return (runs or runs_root()) / "companies" / domain


def load_company(domain: str, runs: Path | None = None) -> dict:
    """The company record runs/companies/<domain>/company.json ({} when there is none): the one place a company's
    own data lives (traffic settings, `rules`)."""
    p = company_dir(domain, runs) / "company.json"
    return json.loads(p.read_text()) if p.is_file() else {}


def company_rules(url_or_domain: str, runs: Path | None = None) -> dict:
    """The `rules` block of a company's record: scope, content_rules, writer_notes, schema_type, planning_doc,
    regex_rules, no_em_dash, partner. No record (or no domain) means no rules: generic behaviour."""
    d = domain_of(url_or_domain)
    return (load_company(d, runs).get("rules") or {}) if d else {}


def new_run_id(slug: str) -> str:
    """YYYYMMDD-HHMM-<slug>"""
    slug = re.sub(r"[^a-z0-9]+", "-", slug.lower()).strip("-")
    return f"{time.strftime('%Y%m%d-%H%M')}-{slug}"


def run_dir(run_id: str, create: bool = False) -> Path:
    d = runs_root() / run_id
    if create:
        d.mkdir(parents=True, exist_ok=True)
    elif not d.is_dir():
        raise FileNotFoundError(f"run folder not found: {d}")
    return d


def read_json(path: Path):
    return json.loads(Path(path).read_text())


def write_json(path: Path, obj) -> None:
    Path(path).parent.mkdir(parents=True, exist_ok=True)
    Path(path).write_text(json.dumps(obj, indent=2, ensure_ascii=False) + "\n")


def append_jsonl(path: Path, obj) -> None:
    Path(path).parent.mkdir(parents=True, exist_ok=True)
    with open(path, "a") as f:
        f.write(json.dumps(obj, ensure_ascii=False) + "\n")


def read_jsonl(path: Path) -> list[dict]:
    p = Path(path)
    if not p.exists():
        return []
    return [json.loads(line) for line in p.read_text().splitlines() if line.strip()]
