"""Off-site citation strategy: retrieved column, channels, threads, priority, stable ids, rebuild without spend, fix stage.
Synthetic domains and thread URLs only."""
import json

import pytest

from oxanswer.diagnose import llm, partners, run as drun
from oxanswer.fix import pipeline

BRIEF = {"business": {"name": "Acme Garage", "domain": "acme-garage.test"}, "queries": [{"id": "Q1", "text": "q one"}, {"id": "Q2", "text": "q two"}]}
FORUM = "forum.test"
T1, T2 = f"https://{FORUM}/r/cars/comments/aaa/engine-wont-turn-over/", f"https://{FORUM}/r/cars/comments/bbb/dash-lights-flicker/"


def ans(qid, engine, cited=(), retrieved=None, brands=()):
    a = {"query_id": qid, "engine": engine, "cited_urls": list(cited), "brands_named": list(brands)}
    if retrieved is not None:
        a["retrieved_urls"] = list(retrieved)
    return a


ANSWERS = [
    ans("Q1", "chatgpt", [T1, "https://acme-garage.test/a", "https://dir.test/best"], [T1]),
    ans("Q1", "perplexity", [T1, "https://dir.test/best"], [T1, f"https://{FORUM}/"]),
    ans("Q2", "claude", [T2, "https://dir.test/best", "https://acme-garage.test/b"], [T2]),
    ans("Q2", "gemini", ["https://acme-garage.test/a", "https://acme-garage.test/b", "https://acme-garage.test/c"]),  # gemini never fills retrieved_urls
    ans("Q2", "chatgpt", ["https://acme-garage.test/b"], ["https://readonly.test/x", "https://video.test/watch?v=1"]),
    ans("Q1", "chatgpt", ["https://video.test/watch?v=1", "https://video.test/watch?v=2"]),
    ans("Q3", "perplexity", [], [T1]),  # forum.test read for a query where it is not cited
]
SOURCES = [  # stored assessments
    {"domain": FORUM, "kind": "community", "worth_it": "high", "target_listed": "no", "reason": "r", "how_to_get_listed": "route", "criteria": None,
     "listing_caution": "no rating claims", "submission_url": None, "rule_conflict": None},
    {"domain": "dir.test", "kind": "directory", "worth_it": "medium", "target_listed": "no", "reason": "r", "how_to_get_listed": "claim page", "criteria": None,
     "listing_caution": None, "submission_url": None, "rule_conflict": None},
    {"domain": "video.test", "kind": "video", "worth_it": "medium", "target_listed": "no", "reason": "r", "how_to_get_listed": "channel", "criteria": None,
     "listing_caution": None, "submission_url": None, "rule_conflict": None},
]
GAPS = [{"query_ids": ["Q1"], "job": "j1", "target_page_url": "https://acme-garage.test/starting"}, {"query_ids": ["Q2"], "job": "j2", "target_page_url": None}]


def full_sources():
    return partners.rebuild_sources(BRIEF, ANSWERS, SOURCES)


def rows():
    return {r["domain"]: r for r in partners.rank_sources(BRIEF, ANSWERS)}


def test_retrieved_is_a_separate_column_and_never_ranks():
    r = rows()
    # Mutation: merging retrieved_urls into the cited counters makes forum.test cited 5x and readonly.test appear before dir.test in citations.
    assert r[FORUM]["citations"] == 3 and r[FORUM]["retrieved"] == 4
    assert r[FORUM]["retrieved_engines"] == ["chatgpt", "claude", "perplexity"]  # gemini exposes none
    # a domain only retrieved ranks, after every cited one, with zero citations
    assert r["readonly.test"]["citations"] == 0 and r["readonly.test"]["retrieved"] == 1
    order = [x["domain"] for x in partners.rank_sources(BRIEF, ANSWERS)]
    assert order.index("readonly.test") > max(order.index(d) for d in (FORUM, "dir.test", "video.test"))


def test_threads_cover_cited_and_retrieved_urls_but_not_the_bare_domain():
    th = rows()[FORUM]["threads"]
    assert [t["url"] for t in th] == [T1, T2]
    assert th[0]["cited"] == 2 and th[0]["retrieved"] == 3 and th[0]["query_ids"] == ["Q1", "Q3"] and th[0]["engines"] == ["chatgpt", "perplexity"]


def test_youtube_is_no_longer_skipped():
    # Mutation: putting "youtube.com" back into SKIP_HOSTS drops the domain and the assertion fails.
    a = [ans("Q1", "chatgpt", ["https://www.youtube.com/watch?v=abc"])]
    assert [r["domain"] for r in partners.rank_sources(BRIEF, a)] == ["youtube.com"]
    assert "video" in partners.SCHEMA["properties"]["kind"]["enum"]


