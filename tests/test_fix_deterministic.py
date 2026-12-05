"""Deterministic layers of the FIX stage (no LLM): owner rules, entity matching, sentence dropping, approval gate."""
import json

import pytest

from oxanswer.fix.factcheck import deterministic, drop_units, units
from oxanswer.diagnose.run import _rules as diagnose_rules
from oxanswer.fix.rules import ruleset_for
from oxanswer.fix.writer import ai_tells

OX = ruleset_for({"business": {"domain": "oxdrum.com"}})
SCOPE = {"terms": [r"tun(?:e|es|ed|ing)", r"emissions?", r"brakes?\b", r"dyno\w*"], "allow": [r"no brake work"],
         "label": "out of the stated scope"}
# a company record as the owner would write it: runs/companies/<domain>/company.json, block `rules`
RECORD = {"rules": {"scope": SCOPE, "writer_notes": "Voice: first person singular.", "schema_type": "AutoRepair", "no_em_dash": True,
                    "content_rules": ["No tuning pages."]}}


@pytest.fixture
def acme(tmp_path, monkeypatch):
    """A runs dir holding the record of acme-garage.test; every rule below is read from it by the brief's domain."""
    co = tmp_path / "runs" / "companies" / "acme-garage.test"
    co.mkdir(parents=True)
    (co / "company.json").write_text(json.dumps(RECORD))
    monkeypatch.setenv("OXANSWER_RUNS", str(tmp_path / "runs"))
    return {"business": {"domain": "acme-garage.test"}}  # the brief carries no rules


@pytest.mark.parametrize("text", [
    "OxDrum has produced 200 festivals.", "We use our own L-Acoustics rig.", "See our portfolio of recent events.",
    "Our white-label partner builds it.", "We guarantee load-in the day before for every event.",
    "Call [PHONE — owner].", "The minimum fee is $2,500.", "Insurance will be active at launch.",
])
def test_oxdrum_rules_flag_lies(text):
    assert OX.hits(text, "")


@pytest.mark.parametrize("text", [
    "We bring the sound, lighting, stage and generators.", "Event insurance is active. We issue a COI for each venue.",
    "We plan load-in the day before opening, as standard.", "Our fee is 15% of the total event budget.",
])
def test_oxdrum_rules_pass_owner_wording(text):
    assert not OX.hits(text, "")


def test_client_scope_blocks_tuning_action(acme):
    ks = ruleset_for(acme)
    assert ks.block_reason("Volvo ECU unlock for tuning", "")
    assert not ks.block_reason("Volvo battery registration in the Springfield area", "")


def test_rules_come_from_the_company_record_by_domain(acme):
    ks = ruleset_for(acme)
    assert ks.hits("We tune the dyno for lower emissions.")[0].endswith("(out of the stated scope)")
    assert not ks.hits("The site says there is no brake work here.")      # the allow pattern is removed before matching
    assert ks.hits("Brake jobs on Saturday.")
    assert ks.writer_notes == "Voice: first person singular." and ks.schema_type == "AutoRepair" and ks.no_em_dash
    # a brand-new brief for the same domain gets the guard from the record, with no scope in the brief itself
    assert ruleset_for({"business": {"domain": "https://www.Acme-Garage.test/x", "name": "New"}}).scope is not None
    assert ruleset_for({}, "https://acme-garage.test").scope is not None   # no brief domain: the site being fixed
    assert diagnose_rules(acme) == ["No tuning pages."]


def test_no_record_means_generic_rules(acme):
    # a domain without a record: no guard (the old default silently applied one client's rules to every business)
    for brief in ({"business": {"domain": "other-shop.test"}}, {}):
        none = ruleset_for(brief)
        assert none.name == "generic" and none.scope is None and not none.block_reason("tuning, emissions and brakes")
        assert none.schema_type == "LocalBusiness" and not none.no_em_dash
    assert diagnose_rules({"business": {"domain": "other-shop.test"}}) == []


def test_ai_tells_em_dash_threshold_follows_the_record(acme):
    text = "One — two."
    assert "em dash" in ai_tells(text, ruleset_for(acme).no_em_dash)
    assert not ai_tells(text, ruleset_for({"business": {"domain": "other-shop.test"}}).no_em_dash)


def test_new_brief_reports_the_record_it_found(acme, tmp_path, capsys):
    from oxanswer.measure.brief_cli import _record_note
    assert "acme-garage.test/company.json" in _record_note("acme-garage.test") and "scope" in _record_note("acme-garage.test")
    assert "none" in _record_note("other-shop.test") and "generic" in _record_note("other-shop.test")


def test_deterministic_numbers_must_match_exactly():
    ev = ["ECU unlock: Standard $300 (mobile $400)", "Hours: Monday - Saturday, 8 am - 8 pm"]
    assert not deterministic("The unlock is $300.", ev)
    assert deterministic("The unlock is $350.", ev)
    assert deterministic("Open until 10 pm.", ev)
    assert not deterministic("Open 8 am to 8 pm.", ev)


def test_count_ignores_qualifier_but_not_the_number():
    # fact says "9 reviews"; a claim that says "9 Google reviews" is the same count (eval seed: a true sentence was falsely rejected)
    fact = ["Google rating 5 out of 5 from 9 reviews (as of 2026-11-12)."]
    assert deterministic("Acme has 9 Google reviews.", fact) == []
    assert deterministic("Acme has 19 Google reviews.", fact)
    assert deterministic("Acme has 250 five-star Google reviews.", fact)


def test_drop_units_removes_sentence_and_empty_heading():
    md = "# T\n\nIntro stays.\n\n## Q\n\nBad claim here.\n\n## Keep\n\nGood sentence.\n"
    bad = [u for u in units(md) if u["text"] == "Bad claim here."]
    out = drop_units(md, bad)
    assert "Bad claim" not in out and "## Q" not in out and "Good sentence." in out and "# T" in out


def test_approval_gate(tmp_path, monkeypatch):
    monkeypatch.setenv("OXANSWER_RUNS", str(tmp_path))
    from oxanswer.fix import gate
    rd = tmp_path / "r1"
    (rd / "drafts").mkdir(parents=True)
    import hashlib
    text = "# x\n"
    (rd / "drafts" / "a.md").write_text(text)
    h = hashlib.sha256(text.encode()).hexdigest()
    base = {"action_id": "a", "path": "drafts/a.md", "sha256": h, "unverified_count": 0, "approval": {"state": "pending", "by": None, "at": None}}
    fx = {"drafts": [dict(base, status="ready"), dict(base, action_id="b", status="needs_facts", path="drafts/a.md")]}
    (rd / "fixes.json").write_text(json.dumps(fx))
    with pytest.raises(SystemExit):
        gate.decide("r1", "b", "approved", "x")          # needs_facts cannot be approved
    d = gate.decide("r1", "a", "approved", "anatoly")
    assert d["approval"]["state"] == "approved" and d["approval"]["by"] == "anatoly" and d["approval"]["at"]
    (rd / "drafts" / "a.md").write_text("# changed\n")    # edited after the check
    with pytest.raises(SystemExit):
        gate.decide("r1", "a", "approved", "anatoly")
