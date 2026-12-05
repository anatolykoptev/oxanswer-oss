"""AI traffic collector: the shared list, the access-log reader, the GA4 request and the snapshot.
No network: GA4 is a fake client that records the request dicts it receives."""
import copy
import gzip
import json
from datetime import datetime, timezone
from types import SimpleNamespace

import pytest

from oxanswer.traffic import accesslog, cli, ga4, sources

LST = sources.load()
UA_CHATGPT_USER = "Mozilla/5.0 AppleWebKit/537.36 (compatible; ChatGPT-User/1.0; +https://openai.com/bot)"
UA_OAI = "Mozilla/5.0 (compatible; OAI-SearchBot/1.3; +https://openai.com/searchbot)"
UA_BROWSER = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) Safari/605.1.15"
IP = "203.0.113.77"


def line(ts, uri, ua, status=200):
    return json.dumps({"level": "info", "ts": ts, "logger": "http.log.access", "status": status,
                       "request": {"remote_ip": IP, "client_ip": IP, "method": "GET", "uri": uri,
                                   "headers": {"User-Agent": [ua]}}})


# 2026-10-26 12:00 UTC = 1793016000 ; +1 day = 1793102400 (a Tuesday, a new UTC day)
D1, D2 = 1793016000, 1793102400


def write_log(path, lines):
    path.write_text("\n".join(lines) + "\n")
    return path


def fixture_lines():
    return [
        line(D1, "/", UA_CHATGPT_USER), line(D1 + 60, "/?utm=x", UA_CHATGPT_USER),
        line(D1, "/services/dme-unlock", UA_CHATGPT_USER),
        line(D2, "/robots.txt", UA_CHATGPT_USER), line(D2, "/sitemap.xml", UA_CHATGPT_USER),
        line(D1, "/models/e90", UA_OAI), line(D2, "/", UA_OAI),
        line(D1, "/", UA_BROWSER), "not json at all", "{}",
    ]


def days_of(block):
    return {(d["date"], d["agent"]): d for d in block["days"]}


def test_matchers_follow_the_list():
    assert sources.referrer_for(LST, "chatgpt.com", "referral") == "chatgpt"
    assert sources.referrer_for(LST, "openai", "organic") == "chatgpt"
    assert sources.referrer_for(LST, "google", "organic") == "google"
    assert sources.referrer_for(LST, "google", "cpc") is None  # paid is not Google organic
    assert sources.referrer_for(LST, "bing", "organic") is None
    assert sources.agent_for(LST, UA_BROWSER) is None
    assert sources.agent_for(LST, "Googlebot/2.1 (+http://www.google.com/bot.html)")["id"] == "googlebot"
    assert sources.agent_for(LST, "Mozilla/5.0 (compatible; Claude-User/1.0)")["id"] == "claude-user"
    assert sources.path_kind(LST, "/") == sources.HOME
    assert sources.path_kind(LST, "/?utm=x") == sources.HOME
    assert sources.path_kind(LST, "/sitemap.xml") == sources.FILES
    assert sources.path_kind(LST, "/codes/29cd") == sources.DEEP


def test_access_log_splits_chatgpt_user_into_home_deep_and_files(tmp_path):
    block = accesslog.parse([write_log(tmp_path / "a.log", fixture_lines())], LST)
    d = days_of(block)
    cu1 = d[("2026-10-26", "chatgpt-user")]
    assert (cu1["total"], cu1["home"], cu1["deep"], cu1["files"]) == (3, 2, 1, 0)
    cu2 = d[("2026-10-27", "chatgpt-user")]
    assert (cu2["total"], cu2["home"], cu2["deep"], cu2["files"]) == (2, 0, 0, 2)  # robots and sitemap are not "deep"
    assert d[("2026-10-26", "oai-searchbot")]["total"] == 1 and d[("2026-10-27", "oai-searchbot")]["total"] == 1
    assert len(block["days"]) == 4  # the browser request is not an agent
    assert (block["start"], block["end"], block["requests"], block["skipped_lines"]) == ("2026-10-26", "2026-10-27", 8, 2)