def build(existing=(), on_site=()):
    return partners.listing_actions(full_sources(), list(existing), GAPS, {T1: {"title": "Engine won't turn over"}}, list(on_site))


def test_video_source_yields_a_video_action():
    # Mutation: dropping "video" from OFFSITE_CHANNELS leaves video.test without an action.
    a = {x["source_domain"]: x for x in build()}["video.test"]
    assert a["channel"] == "video" and a["title"].startswith("Answer on video: the 2 videos the engines cite for Q1")
    assert any("short video" in o for o in a["outline"])


def test_community_action_lists_threads_with_our_page_and_playbook():
    # Mutation: removing the `threads` build in listing_actions (or the our_page lookup) fails these assertions.
    a = {x["source_domain"]: x for x in build()}[FORUM]
    assert a["channel"] == "community" and a["title"] == f"Answer the 2 threads on {FORUM} the engines read (Q1, Q2, Q3)"
    t1, t2 = a["threads"]
    assert t1["url"] == T1 and t1["title"] == "Engine won't turn over" and t1["our_page"] == "https://acme-garage.test/starting"
    assert t2["title"] == "dash lights flicker" and t2["our_page"] is None  # slug title, gap without a target page
    assert a["outline"][0].startswith("A named person from the business answers") and "Profile must respect the content rules: no rating claims" in a["outline"]
    assert a["outline"].index("route") > 3  # playbook precedes the model's route
    assert {x["source_domain"]: x for x in build()}["dir.test"]["title"] == "Get listed on dir.test"


def acts(n):
    return [{"id": f"act-{i:02d}", "kind": "extend", "priority": i, "title": f"page {i}", "job": "j", "expected_effect": "e"} for i in range(1, n + 1)]


def test_priority_strong_offsite_after_first_onsite_rest_after_onsite():
    # target cited in 4 answers: forum.test (5 cited answers) and dir.test (4) qualify, video.test (2) does not.
    assert partners.target_cited_answers(BRIEF, ANSWERS) == 4
    srcs = [{**s, "cited_answers": c} for s, c in zip(full_sources(), (5, 4, 2))]
    assert [s["domain"] for s in srcs] == [FORUM, "dir.test", "video.test"]
    on = acts(3)
    placed = partners.place_offsite(on, partners.listing_actions(srcs, [], GAPS, {}, on), srcs, target_cited=4)
    # Mutation: appending off-site actions after all on-site work (the old behaviour) fails the order below.
    assert [a["id"] for a in placed] == ["act-01", "act-04", "act-05", "act-02", "act-03", "act-06"]
    assert [a["priority"] for a in placed] == [1, 2, 3, 4, 5, 6]
    assert {a["id"]: a["kind"] for a in placed}["act-06"] == "listing"


def diagnosis():
    sources = full_sources()
    on = acts(3)
    off = partners.listing_actions(sources, [], GAPS, {}, on)
    return {"gaps": GAPS, "sources": sources,
            "actions": [drun._action_out(a) for a in partners.place_offsite(on, off, sources, 4)]}


def write_run(tmp_path, monkeypatch, d):
    monkeypatch.setenv("OXANSWER_RUNS", str(tmp_path))
    rd = tmp_path / "run1"
    rd.mkdir()
    (rd / "brief.json").write_text(json.dumps(BRIEF))
    (rd / "answers.jsonl").write_text("\n".join(json.dumps(a) for a in ANSWERS))
    (rd / "diagnosis.json").write_text(json.dumps(d))
    (rd / "interview.json").write_text(json.dumps({"questions": [{"action_ids": [a["id"] for a in d["actions"] if a.get("source_domain") == FORUM]}]}))
    return rd


def boom(*a, **k):
    raise AssertionError("unexpected LLM, writer or network call")


