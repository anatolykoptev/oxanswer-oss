"""Preflight rows and the publish gate, against a local mock CMS (tests/fixtures/mock_cms.py). Never a real site."""
import hashlib
import json
import sys
import time
from pathlib import Path

import pytest

sys.path.insert(0, str(Path(__file__).parent / "fixtures"))
from mock_cms import MockCMS  # noqa: E402

from oxanswer.fix import apply as apply_mod, preflight as pf, publish as pub  # noqa: E402
from oxanswer.fix.factcheck import units  # noqa: E402

RUN = "20261204-0000-mock"
ACT = "act-06"

DRAFT = """# Battery registration

I register new batteries on Volvo and Polestar cars. It is quick.

## How do I book?

Call me, or use the [contact page](BASE/contact). See also [the repair page](BASE/services/lighting-module-repair).
"""


@pytest.fixture()
def cms():
    m = MockCMS().start()
    yield m
    m.stop()


@pytest.fixture()
def env(tmp_path, monkeypatch, cms):
    """A run folder with one approved draft aimed at the mock, and the Keychain read stubbed (never a real token)."""
    monkeypatch.setenv("OXANSWER_RUNS", str(tmp_path))
    for mod in (apply_mod, pf, pub):
        monkeypatch.setattr(mod, "_token", lambda host: "mock-token")
    rd = tmp_path / RUN
    (rd / "drafts").mkdir(parents=True)
    md = DRAFT.replace("BASE", cms.base_url)
    (rd / "drafts" / f"{ACT}.md").write_text(md)
    (rd / "facts.json").write_text(json.dumps({"base_url": cms.base_url}))
    claims = [{"text": u["plain"], "sentence_idx": u["idx"], "verified": True, "fact_id": "f1", "source_url": cms.base_url,
               "provenance": {"source_kind": "live_page", "url": cms.base_url, "quote": "q"}} for u in units(md)]
    d = {"action_id": ACT, "kind": "extend", "path": f"drafts/{ACT}.md", "title": "Battery registration", "status": "ready", "claims": claims,
         "unverified_count": 0, "sha256": hashlib.sha256(md.encode()).hexdigest(), "target_page_url": cms.base_url + "/services/battery-registration",
         "approval": {"state": "approved", "by": "Anna Reviewer", "at": "2026-12-04T10:00:00+00:00"}}
    (rd / "fixes.json").write_text(json.dumps({"drafts": [d]}))
    apply_mod.apply(RUN, ACT)
    return rd


def fix_meta(cms, **kw):
    d = cms.drafts[("services", 15)]
    d["meta"].update(kw)


def rows(out):
    return {r["id"]: r for r in out["rows"]}


def fake_gate(rd, by="Anna Reviewer", digest="x", actions=(ACT,), state="completed"):
    store = rd / "flow" / "store"
    store.mkdir(parents=True, exist_ok=True)
    (store / "oxflow-test.json").write_text(json.dumps({"steps": [
        {"id": "publish_approve", "kind": "approval", "state": state, "result": {"actions": list(actions), "by": by, "digest": digest}}]}))


# ---------------------------------------------------------------- rows

def test_apply_made_a_cms_draft(env, cms):
    assert json.loads((env / "fixes.json").read_text())["drafts"][0]["apply"]["status"] == "drafted"
    assert [c["tool"] for c in cms.calls if c["tool"].startswith("update")] == ["updateServices"]
    assert not any(c["tool"] == "publishDraft" and not c["args"].get("dryRun") for c in cms.calls)


def test_one_red_row_then_green(env, cms):
    out = pf.preflight(RUN, ACT)
    r = rows(out)
    assert not out["all_green"] and out["red"] == ["meta description"]
    assert r["meta_description"]["word"] == "Missing" and "empty" in r["meta_description"]["reason"]
    assert all(v["ok"] for k, v in r.items() if k != "meta_description"), {k: v["reason"] for k, v in r.items() if not v["ok"]}
    fix_meta(cms, description="Battery registration for Volvo and Polestar cars, 2010 and newer. Mobile service, we come to your car in the Springfield area.")
    out = pf.preflight(RUN, ACT)
    assert out["all_green"] and out["red"] == []
    assert set(rows(out)) == set(pf.ROWS)


