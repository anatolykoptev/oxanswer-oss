"""The humanize sub-step: a rewrite may repackage a paragraph and never change its facts; missing rules do nothing
and say so; the step sits between the writer and the fact-check. No model is ever called: the client is a fake."""
import json
import urllib.request
from pathlib import Path

import pytest

from oxanswer.common import local_llm
from oxanswer.fix import humanize, pipeline, util

REAL_DIR = Path("~/.claude/skills/humanizer").expanduser()

# Stand-in rules directory: same files and the same two function contracts as the humanizer skill
# (fact-diff.py facts(text) -> set, slop-scan.py scan(text, allow) -> (i, paragraph, {family: spans})),
# so CI, which has no ~/.claude, runs the same tests. The real skill runs through the same tests when it is present.
FACT_DIFF = '''
import re
def facts(t):
    return set(re.findall(r"https?://\\S+|\\$?\\d[\\d,.]*|\\b(?!The\\b)[A-Z][A-Za-z]{2,}(?: [A-Z][A-Za-z]+)*", t))
'''
SLOP_SCAN = '''
import re
FAM = {"dash": re.compile(r"\\s—\\s"), "ing-tail": re.compile(r",\\s(ensuring|highlighting)\\b")}
def scan(text, allow):
    for i, p in enumerate(re.split(r"\\n\\s*\\n", text)):
        p = p.strip()
        if len(p.split()) >= 6:
            yield i, p, {k: [m.group(0)] for k, rx in FAM.items() for m in [rx.search(p)] if m}
'''

PAGE = """# Volvo battery registration in Rivertown

I register new Volvo batteries — the car needs the new battery coded to the charger, ensuring the system charges correctly.

## What does it cost?

The visit costs $300 — I come to the car in Rivertown.

- Price: $300
"""
P1_OK = "I register new Volvo batteries. The car needs the new battery coded to the charger so the system charges correctly."
P2_FABRICATED = "The visit costs $350. I come to the car in Rivertown."  # the number changed


@pytest.fixture(autouse=True)
def no_model(monkeypatch, tmp_path):
    """Hard stop: nothing in this file may reach a model, local or paid."""
    def boom(*a, **k):
        raise AssertionError("a real model call was attempted")
    monkeypatch.setattr(local_llm, "chat", boom)
    monkeypatch.setattr(local_llm, "_post", boom)
    monkeypatch.setattr(urllib.request, "urlopen", boom)
    monkeypatch.setenv("OXANSWER_RUNS", str(tmp_path / "runs"))
    (tmp_path / "runs" / "r1").mkdir(parents=True)


@pytest.fixture(params=["stand-in", pytest.param("real", marks=pytest.mark.skipif(
    not (REAL_DIR / "scripts/fact-diff.py").is_file(), reason="humanizer skill not installed here"))])
def rules_path(request, tmp_path):
    if request.param == "real":
        return REAL_DIR
    d = tmp_path / "rules"
    (d / "scripts").mkdir(parents=True)
    (d / "references").mkdir()
    (d / "SKILL.md").write_text("# humanizer\n")
    (d / "references/ai-tells.md").write_text("# tells\n")
    (d / "scripts/fact-diff.py").write_text(FACT_DIFF)
    (d / "scripts/slop-scan.py").write_text(SLOP_SCAN)
    return d


def fake_llm(replies: dict[int, str], calls: list):
    def llm(system, user, max_tokens=0, role=""):
        calls.append({"role": role, "user": user, "system": system})
        return "\n".join(f'<p n="{n}">{t}</p>' for n, t in replies.items()), 0.0
    return llm


def events(tmp_path):
    return [json.loads(l) for l in (tmp_path / "runs/r1/trace.jsonl").read_text().splitlines()]


