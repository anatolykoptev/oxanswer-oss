"""Client-specific values live in data (the brief, seed files), never in code: selectors read from the brief."""
import json
from pathlib import Path

from oxanswer.fix import evalset
from oxanswer.fix.apply import mcp_url
from oxanswer.fix.pipeline import draft_schema
from oxanswer.fix.retrieve import Index
from oxanswer.measure.brief import import_baseline

REPO = Path(__file__).resolve().parents[1]


def _index(base):
    return Index([{"id": "site:name", "kind": "site", "text": "x", "source_url": base, "section": ""}])


def test_mcp_url_is_one_rule_for_every_site():
    assert mcp_url("https://acme-garage.test") == "https://acme-garage.test/api/mcp"
    assert mcp_url("http://127.0.0.1:8799/") == "http://127.0.0.1:8799/api/mcp"


def test_schema_type_comes_from_the_brief_and_defaults_to_local_business():
    def node(**kw):
        md = draft_schema(_index("https://acme-garage.test"), "https://acme-garage.test", {}, "LocalBusiness schema", [], **kw)["markdown"]
        return json.loads(md.split("```json\n")[1].split("```")[0])
    assert node()["@type"] == "LocalBusiness"
    assert node(schema_type="AutoRepair")["@type"] == "AutoRepair"


def test_seed_sets_load_from_files_and_the_shipped_oxdrum_set_is_valid(tmp_path):
    (tmp_path / "b.json").write_text(json.dumps({"label": "b", "ruleset": "b.test", "default_run": "r",
                                                 "drafts": {"d": [{"text": "true one", "planted": None}, {"text": "lie", "planted": "wrong_price"}]}}))
    sets = evalset.load_seed_sets(tmp_path)
    assert [s["label"] for s in sets] == ["b"] and sets[0]["drafts"]["d"] == [("true one",), ("lie", "wrong_price")]
    assert evalset.load_seed_sets(tmp_path / "missing") == []
    ox = next(s for s in evalset.load_seed_sets(REPO / "eval" / "seeds") if s["label"] == "oxdrum")
    sentences = [t for ss in ox["drafts"].values() for t in ss]
    assert any(len(t) == 2 for t in sentences) and any(len(t) == 1 for t in sentences)  # planted lies and true controls both present


def test_baseline_columns_are_matched_by_suffix_not_by_business_name(tmp_path):
    tsv = tmp_path / "b.tsv"
    tsv.write_text("date\tengine\tid\tshop_named\tshop_rank\tshop_cited\tothers_named\tsources\tnote\n"
                   "2026-11-24\tchatgpt\tA01\tYes\t2/5\tNo\tRival One; Rival Two\t-\tnote\n")
    out = import_baseline(tsv, [{"id": "A01", "text": "q"}], "2026-11-24")
    row = out["per_query"][0]
    assert row["named"] is True and row["rank"] == 2 and row["of"] == 5 and row["cited_site"] is False
    assert row["others_named"] == ["Rival One", "Rival Two"]


def test_no_ox_browser_is_called_unless_one_is_configured(monkeypatch):
    from oxanswer.common import web
    called = []
    monkeypatch.setattr(web._s, "call", lambda tool, args: called.append(tool) or "{}")
    monkeypatch.setattr(web, "WOWA_URL", "")
    assert web._wowa("read", {"url": "https://x.test/"}) is None and called == []
    monkeypatch.setattr(web, "WOWA_URL", "https://browser.example/mcp")
    assert web._wowa("read", {"url": "https://x.test/"}) == "{}" and called == ["read"]