@pytest.mark.parametrize("field,value,row", [
    ("title", "Too short", "meta_title"), ("title", "x" * 61, "meta_title"),
    ("description", "short", "meta_description"), ("description", "y" * 161, "meta_description"),
])
def test_length_rows_red(env, cms, field, value, row):
    fix_meta(cms, description="d" * 100)
    fix_meta(cms, **{field: value})
    r = rows(pf.preflight(RUN, ACT))[row]
    assert not r["ok"] and "characters" in r["reason"]


def test_slug_clash_and_og_image(env, cms):
    fix_meta(cms, description="d" * 100)
    cms.docs["services"][16]["slug"] = "battery-registration"
    cms.og_rows["services"] = []
    r = rows(pf.preflight(RUN, ACT))
    assert not r["slug"]["ok"] and "document 16" in r["slug"]["reason"]
    assert not r["og_image"]["ok"] and "og_audit" in r["og_image"]["reason"]
    fix_meta(cms, image=7)
    assert rows(pf.preflight(RUN, ACT))["og_image"]["ok"]


def test_cms_text_edited_after_factcheck_is_red(env, cms):
    fix_meta(cms, description="d" * 100)
    cms.drafts[("services", 15)]["contentMarkdown"] += "\nWe also fix every Tesla in under two hours, guaranteed.\n"
    r = rows(pf.preflight(RUN, ACT))["claims"]
    assert not r["ok"] and "never saw" in r["reason"]


def test_missing_credential_is_red_not_green(env, monkeypatch):
    monkeypatch.setattr(pf, "_token", lambda host: None)
    out = pf.preflight(RUN, ACT)
    assert not out["all_green"]
    assert all(r["word"] == "Could not check" and r["reason"].startswith("could not check") for r in out["rows"] if r["id"] in ("title", "meta_description", "og_image"))


def test_hung_check_times_out_red():
    v, err = pf.guarded(lambda: time.sleep(5), 0.2)
    assert v is None and err.startswith("could not check: timed out")
    v, err = pf.guarded(lambda: 1 / 0)
    assert err.startswith("could not check") and "ZeroDivisionError" in err


def test_links_probe_the_live_site(env, cms):
    ok = pf.check_links(cms.base_url, f"[a]({cms.base_url}/contact) [b](/services/lighting-module-repair) [x](https://elsewhere.example/p)")
    assert ok["ok"]
    bad = pf.check_links(cms.base_url, "[a](/nope) [b](/contact)")
    assert not bad["ok"] and "/nope" in bad["reason"] and "404" in bad["reason"]


@pytest.mark.parametrize("text", ["Call us TODO", "Lorem ipsum dolor", "Price [PRICE]", "Hi {{ name }}", "TBD later"])
def test_placeholders_red(text):
    assert not pf.check_placeholders({"body": text})["ok"]


def test_placeholders_ok_for_links_and_json():
    assert pf.check_placeholders({"body": "See [the page](/x).\n\n```json\n[1, 2]\n```"})["ok"]


@pytest.mark.parametrize("text", ["See /" + "Users/anna/plans/x.md", "at ~/src/oxanswer", "file:///tmp/a", "/Volumes/Colibri/work"])
def test_paths_red(text):
    assert not pf.check_paths({"body": text})["ok"]


def test_paths_ok_for_site_paths():
    assert pf.check_paths({"body": "[x](/services/battery) and https://a.com/Users/x"})["ok"]


def test_jsonld():
    good = '```json\n{"@context":"https://schema.org","@type":"FAQPage"}\n```'
    assert pf.check_jsonld(good)["ok"]
    assert pf.check_jsonld("no schema here")["ok"]
    assert not pf.check_jsonld('```json\n{"@context":"https://schema.org","@type":\n```')["ok"]
    assert not pf.check_jsonld('```json\n{"@context":"https://schema.org"}\n```')["ok"]


def test_body_needs_exactly_one_h1():
    assert pf.check_body("Title", "Text only.")["ok"]
    assert not pf.check_body("Title", "# Second H1\n\ntext")["ok"]
    assert not pf.check_body("", "text")["ok"]
    assert not pf.check_body("Title", "  ")["ok"]


# ---------------------------------------------------------------- dry run and publish

def green(cms):
    fix_meta(cms, description="Battery registration for Volvo and Polestar cars, 2010 and newer. Mobile service, we come to your car in the Springfield area.")


