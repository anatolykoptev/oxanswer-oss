"""facts-needed.md: what the client must tell us for needs_facts drafts to become ready.

Questions the writer asked and claims the fact-checker had to cut for lack of evidence are pooled, merged across drafts by one
LLM call (grouping only, it adds nothing), and written as one line per missing fact with the drafts it unblocks. When diagnose
wrote interview.json, its questions are the asks and are listed first.
"""
from __future__ import annotations

from .expert import _questions
from .util import llm, parse_json, read_json, run_dir, trace

SYS = """You merge a pool of open items about a business into the SHORTEST list of questions to ask its owner.
Each item is labelled with the draft that wants it. Merge duplicates and near-duplicates (same missing fact) into ONE question.
Each question must be answerable in one or two sentences, concrete, neutral, and must not suggest an answer.
Items starting with "CUT:" are claims a fact-checker removed for lack of evidence: turn each into a question that would settle it.
Reply with JSON only: [{"question": "...", "drafts": ["act-01", ...]}]. Every draft id from the items must appear at least once."""


def needs(run_id: str) -> str:
    rd = run_dir(run_id)
    fx = read_json(rd / "fixes.json")
    from .facts import load_facts
    from .retrieve import Index
    from .writer import open_questions
    index = Index(load_facts(run_id)["facts"])
    items, cost0 = [], 0.0
    for d in fx["drafts"]:
        if d["status"] == "blocked":
            continue
        qs, c0 = open_questions(d.get("questions", []), index)  # the writer over-asks: keep what the site facts leave open
        cost0 += c0
        for q in qs:
            items.append((d["action_id"], q))
        for c in d.get("removed_claims", []):
            if c["verdict"] == "no_evidence":
                items.append((d["action_id"], "CUT: " + c["text"]))
    text, cost = llm(SYS, "\n".join(f"[{a}] {q}" for a, q in items), max_tokens=6000)
    merged = parse_json(text)
    out = [f"# Facts needed for {run_id}", "",
           "One line per missing fact. Answer in one or two sentences; each answer becomes a fact (source: owner interview) and the "
           "listed drafts are re-drafted and re-checked. Nothing is published until the owner approves.", ""]
    iq = _questions(rd)
    if iq:
        out += ["## Interview questions (diagnose)", ""]
        for qid, q in iq.items():
            out.append(f"- **{qid}** {q.get('question') or q.get('text')} (unblocks: {', '.join(q.get('action_ids', [])) or '-'})")
        out.append("")
    out += ["## Open items from the drafts", ""]
    for i, m in enumerate(merged, 1):
        out.append(f"{i}. {m['question']} (unblocks: {', '.join(m.get('drafts', []))})")
    out.append("")
    (rd / "facts-needed.md").write_text("\n".join(out))
    cost += cost0
    trace(run_id, "needs", "written", f"{len(merged)} questions from {len(items)} open items across "
          f"{len({a for a, _ in items})} needs_facts drafts", "facts-needed.md", cost)
    return "\n".join(out)
