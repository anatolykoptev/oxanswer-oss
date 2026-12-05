"""HUMANIZE sub-step of the FIX stage: writer -> humanize -> fact-check.

Every draft page gets a pass that strips AI-writing tells before anyone reviews it. The pass may change the
packaging of a paragraph and nothing else: a rewrite is accepted only when the fact set of the paragraph is
identical before and after (numbers, names, URLs, codes, model and part names), measured by the humanizer
skill's own `fact-diff.py`. A rewrite that adds or drops a fact is rejected, the original paragraph stays and
the rejection is traced. The fact-check that follows still re-reads the final text against the sources
(CONTRACT.md principle 1); this step never replaces it.

The rules are the humanizer skill's files, loaded at run time (OXANSWER_HUMANIZER_DIR, default
~/.claude/skills/humanizer): SKILL.md and references/ai-tells.md go into the prompt, scripts/slop-scan.py counts
tells, scripts/fact-diff.py is the gate. Nothing of the catalog is copied here. With the directory missing or
incomplete the step does nothing and says so in the trace.
"""
from __future__ import annotations

import importlib.util
import os
import re
from collections import Counter
from dataclasses import dataclass
from pathlib import Path
from typing import Callable

from oxanswer.common import models
from oxanswer.common import trace as _trace
from . import util

ENV_DIR = "OXANSWER_HUMANIZER_DIR"
DEFAULT_DIR = "~/.claude/skills/humanizer"
NEEDED = ("SKILL.md", "references/ai-tells.md", "scripts/fact-diff.py", "scripts/slop-scan.py")

WRAPPER = """You are the humanizer step of a fact-checked content pipeline, in embedded mode. The humanizer skill's rules
follow below; they are the only source of what counts as an AI tell and how to fix it.

You receive numbered markdown paragraphs, each flagged for AI-writing tells (the flagged families are listed). Rewrite each
paragraph so the tells are gone and the meaning is the same. Change the packaging only.

Hard rules. A program checks them and rejects the whole paragraph on any violation:
- Every number, name, URL, code, model name and part name in a paragraph must appear in your rewrite exactly as written,
  and no new one may appear. Do not add a figure, a year, a count, a place or a claim, however plausible.
- Keep every markdown link and its target unchanged.
- One paragraph in, one paragraph out: no heading, no list, no blank line.
- Keep the first-person voice and the plain, short sentences of the source. Never add errors or casual filler.
- A tell that can only be fixed with a fact you do not have: leave that sentence as it is.

Output only <p n="N">rewritten paragraph</p> for each input paragraph, same N. No changelog, no commentary."""


@dataclass
class Rules:
    dir: Path
    system: str
    facts: Callable[[str], set]      # fact-diff.py facts(text)
    scan: Callable                   # slop-scan.py scan(text, allow) -> (i, paragraph, {family: [spans]})


def rules_dir() -> Path:
    return Path(os.environ.get(ENV_DIR) or DEFAULT_DIR).expanduser()


