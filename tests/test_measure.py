import json
from pathlib import Path
from types import SimpleNamespace

import pytest

from oxanswer.measure import engines as eng
from oxanswer.measure.brief import import_baseline, parse_questions
from oxanswer.measure.parse import competitor_key, extract_brands, locate_target
from oxanswer.measure.stats import aggregate, cluster_bootstrap, wilson

FIX = Path(__file__).parent / "fixtures"
BIZ = {"name": "Acme Garage", "aliases": ["Acme", "Acme", "AcMe"], "domain": "acme-garage.test"}


def fixture(name):
    return json.loads((FIX / f"{name}.json").read_text())


# --- Wilson / bootstrap -------------------------------------------------------------------------
def test_wilson_known_values():
    lo, hi = wilson(15, 15)
    assert (round(lo, 3), hi) == (0.796, 1.0)
    lo, hi = wilson(0, 10)
    assert lo == 0.0 and round(hi, 3) == 0.278
    lo, hi = wilson(5, 10)
    assert round(lo, 3) == 0.237 and round(hi, 3) == 0.763
    assert wilson(0, 0) == (0.0, 0.0)


def test_bootstrap_is_wider_than_wilson_when_questions_differ():
    groups = [(3, 3)] * 5 + [(0, 3)] * 5  # each question is all-or-nothing: answers are not independent
    lo, hi = cluster_bootstrap(groups)
    wlo, whi = wilson(15, 30)
    assert hi - lo > whi - wlo
    assert cluster_bootstrap([(2, 2)] * 4) == (1.0, 1.0)
    assert cluster_bootstrap([]) == (0.0, 0.0)


# --- normalize (real DataForSEO responses) -------------------------------------------------------
def test_normalize_gemini_uses_direct_url_not_redirect():
    n = eng.normalize(fixture("gemini"))
    assert n["ok"] and n["model"] == "gemini-3.6-flash" and "mobile Volvo coding" in n["text"]
    assert "https://www.riverside-coding.test/" in n["cited_urls"]
    assert not any("vertexaisearch" in u for u in n["cited_urls"])


def test_normalize_perplexity_cites_and_strips_tracking():
    n = eng.normalize(fixture("perplexity"))
    assert "https://acme-garage.test/" in n["cited_urls"]
    assert eng.clean_url("https://x.com/a?utm_source=openai&q=1") == "https://x.com/a?q=1"
    assert eng.domain_of("https://www.riverside-coding.test/x") == "riverside-coding.test"


def test_normalize_failed_task():
    n = eng.normalize({"cost": 0.0, "tasks": [{"status_code": 40501, "status_message": "Invalid Field", "result": None}]})
    assert not n["ok"] and "40501" in n["error"]


# --- target matching -----------------------------------------------------------------------------
@pytest.mark.parametrize("brands,text,expected", [
    ([{"name": "Northgate Euro Garage", "domain": None}, {"name": "Acme Garage", "domain": None}], "", (True, 2)),
    ([{"name": "Acme", "domain": None}], "", (True, 1)),
    ([{"name": "Some Shop", "domain": "www.acme-garage.test"}], "", (True, 1)),
    ([{"name": "Riverside Coding Co", "domain": "riverside-coding.test"}], "try Ac Me in Rivertown", (True, None)),  # extractor miss, text backstop
    ([{"name": "Riverside Coding Co", "domain": "riverside-coding.test"}], "try Northgate", (False, None)),
])
def test_locate_target(brands, text, expected):
    assert locate_target(brands, text, BIZ) == expected


def test_competitor_key_is_the_canonical_name():
    assert competitor_key({"name": "Northgate Euro-Garage", "domain": None}) == "northgateeurogarage"
    spellings = ["Stage, Lights & Sound", "Stage Lights and Sound", "Stage Lights & Sound (SLS)", "STAGE LIGHTS AND SOUND"]
    assert len({competitor_key({"name": n}) for n in spellings}) == 1


# --- parser cache (no network) -------------------------------------------------------------------
class FakeAnthropic:
    def __init__(self):
        self.calls = 0
        self.messages = self

    def create(self, **kw):
        self.calls += 1
        return SimpleNamespace(content=[SimpleNamespace(type="thinking"), SimpleNamespace(type="text", text='{"businesses":[{"name":"A","domain":null}]}')],
                               usage=SimpleNamespace(input_tokens=10, output_tokens=5))


def test_extract_brands_is_cached(tmp_path, monkeypatch):
    monkeypatch.setenv("OXANSWER_PROVIDER", "anthropic")  # exercises the injected Anthropic client path
    c = FakeAnthropic()
    a = extract_brands("answer text", "q?", tmp_path, c)
    b = extract_brands("answer text", "q?", tmp_path, c)
    assert a["brands"] == [{"name": "A", "domain": None}] and not a["cached"] and b["cached"] and c.calls == 1