def test_access_log_output_holds_no_address_and_no_user_agent_string(tmp_path):
    out = json.dumps(accesslog.parse([write_log(tmp_path / "a.log", fixture_lines())], LST))
    assert IP not in out and "Mozilla" not in out and "dme-unlock" not in out


def test_access_log_reads_gzip_and_several_files(tmp_path):
    plain = write_log(tmp_path / "a.log", [line(D1, "/", UA_OAI)])
    gz = tmp_path / "b.log.gz"
    gz.write_bytes(gzip.compress((line(D1, "/x", UA_OAI) + "\n").encode()))
    block = accesslog.parse([plain, gz], LST)
    assert days_of(block)[("2026-10-26", "oai-searchbot")]["total"] == 2


def sentinel_list():
    lst = copy.deepcopy(LST)
    lst["referrers"].append({"id": "sentinel", "label": "Sentinel AI", "group": "ai", "ga4": [{"source": "sentinel.example"}]})
    lst["agents"].append({"id": "sentinelbot", "label": "SentinelBot", "vendor": "Test", "role": "test", "ua": ["SentinelBot"]})
    return lst


def test_the_collector_reads_the_shared_list_not_a_copy(tmp_path):
    # Mutation: give accesslog.py or ga4.py its own hard-coded agent or referrer list and this goes RED,
    # because a source added only to the list must reach the log counts and the GA4 request.
    lst = sentinel_list()
    block = accesslog.parse([write_log(tmp_path / "a.log", [line(D1, "/", "x SentinelBot/1.0")])], lst)
    assert days_of(block)[("2026-10-26", "sentinelbot")]["total"] == 1
    client = FakeClient([])
    ga4.fetch(client, "123", "2026-10-01", "2026-10-02", lst)
    for req in client.requests:
        assert "sentinel.example" in req["dimension_filter"]["and_group"]["expressions"][0]["filter"]["in_list_filter"]["values"]


class FakeClient:
    """Records each request dict; answers from `pages` (a list of row-lists, one per call, in order)."""
    def __init__(self, pages):
        self.pages, self.requests = list(pages), []

    def run_report(self, request):
        self.requests.append(request)
        rows = self.pages.pop(0) if self.pages else []
        return SimpleNamespace(rows=rows, row_count=len(rows))


def row(dims, n):
    return SimpleNamespace(dimension_values=[SimpleNamespace(value=v) for v in dims], metric_values=[SimpleNamespace(value=str(n))])


def test_ga4_requests_carry_the_listed_sources_and_events():
    client = FakeClient([[row(["20261003", "chatgpt.com", "referral"], 2), row(["20261004", "google", "cpc"], 1)],
                         [row(["20261003", "chatgpt.com", "referral", "click_to_call"], 1)]])
    block = ga4.fetch(client, "999", "2026-10-03", "2026-10-04", LST)
    sess_req, ev_req = client.requests
    assert sess_req["property"] == "properties/999"
    assert [d["name"] for d in sess_req["dimensions"]] == ["date", "sessionSource", "sessionMedium"]
    assert [d["name"] for d in ev_req["dimensions"]] == ["date", "sessionSource", "sessionMedium", "eventName"]
    assert sess_req["date_ranges"] == [{"start_date": "2026-10-03", "end_date": "2026-10-04"}]
    src_filter = sess_req["dimension_filter"]["and_group"]["expressions"][0]["filter"]
    assert src_filter["field_name"] == "sessionSource"
    assert "chatgpt.com" in src_filter["in_list_filter"]["values"] and "claude.ai" in src_filter["in_list_filter"]["values"]
    ev_filter = ev_req["dimension_filter"]["and_group"]["expressions"][1]["filter"]
    assert ev_filter["in_list_filter"]["values"] == ["click_to_call", "text_cta_click", "book_cta_click", "generate_lead"]
    assert block["sessions"][0] == {"date": "2026-10-03", "source": "chatgpt.com", "medium": "referral", "ref": "chatgpt", "sessions": 2}
    assert block["sessions"][1]["ref"] is None  # google / cpc is kept raw but is not Google organic
    assert block["events"][0]["event"] == "click_to_call" and block["events"][0]["sessions"] == 1