def test_ids_stay_stable_across_rebuild_and_new_sources_take_the_next_id(tmp_path, monkeypatch):
    d = diagnosis()
    ids = {a["source_domain"]: a["id"] for a in d["actions"] if a.get("source_domain")}
    rd = write_run(tmp_path, monkeypatch, d)
    # a fourth domain gets assessed later; the order of the answers shifts so ranks change
    extra = [ans("Q1", "chatgpt", ["https://new.test/p"] * 1) for _ in range(9)]
    (rd / "answers.jsonl").write_text("\n".join(json.dumps(a) for a in extra + ANSWERS))
    d["sources"].append({**SOURCES[1], "domain": "new.test", "citations": 1, "cited_urls": [], "query_ids": ["Q1"], "named_alongside": [], "threads": []})
    (rd / "diagnosis.json").write_text(json.dumps(d))
    out = drun.rebuild_offsite("run1")
    after = {a["source_domain"]: a["id"] for a in out["actions"] if a.get("source_domain")}
    # Mutation: renumbering off-site actions from the on-site count (ignoring `existing`) changes these ids and the assertion fails.
    assert all(after[k] == v for k, v in ids.items())
    assert after["new.test"] == "act-07"
    iv = json.loads((rd / "interview.json").read_text())["questions"][0]["action_ids"]
    assert {a["id"]: a.get("source_domain") for a in out["actions"]}[iv[0]] == FORUM


def test_dropped_source_keeps_its_action_marked_stale(tmp_path, monkeypatch):
    d = diagnosis()
    write_run(tmp_path, monkeypatch, d)
    (tmp_path / "run1" / "answers.jsonl").write_text("\n".join(json.dumps(a) for a in ANSWERS if "video.test" not in json.dumps(a)))
    out = drun.rebuild_offsite("run1")
    vid = next(a for a in out["actions"] if a.get("source_domain") == "video.test")
    assert vid["stale"] is True and vid["id"] == next(a["id"] for a in d["actions"] if a.get("source_domain") == "video.test")
    assert vid["priority"] == len(out["actions"])
    assert next(s for s in out["sources"] if s["domain"] == "video.test")["stale"] is True


def test_rebuild_makes_no_llm_or_network_call_and_unassessed_domain_gets_no_action(tmp_path, monkeypatch):
    d = diagnosis()
    write_run(tmp_path, monkeypatch, d)
    from oxanswer.common import web
    monkeypatch.setattr(llm, "structured", boom)
    monkeypatch.setattr(web, "read", boom)
    monkeypatch.setattr(web, "fetch_html", boom)
    monkeypatch.setattr(partners.subprocess, "run", boom)
    out = drun.rebuild_offsite("run1")  # Mutation: calling partners.run_sources (LLM + web) from rebuild_offsite trips boom
    ro = next(s for s in out["sources"] if s["domain"] == "readonly.test")
    assert ro["assessed"] is False and ro["retrieved"] == 1 and "kind" not in ro
    assert not any(a.get("source_domain") == "readonly.test" for a in out["actions"])
    assert next(s for s in out["sources"] if s["domain"] == FORUM)["assessed"] is True


def test_cli_rebuild_flag(tmp_path, monkeypatch, capsys):
    write_run(tmp_path, monkeypatch, diagnosis())
    from oxanswer.diagnose import cli
    assert cli.main(["--rebuild-offsite", "run1"]) == 0
    assert "no model or network call" in capsys.readouterr().out


def test_fix_stage_makes_no_draft_for_community_or_video_actions(tmp_path, monkeypatch):
    d = diagnosis()
    rd = write_run(tmp_path, monkeypatch, d)
    only = [a["id"] for a in d["actions"] if a.get("channel") in ("community", "video")]
    assert len(only) == 2
    monkeypatch.setattr(pipeline, "build_facts", lambda *a, **k: None)
    monkeypatch.setattr(pipeline, "load_facts", lambda run_id: {"facts": [], "source_urls": [], "site_settings": {}})
    for fn in ("write_page", "humanize_draft", "check_and_repair", "open_questions"):
        monkeypatch.setattr(pipeline, fn, boom)
    out = pipeline.run_fix("run1", only=only, base="https://acme-garage.test")
    # Mutation: removing the HUMAN_CHANNELS branch sends the action to write_page, which raises.
    drafts = {x["action_id"]: x for x in out["drafts"]}
    assert set(drafts) == set(only)
    for x in drafts.values():
        assert x["status"] == "blocked" and x["blocked_reason"] == pipeline.HUMAN_CHANNEL_REASON and x["claims"] == [] and x["cost_usd"] == 0.0


def test_fix_stage_skips_stale_actions(tmp_path, monkeypatch):
    d = diagnosis()
    for a in d["actions"]:
        if a.get("source_domain") == FORUM:
            a["stale"] = True
    write_run(tmp_path, monkeypatch, d)
    monkeypatch.setattr(pipeline, "build_facts", lambda *a, **k: None)
    monkeypatch.setattr(pipeline, "load_facts", lambda run_id: {"facts": [], "source_urls": [], "site_settings": {}})
    ids = {a["id"] for a in d["actions"] if a.get("channel") == "video"}
    out = pipeline.run_fix("run1", only=list(ids | {a["id"] for a in d["actions"] if a.get("stale")}), base="https://acme-garage.test")
    assert {x["action_id"] for x in out["drafts"]} == ids