# --- raw response cache + ledger -----------------------------------------------------------------
class FakeHttp:
    def __init__(self, raw):
        self.raw, self.bodies = raw, []

    def post(self, url, json):
        self.bodies.append(json[0])
        return SimpleNamespace(raise_for_status=lambda: None, json=lambda: self.raw)


@pytest.fixture
def ledger(tmp_path, monkeypatch):
    monkeypatch.setenv("OXANSWER_RUNS", str(tmp_path))
    return eng.Ledger("r1", run_cap=1.0, daily_cap=1.0)


def test_cache_hit_costs_nothing_and_runs_are_distinct(tmp_path, ledger):
    http = FakeHttp({**fixture("perplexity"), "cost": 0.4})
    raw_dir = tmp_path / "raw"
    _, cached, k1 = eng.fetch("perplexity", "sonar", "q", 1, raw_dir, ledger, http)
    _, cached2, k1b = eng.fetch("perplexity", "sonar", "q", 1, raw_dir, ledger, http)
    _, cached3, k2 = eng.fetch("perplexity", "sonar", "q", 2, raw_dir, ledger, http)
    assert (cached, cached2, cached3) == (False, True, False) and k1 == k1b and k1 != k2
    assert len(http.bodies) == 2  # run 1 once, run 2 once: no call for the cache hit
    spent = [json.loads(x)["cost_usd"] for x in (tmp_path / "spend-ledger.jsonl").read_text().splitlines()]
    assert spent == [0.4, 0.4]


def test_key_depends_on_engine_model_prompt_location_run():
    base = eng.request_body("chatgpt", "m", "q", 1)
    keys = {eng.cache_key("chatgpt", base),
            eng.cache_key("claude", base),
            eng.cache_key("chatgpt", eng.request_body("chatgpt", "m2", "q", 1)),
            eng.cache_key("chatgpt", eng.request_body("chatgpt", "m", "q2", 1)),
            eng.cache_key("chatgpt", eng.request_body("chatgpt", "m", "q", 2)),
            eng.cache_key("chatgpt", eng.request_body("chatgpt", "m", "q", 1, {"country_iso_code": "US", "city": "Springfield"}))}
    assert len(keys) == 6
    # gemini rejects location fields, so they must not be sent
    assert "web_search_city" not in eng.request_body("gemini", "m", "q", 1, {"country_iso_code": "US", "city": "Springfield"})


def test_daily_cap_blocks_paid_calls(tmp_path, monkeypatch):
    monkeypatch.setenv("OXANSWER_RUNS", str(tmp_path))
    ledger = eng.Ledger("r1", run_cap=10, daily_cap=0.15)
    http = FakeHttp({**fixture("perplexity"), "cost": 0.1})
    eng.fetch("perplexity", "sonar", "q", 1, tmp_path / "raw", ledger, http)
    with pytest.raises(eng.BudgetExceeded):
        eng.fetch("perplexity", "sonar", "q", 2, tmp_path / "raw", ledger, http)
    assert len(http.bodies) == 1


# --- aggregation ---------------------------------------------------------------------------------
def test_aggregate_rates_competitors_domains():
    def row(q, e, named, brands, cited):
        return {"query_id": q, "engine": e, "target_named": named, "cited_urls": cited,
                "brand_objects": [{"name": b, "domain": None} for b in brands]}
    answers = [row("Q1", "chatgpt", True, ["Acme Garage", "Rival"], ["https://acme-garage.test/"]),
               row("Q1", "claude", False, ["Rival"], ["https://rival.com/a"]),
               row("Q2", "chatgpt", False, ["Other"], [])]
    brief = {"business": BIZ, "runs_per_query": 1, "queries": [{"id": "Q1", "text": "a"}, {"id": "Q2", "text": "b"}]}
    v = aggregate(answers, brief, 0.1, {"chatgpt": "m"})
    assert v["overall"]["named"] == 1 and v["overall"]["total"] == 3
    assert v["per_engine"]["chatgpt"]["named"] == 1 and v["per_engine"]["chatgpt"]["cited_pages"] == 1
    assert v["competitors"][0]["name"] == "Rival" and round(v["competitors"][0]["rate"], 3) == 0.667
    assert v["per_query"][0]["top_competitors"][0] == {"name": "Rival", "rate": 1.0}
    assert {"domain": "rival.com", "count": 1} in v["cited_domains"]