def test_dry_run_refused_while_red(env, cms):
    before = len(cms.calls)
    r = pub.dry_run(RUN, ACT, "own-experience")
    assert r["status"] == "dry_run_refused" and r["reason"] == "Fix the red fields first: meta description"
    assert not any(c["tool"] == "publishDraft" for c in cms.calls[before:])


def test_dry_run_shows_diff_and_digest_without_publishing(env, cms):
    green(cms)
    r = pub.dry_run(RUN, ACT, "own-experience")
    assert r["status"] == "dry_run_ok" and r["digest"], (r.get("reason"), r.get("diff"))
    diff = json.loads(r["diff"])
    assert {c["field"] for c in diff["changes"]} >= {"contentMarkdown", "meta"}
    assert cms.docs["services"][15]["_status"] == "published" and ("services", 15) in cms.drafts


def test_publish_refused_without_the_gates_approval(env, cms):
    """RED when publish() skips the gate check: this is the call-site guard, not the CMS."""
    green(cms)
    r = pub.dry_run(RUN, ACT, "own-experience")
    with pytest.raises(pub.Refused, match="publish_approve gate was not approved"):
        pub.publish(RUN, ACT, "Anna Reviewer", r["digest"], "own-experience")
    fake_gate(env, state="pending")
    with pytest.raises(pub.Refused, match="gate was not approved"):
        pub.publish(RUN, ACT, "Anna Reviewer", r["digest"], "own-experience")
    fake_gate(env, by="Someone Else", digest=r["digest"])
    with pytest.raises(pub.Refused):
        pub.publish(RUN, ACT, "Anna Reviewer", r["digest"], "own-experience")
    assert not [c for c in cms.calls if c["tool"] == "publishDraft" and not c["args"].get("dryRun")]


def test_publish_after_gate_sends_the_digest(env, cms):
    green(cms)
    r = pub.dry_run(RUN, ACT, "own-experience", "")
    fake_gate(env, digest=r["digest"])
    out = pub.publish(RUN, ACT, "Anna Reviewer", r["digest"], "own-experience")
    assert out["status"] == "published" and out["published_by"] == "Anna Reviewer"
    last = [c for c in cms.calls if c["tool"] == "publishDraft"][-1]["args"]
    assert last == {"collection": "services", "id": 15, "digest": r["digest"]}  # services take no `verification`
    assert cms.docs["services"][15]["_status"] == "published" and not cms.drafts
    d = json.loads((env / "fixes.json").read_text())["drafts"][0]
    assert d["apply"]["published"] is True and d["publish"]["by"] == "Anna Reviewer" and d["publish"]["basis"] == "own-experience"
    with pytest.raises(SystemExit, match="no unpublished CMS draft"):
        pub.publish(RUN, ACT, "Anna Reviewer", r["digest"], "own-experience")


@pytest.mark.parametrize("by", ["", "  ", "$steps.publish_approve.by", "-x"])
def test_publish_needs_a_name(env, by):
    with pytest.raises(pub.Refused, match="named reviewer"):
        pub.publish(RUN, ACT, by, "d" * 20, "own-experience")


def test_publish_refuses_a_stale_digest(env, cms):
    green(cms)
    r = pub.dry_run(RUN, ACT, "own-experience")
    fake_gate(env, digest="0" * 64)
    with pytest.raises(pub.Refused, match="digest"):
        pub.publish(RUN, ACT, "Anna Reviewer", "0" * 64, "own-experience")
    assert r["digest"]


def test_preflight_red_again_blocks_publish(env, cms):
    green(cms)
    r = pub.dry_run(RUN, ACT, "own-experience")
    fake_gate(env, digest=r["digest"])
    fix_meta(cms, description="")  # someone edits it away after the gate
    with pytest.raises(pub.Refused, match="preflight is red again"):
        pub.publish(RUN, ACT, "Anna Reviewer", r["digest"], "own-experience")


def test_cms_validation_failure_is_reported_not_published(env, cms):
    green(cms)
    r = pub.dry_run(RUN, ACT, "own-experience")
    fake_gate(env, digest=r["digest"])
    cms.reject_publish = "meta.description: duplicates another page"
    out = pub.publish(RUN, ACT, "Anna Reviewer", r["digest"], "own-experience")
    assert out["status"] == "publish_failed" and not out["published"]
    assert "refused the publish" in out["reason"] and "duplicates" in out["answer"]
    assert json.loads((env / "fixes.json").read_text())["drafts"][0]["apply"].get("published") is not True