# ---- review round 1 ----

def test_action_query_ids_stay_cited_only_and_retrieved_ones_are_separate():
    # Mutation: putting the cited+retrieved union into the action's query_ids fails the first assertion.
    a = {x["source_domain"]: x for x in build()}[FORUM]
    assert a["query_ids"] == ["Q1", "Q2"] and a["retrieved_query_ids"] == ["Q1", "Q2", "Q3"]


def test_priority_promotes_nothing_when_target_or_source_is_never_cited():
    srcs = [{**s, "cited_answers": c} for s, c in zip(full_sources(), (5, 4, 0))]
    on = acts(3)
    offs = partners.listing_actions(srcs, [], GAPS, {}, on)
    # Mutation: dropping the `target_cited > 0` guard promotes every off-site action to position 2.
    assert [a["id"] for a in partners.place_offsite(on, offs, srcs, target_cited=0)][:2] == ["act-01", "act-02"]
    # a source with zero cited answers is never promoted, even against a cited target
    placed = partners.place_offsite(on, [a for a in offs if a["source_domain"] == "video.test"], srcs, target_cited=1)
    assert [a["id"] for a in placed][:2] == ["act-01", "act-02"]


def test_plan_offsite_ids_never_collide_with_on_site_ids():
    on = acts(3)
    placed = partners.plan_offsite(on, [], full_sources(), BRIEF, ANSWERS, GAPS, {})
    ids = [a["id"] for a in placed]
    # Mutation: dropping on_site from the id allocation restarts off-site ids at act-01 and collides.
    assert len(ids) == len(set(ids)) and min(i for i in ids if i not in {"act-01", "act-02", "act-03"}) == "act-04"


def test_run_places_off_site_actions_through_plan_offsite(tmp_path, monkeypatch):
    monkeypatch.setenv("OXANSWER_RUNS", str(tmp_path))
    rd = tmp_path / "run1"
    rd.mkdir()
    (rd / "brief.json").write_text(json.dumps(BRIEF))
    (rd / "answers.jsonl").write_text("\n".join(json.dumps(a) for a in ANSWERS))
    crawl_report = {"robots_ai_bots": {}, "llms_txt": False, "sitemap": True, "bing_indexed": None, "schema_types": [],
                    "details": {"render_without_js": {"verdict": "ok"}}}
    monkeypatch.setattr(drun.crawl, "crawl_domain", lambda *a, **k: crawl_report)
    monkeypatch.setattr(drun.crawl, "inventory", lambda *a, **k: [])
    monkeypatch.setattr(drun.evidence, "query_stats", lambda *a, **k: [])
    monkeypatch.setattr(drun.evidence, "select", lambda rows: ([], [], "defend"))
    monkeypatch.setattr(drun.evidence, "load_profiles", lambda *a, **k: {})
    plan = {"gaps": [], "excluded": [], "actions": [{"id": "x", "kind": "extend", "title": f"page {i}", "job": "j", "priority": i, "expected_effect": "e",
                                                       "query_ids": [], "facts_needed": [], "outline": []} for i in (1, 2, 3)]}
    monkeypatch.setattr(drun.plan, "build_plan", lambda *a, **k: (plan, 0.0, 0))
    monkeypatch.setattr(drun.partners, "run_sources", lambda *a, **k: (full_sources(), 0.0, []))
    monkeypatch.setattr(drun.community_mod, "gather", lambda *a, **k: {})
    monkeypatch.setattr(drun.interview, "build", lambda *a, **k: ({"questions": []}, 0.0, 0))
    out = drun.run("run1", skip_bing=True)
    ids = [a["id"] for a in out["actions"]]
    # Mutation: appending off-site actions without on_site (the pre-review code) restarts their ids at act-01.
    assert ids[:1] == ["act-01"] and len(ids) == len(set(ids)) == 6
    assert {a["id"] for a in out["actions"] if a["kind"] == "listing"} == {"act-04", "act-05", "act-06"}


def test_unassessed_rows_do_not_count_against_the_source_cap(monkeypatch):
    monkeypatch.setattr(partners, "MAX_SOURCES", 3)
    answers = ANSWERS + [ans("Q1", "chatgpt", ["https://unassessed.test/p"]) for _ in range(9)]
    out = {s["domain"]: s for s in partners.rebuild_sources(BRIEF, answers, SOURCES)}
    # Mutation: capping the pool (assessed or not) at MAX_SOURCES pushes video.test out and marks it stale.
    assert out["unassessed.test"]["assessed"] is False
    assert all(not out[d].get("stale") and out[d]["assessed"] for d in (FORUM, "dir.test", "video.test"))