def test_aggregate_merges_spellings_and_shared_domains_into_one_competitor():
    def row(q, e, brands):
        return {"query_id": q, "engine": e, "target_named": False, "cited_urls": [],
                "brand_objects": [{"name": n, "domain": d} for n, d in brands]}
    answers = [row("Q1", "chatgpt", [("Stage, Lights & Sound", None)]),
               row("Q1", "claude", [("Stage Lights and Sound", None)]),
               row("Q2", "gemini", [("Stage Lights and Sound Rentals", "stagelightsandsound.com"),
                                    ("Stage Lights and Sound", "www.stagelightsandsound.com")]),
               row("Q2", "chatgpt", [("Stage Lights and Sound", None)])]
    brief = {"business": BIZ, "runs_per_query": 2, "queries": [{"id": "Q1", "text": "a"}, {"id": "Q2", "text": "b"}]}
    v = aggregate(answers, brief, 0.0, {})
    assert len(v["competitors"]) == 1  # one business, however it is spelled or domain-linked
    c = v["competitors"][0]
    assert c["name"] == "Stage Lights and Sound" and c["rate"] == 1.0  # most frequent spelling, once per answer
    assert v["per_query"][0]["top_competitors"] == [{"name": "Stage Lights and Sound", "rate": 1.0}]


# --- brief / baseline ----------------------------------------------------------------------------
def test_parse_questions_groups_and_baseline(tmp_path):
    qf = tmp_path / "q.txt"
    qf.write_text("# c\nA01\tWho codes?\t/x\nB01\tWon't start\t/y\n")
    qs = parse_questions(qf)
    assert [q["intent"] for q in qs] == ["vendor", "symptom"] and parse_questions(qf, "A")[0]["id"] == "A01"
    tsv = tmp_path / "b.tsv"
    tsv.write_text("date\tengine\tid\tacme_named\tacme_rank\tacme_cited\tothers_named\tsources\tnote\n"
                   "d\te\tA01\tY\t1/5\tY\tX; Y\ts\tn\nd\te\tB01\tN\t-\tN\t-\t-\tn\nd\te\tA01-rerun\tY\t1/6\tY\tZ\ts\tn\n")
    b = import_baseline(tsv, qs, "2026-11-24")
    assert b["protocol"] == "manual app" and b["by_group"]["A"]["named"] == 1 and b["by_group"]["B"]["total"] == 1
    assert b["per_query"][0]["rank"] == 1 and len(b["extras"]) == 1


def test_normalize_gemini_redirect_without_direct_url_uses_title_domain():
    raw = {"cost": 0, "tasks": [{"status_code": 20000, "result": [{"model_name": "g", "items": [{"type": "message", "sections": [
        {"text": "x", "annotations": [
            {"title": "example.com", "url": "https://vertexaisearch.cloud.google.com/grounding-api-redirect/AAA"},
            {"title": "A page title", "url": "https://vertexaisearch.cloud.google.com/grounding-api-redirect/BBB"}]}]}]}]}]}
    assert eng.normalize(raw)["cited_urls"] == ["https://example.com/"]


# --- the company's own question list (panel Queries page) -----------------------------------------
def _new_brief(runs, slug, *extra):
    """Run `new-brief` for x.com under its own slug (run ids are per minute) and return the brief's queries."""
    import io
    from contextlib import redirect_stdout
    from oxanswer.measure import brief_cli
    qf = runs.parent / "q.tsv"
    qf.write_text("A01\tfrom the file\nB01\tsymptom from the file\n")
    buf = io.StringIO()
    with redirect_stdout(buf):
        assert brief_cli.main(["--domain", "x.com", "--name", "X", "--city", "Springfield", "--questions", str(qf), "--slug", slug, *extra]) == 0
    return json.loads((runs / buf.getvalue().strip() / "brief.json").read_text())["queries"]


def test_new_brief_measures_added_question(tmp_path, monkeypatch):
    runs = tmp_path / "runs"
    monkeypatch.setenv("OXANSWER_RUNS", str(runs))
    # no company list: the questions file is the source
    assert [q["text"] for q in _new_brief(runs, "a")] == ["from the file", "symptom from the file"]

    # a company list exists: it is the one source, so the added question is measured
    co = runs / "companies" / "x.com"
    co.mkdir(parents=True)
    (co / "queries.json").write_text(json.dumps({"queries": [
        {"id": "A01", "text": "from the list", "intent": "vendor", "target_page": "/p"},
        {"id": "B01", "text": "symptom from the list", "intent": "symptom"},
        {"id": "A02", "text": "added by hand", "intent": "vendor", "added_by": "Ada", "added_at": "2026-12-04T10:00:00Z"}]}))
    qs = _new_brief(runs, "b")
    assert [q["id"] for q in qs] == ["A01", "B01", "A02"]
    assert qs[2] == {"id": "A02", "text": "added by hand", "intent": "vendor"} and qs[0]["target_page"] == "/p"
    # --groups still filters the list
    assert [q["id"] for q in _new_brief(runs, "c", "--groups", "B")] == ["B01"]