def test_provenance_summary():
    s, basis = pub.provenance_summary({"claims": [
        {"verified": True, "provenance": {"source_kind": "live_page"}}, {"verified": True, "provenance": {"source_kind": "live_page"}},
        {"verified": True, "provenance": {"source_kind": "expert_interview"}}, {"verified": False}]})
    assert s == "3 verified claims: 2 from the live site, 1 from the expert interview" and basis == "own-experience"


def test_a_second_apply_does_not_overwrite_the_cms_draft(env, cms):
    green(cms)
    cms.drafts[("services", 15)]["meta"]["description"] = "edited in the admin " + "x" * 60
    writes = lambda: len([c for c in cms.calls if c["tool"] == "updateServices"])
    n = writes()
    # the first apply happened with a validation-free dry run, so it is "drafted"; a repeat must not write again
    out = apply_mod.apply(RUN, ACT)
    assert out["status"] == "drafted" and writes() == n


# ---------------------------------------------------------------- real CMS writes are off unless the process says on

class _Boom:
    sent: list = []

    def __init__(self, url, token, timeout=60):
        _Boom.sent.append(url)
        raise AssertionError("a real CMS must not be contacted")


def _real_site_run(tmp_path, monkeypatch, base):
    monkeypatch.setenv("OXANSWER_RUNS", str(tmp_path))
    monkeypatch.setattr(apply_mod, "_token", lambda host: "real-token-stub")
    monkeypatch.setattr(apply_mod, "resolve_target", lambda b, u: {"collection": "services", "id": 15, "slug": "battery-registration"})
    monkeypatch.setattr(apply_mod, "MCP", _Boom)
    _Boom.sent = []
    rd = tmp_path / RUN
    (rd / "drafts").mkdir(parents=True)
    md = DRAFT.replace("BASE", base)
    (rd / "drafts" / f"{ACT}.md").write_text(md)
    (rd / "facts.json").write_text(json.dumps({"base_url": base}))
    d = {"action_id": ACT, "kind": "extend", "path": f"drafts/{ACT}.md", "title": "Battery registration", "status": "ready", "claims": [],
         "unverified_count": 0, "sha256": hashlib.sha256(md.encode()).hexdigest(), "target_page_url": base + "/services/battery-registration",
         "approval": {"state": "approved", "by": "Anna Reviewer", "at": "2026-12-04T10:00:00+00:00"}}
    (rd / "fixes.json").write_text(json.dumps({"drafts": [d]}))


def test_apply_writes_nothing_to_a_real_cms_without_the_flag(tmp_path, monkeypatch):
    monkeypatch.delenv("OXANSWER_CMS_WRITES", raising=False)
    _real_site_run(tmp_path, monkeypatch, "https://cms.example.test")
    out = apply_mod.apply(RUN, ACT)
    assert _Boom.sent == []
    assert out["status"] == "dry_run" and out["reason"] == "payload prepared; CMS writes are off on this instance"
    assert out["payload"]["tool"] == "updateServices"  # the payload is still prepared for the reviewer


def test_the_flag_opens_a_real_cms_write(tmp_path, monkeypatch):
    monkeypatch.setenv("OXANSWER_CMS_WRITES", "on")
    _real_site_run(tmp_path, monkeypatch, "https://cms.example.test")
    out = apply_mod.apply(RUN, ACT)
    assert _Boom.sent == ["https://cms.example.test/api/mcp"] and out["status"] == "failed"


# the same cases the panel's Go test reads: the Python rule and its Go mirror cannot drift apart
CMS_WRITES_CASES = json.loads((Path(__file__).parent / "fixtures" / "cms_writes_cases.json").read_text())


@pytest.mark.parametrize("c", CMS_WRITES_CASES, ids=lambda c: f"{c['url'] or 'empty'}|env={c['env'] or '-'}")
def test_cms_writes_rule_matches_the_shared_cases(monkeypatch, c):
    monkeypatch.setenv("OXANSWER_CMS_WRITES", c["env"])
    assert apply_mod.cms_writes_allowed(c["url"]) is c["expected"]