# Mutation: in oxanswer/fix/humanize.py make fact_delta return [] (or delete its call in the per-paragraph gate) and the
# fabricated "$350" rewrite is accepted: this test goes RED on the rejected_rewrites / text assertions.
def test_rewrite_that_changes_a_number_is_rejected_and_original_kept(tmp_path, rules_path):
    calls: list = []
    out = humanize.humanize_draft("r1", "act-1", PAGE, llm=fake_llm({1: P1_OK, 2: P2_FABRICATED}, calls), rules_path=rules_path)
    md, s = out["markdown"], out["summary"]
    assert "The visit costs $300 — I come to the car in Rivertown." in md and "$350" not in md  # original kept, byte for byte
    assert P1_OK in md and "ensuring" not in md                                                    # the clean rewrite went in
    assert md.startswith("# Volvo battery registration in Rivertown\n\nI register") and md.endswith("- Price: $300\n")
    assert (s["status"], s["rewrites"], s["rejected_rewrites"], s["before"], s["after"]) == ("done", 1, 1, 3, 1)
    assert any("$350" in c for c in s["rejected"][0]["changed"])
    assert [c["role"] for c in calls] == ["humanizer"] and len(calls) == 1   # one call per draft, only flagged paragraphs sent
    assert "What does it cost" not in calls[0]["user"] and "Price: $300" not in calls[0]["user"]
    ev = [e for e in events(tmp_path) if e["step"] == "humanize:act-1"]
    rej = [e for e in ev if e["decision"] == "rejected"]
    assert len(rej) == 1 and "would have changed a fact" in rej[0]["reason"] and "$350" in rej[0]["reason"]
    assert (rej[0]["stage"], rej[0]["role"], rej[0]["provider"]) == ("fix", "humanizer", "local") and rej[0]["model"]
    assert ev[-1]["decision"] == "done" and "3 -> 1 AI tells, 1 rewrites, 1 rejected" in ev[-1]["reason"]


def test_rewrite_that_adds_a_link_or_changes_block_type_is_rejected(tmp_path, rules_path):
    md = "# T\n\nI register new Volvo batteries — the car needs it done properly, ensuring the system charges.\n"
    for bad in ("I register new Volvo batteries.\n\nThe car needs it done properly.", "- I register new Volvo batteries."):
        out = humanize.humanize_draft("r1", "act-1", md, llm=fake_llm({1: bad}, []), rules_path=rules_path)
        assert out["markdown"] == md and out["summary"]["rejected_rewrites"] == 1


def test_verbatim_live_page_paragraph_is_not_sent(tmp_path, rules_path):
    live = "I register new Volvo batteries — the car needs it done properly, ensuring the system charges."
    calls: list = []
    out = humanize.humanize_draft("r1", "act-1", "# T\n\n" + live + "\n", [live], llm=fake_llm({}, calls), rules_path=rules_path)
    assert calls == [] and out["markdown"] == "# T\n\n" + live + "\n" and out["summary"]["status"] == "clean"


def test_missing_rules_dir_changes_nothing_and_says_so(tmp_path):
    gone = tmp_path / "nowhere"
    out = humanize.humanize_draft("r1", "act-1", PAGE, llm=lambda *a, **k: pytest.fail("model called without rules"), rules_path=gone)
    assert out["markdown"] == PAGE
    assert (out["summary"]["status"], out["summary"]["reason"]) == ("skipped", "humanizer rules not found; drafts left as written")  # no host path in fixes.json
    ev = [e for e in events(tmp_path) if e["step"] == "humanize:act-1"]
    assert [(e["decision"], e["reason"]) for e in ev] == [("skipped", f"act-1: humanizer rules not found at {gone}; drafts left as written")]


def test_partial_rules_dir_is_missing_never_ungated(tmp_path, rules_path):
    (tmp_path / "half").mkdir()
    (tmp_path / "half/SKILL.md").write_text("x")  # the gate script is absent
    out = humanize.humanize_draft("r1", "act-1", PAGE, llm=lambda *a, **k: pytest.fail("ran ungated"), rules_path=tmp_path / "half")
    assert out["markdown"] == PAGE and out["summary"]["status"] == "skipped"


def test_env_var_and_default_pick_the_rules_dir(monkeypatch, tmp_path):
    monkeypatch.setenv("OXANSWER_HUMANIZER_DIR", str(tmp_path / "x"))
    assert humanize.rules_dir() == tmp_path / "x"
    monkeypatch.delenv("OXANSWER_HUMANIZER_DIR")
    assert humanize.rules_dir() == REAL_DIR


def test_model_failure_is_visible_not_a_clean_page(tmp_path, rules_path):
    def down(*a, **k):
        raise RuntimeError("server down")
    out = humanize.humanize_draft("r1", "act-1", PAGE, llm=down, rules_path=rules_path)
    assert out["markdown"] == PAGE and out["summary"]["status"] == "failed" and "server down" in out["summary"]["reason"]
    assert [e["decision"] for e in events(tmp_path)] == ["failed"]


