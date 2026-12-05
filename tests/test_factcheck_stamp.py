from types import SimpleNamespace

from oxanswer.fix.factcheck import attach_provenance


def test_claims_get_checked_at_and_checker_and_carried_forward_keeps_them():
    idx = SimpleNamespace(facts=[{"id": "f1", "text": "Based in Rivertown.", "source_url": "https://x.com/", "kind": "page",
                                  "source_kind": "live_site"}], built_at="2026-12-04T20:00:00+00:00")
    fresh = {"text": "a", "fact_id": "f1", "verified": True, "check_note": ""}
    old = {"text": "b", "fact_id": "f1", "verified": True, "check_note": "", "checked_at": "2026-01-01T00:00:00+00:00",
           "checker": {"provider": "local", "model": "old-model"}}
    attach_provenance([fresh, old], idx, reread=False)
    assert fresh["checked_at"] and set(fresh["checker"]) == {"provider", "model"}
    assert old["checked_at"] == "2026-01-01T00:00:00+00:00" and old["checker"]["model"] == "old-model"
