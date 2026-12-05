import json
from pathlib import Path

from oxanswer.diagnose import evidence, run

FX = Path(__file__).parent / "fixtures" / "diagnose_run"


def _load():
    brief = json.loads((FX / "brief.json").read_text())
    answers = [json.loads(line) for line in (FX / "answers.jsonl").read_text().splitlines()]
    return brief, answers


def test_query_stats_from_answers_fixture():
    brief, answers = _load()
    rows = {r["query_id"]: r for r in evidence.query_stats(brief, answers)}
    assert rows["A01"]["rate"] == 1.0 and rows["A01"]["mean_rank"] == 1
    assert rows["A07"]["rate"] == 0.0 and rows["A07"]["mean_rank"] is None
    assert rows["A04"]["rate"] == 0.5
    # target brand never listed as its own competitor; own-domain citations split off
    assert all("Acme" not in c["name"] for r in rows.values() for c in r["competitors"])
    assert [c["url"] for c in rows["A04"]["cited_target"]] == ["https://acme-garage.test/services/control-unit-replacement-adaptation"]
    assert rows["A04"]["cited_external"][0]["url"] == "https://fourth-street-auto.test/rates"


def test_select_prefers_weakest_and_leaves_named_queries_alone():
    brief, answers = _load()
    sel, out, mode = evidence.select(evidence.query_stats(brief, answers))
    assert mode == "gaps"
    assert [r["query_id"] for r in out] == ["A01"]
    assert sel[0]["query_id"] in ("A07", "A12")  # rate 0.0 first


def test_select_defends_weakest_when_everything_is_named():
    brief, answers = _load()
    for a in answers:
        a["target_named"], a["target_rank"] = True, 1
    sel, out, mode = evidence.select(evidence.query_stats(brief, answers))
    assert mode == "defend" and len(sel) == 5


def test_validate_drops_invented_urls_and_ids():
    plan_out = {"gaps": [{"query_ids": ["A07", "ZZZ"], "job": "j", "why_competitor_wins": "w", "coverage": "PARTIAL",
                          "evidence_urls": ["https://made.up/x"], "target_page_url": "https://t.test/not-in-inventory",
                          "missing_on_target": []}],
                "actions": [{"kind": "page", "title": "t", "job": "j", "priority": 7, "expected_effect": "e", "query_ids": ["A07", "ZZZ"]}],
                "excluded": []}
    per_query = [{"query_id": "A07", "evidence_urls": ["https://riverside-coding.test/"]}]
    clean, notes = run._validate(plan_out, per_query, {"https://t.test/a"}, {"https://riverside-coding.test/", "https://t.test/a"}, {"A07"})
    g = clean["gaps"][0]
    assert g["query_ids"] == ["A07"] and g["evidence_urls"] == ["https://riverside-coding.test/"]
    assert g["target_page_url"] is None and g["coverage"] == "NONE"
    assert clean["actions"][0]["id"] == "act-01" and clean["actions"][0]["priority"] == 1
    assert notes


def test_target_brand_matches_aliases_and_spelling_variants():
    names = ["Acme Garage", "Acme", "acme-garage.test"]
    assert evidence.is_target_brand("AcmeGarage", names)
    assert evidence.is_target_brand("AcMe", names)
    assert not evidence.is_target_brand("Northgate Euro Garage", names)


def test_query_stats_copies_visibility_json_instead_of_recomputing():
    brief, answers = _load()
    vis = {"per_query": [{"query_id": "A04", "named": 9, "total": 20, "rate": 0.45,
                          "top_competitors": [{"name": "Four B Auto (merged)", "rate": 0.7}]}]}
    rows = {r["query_id"]: r for r in evidence.query_stats(brief, answers, vis)}
    assert (rows["A04"]["named"], rows["A04"]["runs"], rows["A04"]["rate"]) == (9, 20, 0.45)  # not the 1/2 the answers give
    assert rows["A04"]["competitors"] == [{"name": "Four B Auto (merged)", "rate": 0.7}]
    assert rows["A07"]["rate"] == 0.0  # query absent from visibility falls back to answers


def test_every_real_run_query_summary_matches_visibility_json():
    """One source of truth: diagnosis.json query_summary rates and competitor rates == visibility.json per_query."""
    from oxanswer.common import runs_root
    checked = 0
    for rd in sorted(runs_root().glob("*")):
        if not (rd / "diagnosis.json").exists() or not (rd / "visibility.json").exists():
            continue
        vis = {q["query_id"]: q for q in json.loads((rd / "visibility.json").read_text())["per_query"]}
        for q in json.loads((rd / "diagnosis.json").read_text()).get("query_summary", []):
            v = vis.get(q["query_id"])
            if v is None:
                continue
            assert (q["named"], q["runs"], q["rate"]) == (v["named"], v["total"], v["rate"]), (rd.name, q["query_id"])
            assert q["named_alongside"] == v["top_competitors"], (rd.name, q["query_id"])
            checked += 1
    if not checked:
        import pytest
        pytest.skip("no run with both diagnosis.json and visibility.json")
