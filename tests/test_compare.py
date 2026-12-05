"""Re-measure verdict: before/after of two visibility.json documents. Expected verdicts are hand-checked
against the Wilson interval (named, total -> [lo, hi]) quoted in each comment, not computed by the code."""
import json
from pathlib import Path

import pytest

from oxanswer.measure import compare as cmp

Q15 = [f"A{i:02d}" for i in range(1, 16)]


def blk(named, total, boot=None):
    b = {"named": named, "total": total}
    if boot is not None:
        b["boot_ci_low"], b["boot_ci_high"] = boot
    return b


def doc(overall, engines=None, qids=Q15, per_query=None):
    return {"overall": overall, "per_engine": engines or {},
            "per_query": per_query if per_query is not None else
            [{"query_id": q, "text": q, "named": 0, "total": 8} for q in qids]}


def overall(base, later):
    return cmp.compare(base, later)["overall"]


# Uncorrelated answers: bootstrap width = Wilson width, so deff = 1 and n_eff = answers.
def test_up_when_the_later_interval_sits_above():
    # 10/120 Wilson [.046, .147]; 60/120 [.411, .589]: no overlap
    b = doc(blk(10, 120, (.04, .15)))
    a = doc(blk(60, 120, (.41, .59)))
    r = overall(b, a)
    assert r["verdict"] == "outside_noise_up"
    assert r["change"] == 0.4167


def test_down_when_the_later_interval_sits_below():
    b = doc(blk(60, 120, (.41, .59)))
    a = doc(blk(10, 120, (.04, .15)))
    assert overall(b, a)["verdict"] == "outside_noise_down"


def test_within_noise_when_intervals_overlap():
    # 43/120 [.278, .447]; 52/120 [.347, .524]: overlap
    b = doc(blk(43, 120, (.27, .45)))
    a = doc(blk(52, 120, (.35, .52)))
    assert overall(b, a)["verdict"] == "within_noise"


def test_the_brief_example_43_to_61_of_120_is_within_noise_at_plain_wilson():
    # 43/120 [.278, .447] vs 61/120 [.420, .596]: they overlap even with no inflation at all.
    b = doc(blk(43, 120, (.28, .45)))
    a = doc(blk(61, 120, (.42, .60)))
    assert overall(b, a)["verdict"] == "within_noise"


def test_too_few_runs_below_the_effective_floor_even_for_zero_against_all():
    # 0/10 [0, .278] vs 10/10 [.722, 1] would separate, but 10 answers over 5 questions with no stored
    # bootstrap is capped at deff 2: n_eff 5 < 11.
    b = doc(blk(0, 10), qids=Q15[:5])
    a = doc(blk(10, 10), qids=Q15[:5])
    r = overall(b, a)
    assert r["verdict"] == "too_few_runs"
    assert r["baseline"]["effective_n"] == 5.0


def test_a_single_question_of_eight_answers_is_too_few_runs():
    pq_b = [{"query_id": "A01", "text": "", "named": 0, "total": 8}]
    pq_a = [{"query_id": "A01", "text": "", "named": 8, "total": 8}]
    r = cmp.compare(doc(blk(0, 8), per_query=pq_b), doc(blk(8, 8), per_query=pq_a))
    assert r["per_query"][0]["verdict"] == "too_few_runs"


def test_a_question_with_enough_answers_gets_a_verdict():
    # 0/12 [0, .243] vs 12/12 [.757, 1]
    pq_b = [{"query_id": "A01", "text": "", "named": 0, "total": 12}]
    pq_a = [{"query_id": "A01", "text": "", "named": 12, "total": 12}]
    r = cmp.compare(doc(blk(0, 12), per_query=pq_b), doc(blk(12, 12), per_query=pq_a))
    assert r["per_query"][0]["verdict"] == "outside_noise_up"


# Correlated answers: the same named/total flips from "up" to "within_noise" once the answers to one
# question are treated as one cluster.
def test_correlated_answers_widen_the_noise():
    # 8/30 Wilson [.142, .411] vs 21/30 [.521, .833]: separate if the 30 answers were independent.
    # Cluster bootstrap widths .40 and .46 against Wilson widths .269 and .312 give deff 2.2 and 2.2,
    # clamped to 2 (the most 30 answers over 15 questions can have): n_eff 15, 8/30 -> [.109, .520], 21/30 -> [.457, .857]: they overlap.
    independent = overall(doc(blk(8, 30, (.14, .41))), doc(blk(21, 30, (.52, .83))))
    clustered = overall(doc(blk(8, 30, (.10, .50))), doc(blk(21, 30, (.50, .96))))
    assert independent["verdict"] == "outside_noise_up"
    assert clustered["verdict"] == "within_noise"
    assert clustered["design_effect"] == 2.0
    assert clustered["baseline"]["effective_n"] == 15.0