def _module(path: Path, name: str):
    spec = importlib.util.spec_from_file_location(name, path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


def load_rules(d: Path | None = None) -> tuple[Rules | None, str]:
    """-> (rules, "") or (None, the reason the step does nothing). A partial directory counts as missing: never ungated."""
    d = d or rules_dir()
    if not all((d / n).is_file() for n in NEEDED):
        return None, f"humanizer rules not found at {d}; drafts left as written"
    try:
        facts = _module(d / "scripts/fact-diff.py", "humanizer_fact_diff").facts
        scan = _module(d / "scripts/slop-scan.py", "humanizer_slop_scan").scan
        system = WRAPPER + "\n\n=== humanizer SKILL.md ===\n" + (d / "SKILL.md").read_text() + \
            "\n\n=== humanizer references/ai-tells.md ===\n" + (d / "references/ai-tells.md").read_text()
    except Exception as e:  # a skill whose scripts no longer import is as good as absent
        return None, f"humanizer rules at {d} unusable ({type(e).__name__}: {e}); drafts left as written"
    return Rules(d, system, facts, scan), ""


# ------------------------------------------------------------------ measuring

def tell_counts(text: str, rules: Rules) -> tuple[int, dict]:
    """Tell families that fire, counted per paragraph (the unit `slop-scan.py --summary` uses): (total, {family: n})."""
    fams: Counter = Counter()
    for _i, _p, hits in rules.scan(text, []):
        fams.update(hits.keys())
    return sum(fams.values()), dict(sorted(fams.items()))


def fact_delta(before: str, after: str, rules: Rules) -> list[str]:
    """The fabrication gate: [] when the hard facts are identical, else '- fact' (dropped) / '+ fact' (added) lines."""
    fa, fb = rules.facts(before), rules.facts(after)
    return [f"- {x}" for x in sorted(fa - fb)] + [f"+ {x}" for x in sorted(fb - fa)]


_LINK_TARGET = re.compile(r"\]\(([^)\s]+)")
_STRUCTURE = re.compile(r"^\s*(#|[-*+]\s|\d+[.)]\s|\||>|<|```|---)")


def _structure_problem(before: str, after: str) -> str:
    if not after.strip():
        return "empty rewrite"
    if re.search(r"\n\s*\n", after.strip()):
        return "rewrite is more than one paragraph"
    if _STRUCTURE.match(after) and not _STRUCTURE.match(before):
        return "rewrite changed the block type (heading, list, quote)"
    if sorted(_LINK_TARGET.findall(before)) != sorted(_LINK_TARGET.findall(after)):
        return "rewrite changed a markdown link target"
    return ""


# ------------------------------------------------------------------ paragraphs

def _norm(s: str) -> str:
    return re.sub(r"\s+", " ", s).strip().lower()


def _blocks(md: str) -> list[tuple[str, bool]]:
    """Alternating [(text, is_separator)]; blocks inside a code fence are marked as separators, so never touched."""
    parts, out, fence = re.split(r"(\n\s*\n)", md), [], False
    for i, p in enumerate(parts):
        if i % 2:
            out.append((p, True))
            continue
        was = fence
        fence ^= bool(p.count("```") % 2)
        out.append((p, was or "```" in p))
    return out


def _eligible(block: str, live_text: str) -> bool:
    """A prose paragraph. Not a heading (the buyer's question), list (Facts, Related), table, quote, code, or a passage
    that stands verbatim on the client's live page (their own words)."""
    b = block.strip()
    if not b or _STRUCTURE.match(b):
        return False
    return not (live_text and len(b) >= 20 and _norm(b) in live_text)


def _parse(text: str) -> dict[int, str]:
    return {int(n): body.strip() for n, body in re.findall(r'<p n="(\d+)">(.*?)</p>', text, re.S)}


# ------------------------------------------------------------------ the step

def _say(run_id: str, aid: str, decision: str, reason: str) -> None:
    prov, mdl = models.spec("humanizer")
    _trace(util.run_dir(run_id), "fix", f"humanize:{aid}", decision, f"{aid}: {reason}", f"drafts/{aid}.md", 0.0, 0,
           role="humanizer", provider=prov, model=mdl)


def _summary(status: str, **kw) -> dict:
    return {"status": status, "before": 0, "after": 0, "rewrites": 0, "rejected_rewrites": 0, "kept_original": 0,
            "rejected": [], "model": models.tag("humanizer"), **kw}


def humanize_draft(run_id: str, action_id: str, md: str, live_passages: list[str] | None = None,
                   llm: Callable | None = None, rules_path: Path | None = None) -> dict:
    """-> {"markdown": the text to fact-check, "summary": what fixes.json records under the draft}.

    `live_passages`: the client's live page text for an extend; paragraphs found verbatim in it are not touched.
    `llm(system, user, max_tokens=, role=) -> (text, cost)` defaults to util.llm (role "humanizer")."""
    rules, why = load_rules(rules_path)
    if rules is None:
        _say(run_id, action_id, "skipped", why)
        # the trace names the directory; fixes.json is shown in the panel, so its copy carries no host path
        return {"markdown": md, "summary": _summary("skipped", reason=why.replace(f" at {rules_path or rules_dir()}", ""))}
    before_n, before_f = tell_counts(md, rules)
    live = _norm(" ".join(live_passages or []))
    blocks = _blocks(md)
    cands = [i for i, (b, sep) in enumerate(blocks)
             if not sep and _eligible(b, live) and any(h for _, _, h in rules.scan(b, []))]
    base = _summary("done", before=before_n, after=before_n, families_before=before_f, families_after=before_f)
    if not cands:
        base["status"] = "clean"
        _say(run_id, action_id, "done", f"{before_n} AI tells, no paragraph to rewrite")
        return {"markdown": md, "summary": base}
    flags = {i: ", ".join(sorted({f for _, _, h in rules.scan(blocks[i][0], []) for f in h})) for i in cands}
    user = "\n\n".join(f'<p n="{k}" tells="{flags[i]}">\n{blocks[i][0].strip()}\n</p>' for k, i in enumerate(cands, 1))
    try:
        text, cost = (llm or util.llm)(rules.system, user, max_tokens=5000, role="humanizer")
        new = _parse(text)
    except Exception as e:  # a down model must not silently look like a clean page
        reason = f"humanizer model call failed ({type(e).__name__}: {e}); draft left as written"
        _say(run_id, action_id, "failed", reason)
        return {"markdown": md, "summary": dict(base, status="failed", reason=reason)}
    out = [b for b, _ in blocks]
    for k, i in enumerate(cands, 1):
        old, cand = blocks[i][0].strip(), new.get(k)
        if cand is None:
            base["kept_original"] += 1
            _say(run_id, action_id, "kept", f"paragraph {k}: the model returned no rewrite; original kept")
            continue
        problem = _structure_problem(old, cand)
        delta = [] if problem else fact_delta(old, cand, rules)
        if problem or delta:
            base["rejected_rewrites"] += 1
            base["rejected"].append({"changed": delta or [problem]})
            _say(run_id, action_id, "rejected", f"paragraph {k}: " + (problem or "rewrite would have changed a fact: " + "; ".join(delta[:6])) + "; original kept")
            continue
        n_old, n_new = tell_counts(old, rules)[0], tell_counts(cand, rules)[0]
        if n_new >= n_old:
            base["kept_original"] += 1
            _say(run_id, action_id, "kept", f"paragraph {k}: rewrite has {n_new} tells against {n_old}; original kept")
            continue
        lead = blocks[i][0][:len(blocks[i][0]) - len(blocks[i][0].lstrip())]
        out[i] = lead + cand + blocks[i][0][len(blocks[i][0].rstrip()):]
        base["rewrites"] += 1
        _say(run_id, action_id, "rewrote", f"paragraph {k}: {n_old} -> {n_new} AI tells, facts identical")
    result = "".join(out)
    whole = fact_delta(md, result, rules)  # the same gate over the whole page: a paragraph-level pass must not add up to a change
    if whole:
        base.update(status="failed", reason="whole-page fact set differs after the rewrites; draft left as written", rewrites=0)
        _say(run_id, action_id, "rejected", "whole page: " + "; ".join(whole[:6]) + "; draft left as written")
        return {"markdown": md, "summary": base}
    after_n, after_f = tell_counts(result, rules)
    base.update(after=after_n, families_after=after_f)
    _say(run_id, action_id, "done", f"{before_n} -> {after_n} AI tells, {base['rewrites']} rewrites, "
         f"{base['rejected_rewrites']} rejected (would have changed a fact)")
    return {"markdown": result, "summary": base}


def restate_after(summary: dict | None, final_md: str, rules_path: Path | None = None) -> None:
    """The fact-check can rewrite or drop sentences after this step: `after` describes the page the reviewer sees."""
    if not summary or summary.get("status") not in ("done", "clean"):
        return
    rules, _ = load_rules(rules_path)
    if rules is None:
        return
    summary["after_humanize"] = summary["after"]
    summary["after"], summary["families_after"] = tell_counts(final_md, rules)