# ------------------------------------------------------------------ pipeline order

def _run(tmp_path, monkeypatch, rules_path):
    rd = tmp_path / "runs" / "r1"
    util_json = lambda name, obj: (rd / name).write_text(json.dumps(obj))  # noqa: E731
    util_json("brief.json", {"business": {"name": "Acme Garage", "domain": "acme-garage.test"}, "queries": []})
    util_json("diagnosis.json", {"gaps": [], "actions": [{"id": "act-1", "kind": "page", "title": "Volvo battery registration in Rivertown",
                                                          "job": "battery", "priority": 1}]})
    util_json("facts.json", {"facts": [{"id": "site:phone", "kind": "site", "text": "Phone (650) 555-0100", "source_url": "https://acme-garage.test/",
                                        "section": ""}], "source_urls": ["https://acme-garage.test/"], "site_settings": {}, "built_at": "t"})
    monkeypatch.setenv("OXANSWER_HUMANIZER_DIR", str(rules_path))
    order: list[str] = []

    def write_page(*a, **k):
        order.append("write_page")
        return {"slug": "s", "meta": "m", "markdown": PAGE, "questions": [], "cost_usd": 0.0, "links": [], "facts_used": []}

    def llm(system, user, max_tokens=0, role=""):
        order.append("humanize:" + role)
        return f'<p n="1">{P1_OK}</p>\n<p n="2">{P2_FABRICATED}</p>', 0.0

    def check_and_repair(run_id, md, *a, **k):
        order.append("check_and_repair")
        order.append("checked:" + ("humanized" if P1_OK in md else "raw"))
        return {"markdown": md, "claims": [], "caught": [], "questions": [], "cost_usd": 0.0, "rounds": 0, "dropped": 0,
                "bad_links": [], "first_pass_claims": 0}

    monkeypatch.setattr(pipeline, "write_page", write_page)
    monkeypatch.setattr(pipeline, "check_and_repair", check_and_repair)
    monkeypatch.setattr(pipeline, "open_questions", lambda qs, index: ([], 0.0))
    monkeypatch.setattr(util, "llm", llm)
    return pipeline.run_fix("r1"), order, rd


# Mutation: delete the humanize_draft(...) line in pipeline.run_fix (or move it below check_and_repair) and this goes RED:
# the order list loses "humanize:humanizer" or the fact-checker receives the raw writer text.
def test_pipeline_runs_writer_then_humanize_then_factcheck(tmp_path, monkeypatch, rules_path):
    out, order, rd = _run(tmp_path, monkeypatch, rules_path)
    assert order == ["write_page", "humanize:humanizer", "check_and_repair", "checked:humanized"]
    d = out["drafts"][0]
    assert (d["humanize"]["status"], d["humanize"]["before"], d["humanize"]["after"], d["humanize"]["rejected_rewrites"]) == ("done", 3, 1, 1)
    assert json.loads((rd / "fixes.json").read_text())["drafts"][0]["humanize"]["rejected_rewrites"] == 1
    assert "The visit costs $300 — I come" in (rd / "drafts/act-1.md").read_text()  # the fabricated rewrite never reached the draft


def test_pipeline_without_rules_leaves_the_writer_text_and_records_why(tmp_path, monkeypatch):
    out, order, rd = _run(tmp_path, monkeypatch, tmp_path / "nowhere")
    assert order == ["write_page", "check_and_repair", "checked:raw"]
    assert out["drafts"][0]["humanize"]["status"] == "skipped"
    assert (rd / "drafts/act-1.md").read_text() == PAGE


@pytest.mark.skipif(not (REAL_DIR / "scripts/fact-diff.py").is_file(), reason="humanizer skill not installed here")
def test_real_skill_scripts_keep_the_interface_we_call():
    rules, why = humanize.load_rules(REAL_DIR)
    assert rules is not None, why
    assert humanize.tell_counts("I run the shop — and it is a robust, seamless place to leave a car.", rules)[0] >= 2
    assert humanize.fact_delta("For 2 hours it costs $300 in Rivertown.", "For 2 hours it costs $350 in Rivertown.", rules)
    assert humanize.fact_delta("For 2 hours it costs $300 in Rivertown.", "It costs $300 in Rivertown for 2 hours.", rules) == []