def test_without_a_stored_bootstrap_the_cap_applies_not_no_inflation():
    # same 8/30 -> 21/30, no boot_ci_*: deff = cap 2, so within_noise, not the independent "up"
    r = overall(doc(blk(8, 30)), doc(blk(21, 30)))
    assert r["verdict"] == "within_noise"
    assert r["design_effect"] == 2.0


def test_a_collapsed_bootstrap_at_zero_is_not_an_exact_zero():
    # 0/30 has bootstrap [0, 0]. 5/30 [.073, .329] against 0/30 Wilson [0, .114] overlap: not a change.
    b = doc(blk(0, 30, (0.0, 0.0)))
    a = doc(blk(5, 30, (.03, .30)))
    assert overall(b, a)["verdict"] == "within_noise"


def test_from_nothing_to_a_clear_share_is_up():
    # 0/30 [0, .114] vs 12/30 [.246, .577]
    b = doc(blk(0, 30, (0.0, 0.0)))
    a = doc(blk(12, 30, (.23, .57)))
    assert overall(b, a)["verdict"] == "outside_noise_up"


def test_engines_are_compared_only_where_both_runs_have_them():
    b = doc(blk(10, 120, (.04, .15)), {"chatgpt": blk(5, 30, (.06, .33)), "claude": blk(1, 30, (0, .1))})
    a = doc(blk(60, 120, (.41, .59)), {"chatgpt": blk(25, 30, (.66, .93)), "gemini": blk(2, 30, (0, .2))})
    r = cmp.compare(b, a)
    assert list(r["per_engine"]) == ["chatgpt"]
    assert r["per_engine"]["chatgpt"]["verdict"] == "outside_noise_up"
    assert r["engines_not_compared"] == ["claude", "gemini"]


def test_different_question_sets_are_refused():
    with pytest.raises(ValueError, match="different questions"):
        cmp.compare(doc(blk(1, 30), qids=Q15), doc(blk(1, 30), qids=Q15[:-1] + ["B01"]))


# The CLI: files in, one file out, nothing else touched.
def _write_run(root, rid, vis):
    d = root / rid
    d.mkdir()
    (d / "visibility.json").write_text(json.dumps(vis))
    return d


def test_cli_writes_comparison_json_and_leaves_the_baseline_alone(tmp_path, monkeypatch):
    monkeypatch.setenv("OXANSWER_RUNS", str(tmp_path))
    bd = _write_run(tmp_path, "r-before", doc(blk(10, 120, (.04, .15)), {"chatgpt": blk(5, 30, (.06, .33))}))
    ld = _write_run(tmp_path, "r-after", doc(blk(60, 120, (.41, .59)), {"chatgpt": blk(25, 30, (.66, .93))}))
    before = {p.name: p.read_bytes() for p in bd.iterdir()}
    assert cmp.main(["r-before", "r-after"]) == 0
    out = json.loads((ld / "comparison.json").read_text())
    assert (out["baseline_run"], out["later_run"]) == ("r-before", "r-after")
    assert out["overall"]["verdict"] == "outside_noise_up"
    assert {p.name: p.read_bytes() for p in bd.iterdir()} == before
    last = json.loads((ld / "trace.jsonl").read_text().splitlines()[-1])
    assert last["cost_usd"] == 0.0 and "outside_noise_up" in last["reason"]


def test_cli_refuses_different_question_sets_and_writes_nothing(tmp_path, monkeypatch):
    monkeypatch.setenv("OXANSWER_RUNS", str(tmp_path))
    _write_run(tmp_path, "r-before", doc(blk(1, 30), qids=Q15))
    ld = _write_run(tmp_path, "r-after", doc(blk(1, 30), qids=["B01"]))
    with pytest.raises(SystemExit) as e:
        cmp.main(["r-before", "r-after"])
    assert e.value.code != 0
    assert sorted(p.name for p in ld.iterdir()) == ["visibility.json"]


def test_cli_rejects_a_path_as_run_id(tmp_path, monkeypatch):
    monkeypatch.setenv("OXANSWER_RUNS", str(tmp_path))
    with pytest.raises(SystemExit):
        cmp.main(["../x", "r-after"])


def test_the_shared_sample_matches_what_compare_returns():
    # tests/fixtures/comparison_sample.json is also read by the panel's Go test: the file the CLI writes
    # and the file the panel reads cannot drift apart without one of the two tests going red.
    sample = json.loads((Path(__file__).parent / "fixtures" / "comparison_sample.json").read_text())
    assert cmp.compare(sample["baseline"], sample["later"]) == sample["comparison"]