def test_ga4_pages_until_row_count(monkeypatch):
    monkeypatch.setattr(ga4, "PAGE", 2)
    pages = [[row(["20261003", "chatgpt.com", "referral"], 1), row(["20261004", "chatgpt.com", "referral"], 1)]]
    class Paged(FakeClient):
        def run_report(self, request):
            self.requests.append(request)
            if request["offset"] == 0:
                return SimpleNamespace(rows=pages[0], row_count=3)
            return SimpleNamespace(rows=[row(["20261005", "chatgpt.com", "referral"], 1)], row_count=3)
    out = ga4._rows(Paged([]), "1", "2026-10-03", "2026-10-05", LST, events=False)
    assert [r["date"] for r in out] == ["2026-10-03", "2026-10-04", "2026-10-05"]


NOW = datetime(2026, 12, 4, 18, 30, 5, tzinfo=timezone.utc)


def company(tmp_path, prop="777"):
    d = tmp_path / "companies" / "acme.example"
    d.mkdir(parents=True)
    (d / "company.json").write_text(json.dumps({"traffic": {"ga4_property": prop} if prop else {}}))


def test_pull_writes_one_dated_immutable_snapshot(tmp_path):
    company(tmp_path)
    log = write_log(tmp_path / "a.log", fixture_lines())
    client = FakeClient([[row(["20261003", "chatgpt.com", "referral"], 2)], []])
    path = cli.pull("acme.example", runs=tmp_path, logs=[log], start="2026-10-03", end="2026-12-03", client=client, now=NOW)
    assert path == tmp_path / "companies" / "acme.example" / "traffic" / "20261204-183005.json"
    snap = json.loads(path.read_text())
    assert snap["schema"] == 1 and snap["company"] == "acme.example" and snap["pulled_at"] == "2026-12-04T18:30:05Z"
    assert snap["ga4"]["sessions"][0]["ref"] == "chatgpt" and snap["agents"]["days"]
    assert "777" not in path.read_text()  # the property id lives in company.json only
    with pytest.raises(FileExistsError):
        cli.pull("acme.example", runs=tmp_path, logs=[log], start="2026-10-03", end="2026-12-03", client=FakeClient([[], []]), now=NOW)


def test_pull_refuses_without_a_property_and_log_only_works(tmp_path):
    company(tmp_path, prop="")
    with pytest.raises(SystemExit, match="ga4_property"):
        cli.pull("acme.example", runs=tmp_path, client=FakeClient([]), now=NOW)
    path = cli.pull("acme.example", runs=tmp_path, logs=[write_log(tmp_path / "a.log", fixture_lines())], use_ga4=False, now=NOW)
    assert json.loads(path.read_text())["ga4"] is None


def test_company_dir_refuses_a_path_shaped_domain(tmp_path):
    with pytest.raises(ValueError):
        cli.company_dir("../x", tmp_path)


def test_a_failed_ga4_read_writes_no_snapshot(tmp_path):
    company(tmp_path)
    class Down:
        def run_report(self, request):
            raise RuntimeError("invalid_grant")
    with pytest.raises(SystemExit, match="GA4 read failed, nothing written"):
        cli.pull("acme.example", runs=tmp_path, client=Down(), now=NOW)
    assert not (tmp_path / "companies" / "acme.example" / "traffic").exists()


# Mutation: drop the PROBE branch in sources.path_kind -> /.env counts as a deep page -> RED.
def test_scanner_probes_are_not_a_persons_question():
    for p in ["/.env", "/.env.old", "/.git/HEAD", "/config.yaml", "/backup.sql.gz", "/wp-login.php"]:
        assert sources.path_kind(LST, p) == sources.PROBE, p
    for p in ["/services/dme-coding", "/blog/n55-misfire", "/.well-known/security.txt"]:
        assert sources.path_kind(LST, p) != sources.PROBE, p


# Mutation: drop the 404/410 branch in sources.path_kind -> a missing page counts as deep -> RED.
def test_a_page_the_site_does_not_have_is_not_a_question():
    assert sources.path_kind(LST, "/admin/setup", 404) == sources.PROBE
    assert sources.path_kind(LST, "/services/dme-unlock", 200) == sources.DEEP
    assert sources.path_kind(LST, "/services/dme-unlock") == sources.DEEP
    assert sources.status_of({"status": 404}) == 404 and sources.status_of({}) == 0