def test_a_source_that_is_no_longer_cited_loses_its_action_and_cited_urls():
    d = diagnosis()
    existing = [a for a in d["actions"] if a.get("source_domain")]
    only_read = [{**a, "cited_urls": [u for u in a["cited_urls"] if "dir.test" not in u]} for a in ANSWERS] + [ans("Q1", "chatgpt", [], ["https://dir.test/best"])]
    srcs = partners.rebuild_sources(BRIEF, only_read, SOURCES)
    row = next(s for s in srcs if s["domain"] == "dir.test")
    # Mutation: dropping the citations > 0 pick filter keeps an action titled "cited 0x".
    assert row["citations"] == 0 and row["retrieved"] == 1 and row["cited_urls"] == [] and row["threads"][0]["url"] == "https://dir.test/best"
    placed = partners.plan_offsite(acts(3), existing, srcs, BRIEF, only_read, GAPS, {})
    by = {a.get("source_domain"): a for a in placed}
    assert by["dir.test"].get("stale") is True and by[FORUM].get("stale") is None


def fix_stubs(monkeypatch):
    monkeypatch.setattr(pipeline, "build_facts", lambda *a, **k: None)
    monkeypatch.setattr(pipeline, "load_facts", lambda run_id: {"facts": [], "source_urls": [], "site_settings": {}})
    for fn in ("write_page", "humanize_draft", "check_and_repair", "open_questions"):
        monkeypatch.setattr(pipeline, fn, boom)


def test_full_fix_run_keeps_the_old_drafts_of_stale_actions(tmp_path, monkeypatch):
    d = diagnosis()
    d["actions"] = [a for a in d["actions"] if a.get("channel") in ("community", "video")]
    stale = next(a for a in d["actions"] if a["channel"] == "community")
    stale["stale"] = True
    rd = write_run(tmp_path, monkeypatch, d)
    old = {"action_id": stale["id"], "status": "ready", "claims": [], "approval": {"state": "approved", "by": "me", "at": "t"}, "cost_usd": 0.1, "removed_claims": []}
    (rd / "fixes.json").write_text(json.dumps({"drafts": [old]}))
    fix_stubs(monkeypatch)
    out = pipeline.run_fix("run1", base="https://acme-garage.test")  # full run, no --only
    # Mutation: dropping the stale carry-over leaves only the video draft in fixes.json.
    kept = next((x for x in out["drafts"] if x["action_id"] == stale["id"]), {})
    assert kept.get("stale") is True and kept["approval"]["state"] == "approved" and kept["status"] == "ready"
    assert len(out["drafts"]) == 2


def test_human_channel_block_is_traced_as_human_channel_and_recheck_keeps_it_blocked(tmp_path, monkeypatch):
    d = diagnosis()
    rd = write_run(tmp_path, monkeypatch, d)
    only = [a["id"] for a in d["actions"] if a.get("channel") in ("community", "video")]
    fix_stubs(monkeypatch)
    pipeline.run_fix("run1", only=only, base="https://acme-garage.test")
    tr = [json.loads(l) for l in (rd / "trace.jsonl").read_text().splitlines()]
    gates = [t["decision"] for t in tr if t["step"] == "gate"]
    # Mutation: tracing the placeholder as the draft status ("blocked") makes the reliability rule count it as a failure.
    assert gates == ["human_channel"] * 2
    from oxanswer.fix import recheck
    monkeypatch.setattr(recheck, "load_facts", boom)  # a recheck of a placeholder must not even load facts
    r = recheck.recheck("run1", only[0])
    # Mutation: removing the early return in recheck reaches load_facts (boom) instead.
    assert r["status"] == "blocked" and r["blocked_reason"] == pipeline.HUMAN_CHANNEL_REASON


def test_unassessed_rows_have_their_own_cap(monkeypatch):
    monkeypatch.setattr(partners, "MAX_SOURCES", 3)
    answers = ANSWERS + [ans("Q1", "chatgpt", [f"https://un{i}.test/p"]) for i in range(8)]
    out = partners.rebuild_sources(BRIEF, answers, SOURCES)
    # Mutation: removing the per-kind cap lists every unassessed domain (211 rows on a real run).
    assert sum(1 for s in out if s["assessed"] is False) == 3
