"""The shipped company records (runs/companies/<domain>/company.json) are the one source of each company's rules."""
import json

import pytest

from oxanswer.common.run import REPO_ROOT
from oxanswer.diagnose.run import _rules as diagnose_rules
from oxanswer.fix.rules import ruleset_for

COMPANIES = REPO_ROOT / "runs" / "companies"


def _records_with(key):
    out = []
    for p in sorted(COMPANIES.glob("*/company.json")) if COMPANIES.is_dir() else []:
        block = json.loads(p.read_text()).get("rules") or {}
        if block.get(key):
            out.append(p.parent.name)
    return out


SCOPED = _records_with("scope")


@pytest.mark.skipif(not SCOPED, reason="no client record with a scope guard here (the public export ships none)")
@pytest.mark.parametrize("domain", SCOPED)
def test_real_client_record_blocks_out_of_scope_work_for_a_new_brief(domain):
    # a brief written today for this domain carries no rules at all: the guard must come from the record
    brief = {"business": {"domain": domain}}
    rs = ruleset_for(brief)
    assert rs.scope is not None and rs.name == domain
    assert rs.block_reason("ECU tune for more power", "") and rs.block_reason("emissions delete", "")
    assert rs.hits("We tune it.") and rs.schema_type == "AutoRepair"
    assert diagnose_rules(brief), "the client's content rules must reach the diagnosis"


def test_oxdrum_record_carries_its_owner_rules():
    rs = ruleset_for({"business": {"domain": "oxdrum.com"}})
    assert rs.name == "oxdrum.com" and rs.no_em_dash and rs.writer_notes
    assert rs.hits("OxDrum has produced 200 festivals.", "")
    assert len(diagnose_rules({"business": {"domain": "oxdrum.com"}})) >= 3
