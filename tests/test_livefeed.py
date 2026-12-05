"""Live AI feed collector: what it keeps, what it must never write."""
import gzip
import json
from datetime import datetime, timedelta, timezone

from oxanswer.traffic import livefeed, sources

LST = sources.load()
NOW = datetime(2026, 12, 4, 20, 0, 0, tzinfo=timezone.utc)
IP = "203.0.113.77"
UA_CGPT = "Mozilla/5.0 AppleWebKit/537.36 (compatible; ChatGPT-User/1.0; +https://openai.com/bot) SECRET-UA-TAIL"
UA_GPTBOT = "Mozilla/5.0 (compatible; GPTBot/1.2; +https://openai.com/gptbot)"
UA_BROWSER = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) Safari/605.1.15"


def ts(minutes_ago=0, hours_ago=0, days_ago=0):
    return (NOW - timedelta(minutes=minutes_ago, hours=hours_ago, days=days_ago)).timestamp()


def line(t, uri, ua):
    return json.dumps({"level": "info", "ts": t, "status": 200,
                       "request": {"remote_ip": IP, "client_ip": IP, "method": "GET", "uri": uri,
                                   "headers": {"User-Agent": [ua], "Referer": ["https://secret.example/ref"],
                                               "Cookie": ["session=COOKIE-VALUE"]}}})


def write(path, lines):
    path.write_text("\n".join(lines) + "\n")
    return path


def test_output_holds_no_address_agent_string_query_referer_or_cookie(tmp_path):
    # Mutation: dropping the query strip in livefeed._path (return the whole uri) turns this red.
    log = write(tmp_path / "a.log", [line(ts(5), "/services/dme-unlock?email=a%40b.co&token=QUERY-SECRET#frag", UA_CGPT)])
    doc = livefeed.build([log], LST, NOW)
    out = tmp_path / "live.json"
    livefeed.write_atomic(out, doc)
    text = out.read_text()
    for leak in (IP, "SECRET-UA-TAIL", "Mozilla", "QUERY-SECRET", "email=", "frag", "secret.example", "COOKIE-VALUE"):
        assert leak not in text, leak
    assert doc["events"] == [{"t": "2026-12-04T19:55:00Z", "agent": "chatgpt-user", "kind": "deep", "path": "/services/dme-unlock"}]
    assert set(doc["events"][0]) == {"t", "agent", "kind", "path"}


def test_deep_home_files_split_and_machine_noise_counted_not_listed_as_deep(tmp_path):
    log = write(tmp_path / "a.log", [
        line(ts(1), "/", UA_CGPT), line(ts(2), "/?utm=x", UA_CGPT),
        line(ts(3), "/robots.txt", UA_CGPT), line(ts(4), "/models/e90", UA_CGPT),
        line(ts(5), "/models/e90", UA_BROWSER), "not json", "{}",
        line(ts(6), "/.env", UA_CGPT),  # a scanner under a borrowed user agent
    ])
    doc = livefeed.build([log], LST, NOW)
    kinds = {e["path"]: e["kind"] for e in doc["events"]}
    assert kinds == {"/": "home", "/robots.txt": "files", "/models/e90": "deep", "/.env": "probe"}
    assert doc["counts"]["24h"]["chatgpt-user"] == {"total": 5, "home": 2, "deep": 1, "files": 1, "probe": 1}
    assert "browser" not in json.dumps(doc)


def test_windows_and_agents(tmp_path):
    log = write(tmp_path / "a.log", [
        line(ts(30), "/a", UA_CGPT),
        line(ts(hours_ago=30), "/b", UA_CGPT),   # in 7d, not in 24h
        line(ts(days_ago=9), "/c", UA_CGPT),     # outside both
        line(ts(10), "/d", UA_GPTBOT),           # counted, but a crawler is not a person's question
    ])
    doc = livefeed.build([log], LST, NOW)
    assert doc["counts"]["24h"]["chatgpt-user"]["total"] == 1
    assert doc["counts"]["7d"]["chatgpt-user"]["total"] == 2
    assert doc["counts"]["7d"]["gptbot"]["deep"] == 1
    assert [e["path"] for e in doc["events"]] == ["/b", "/a"]


def test_deep_events_capped_and_rotated_file_read_once(tmp_path):
    lines = [line(ts(i), f"/p{i}", UA_CGPT) for i in range(1, 80)]
    cur = write(tmp_path / "k.log", lines[:40])
    old = tmp_path / "k-2026-12-01T00-00-00.000-size.log.gz"
    with gzip.open(old, "wt") as f:
        f.write("\n".join(lines[30:]) + "\n")  # overlaps the current file by 10 lines
    assert livefeed.newest_rotated(cur) == [old]
    doc = livefeed.build([old, cur], LST, NOW)
    assert doc["counts"]["7d"]["chatgpt-user"]["deep"] == 79  # overlap not double counted
    assert len(doc["events"]) == livefeed.DEEP_EVENTS
    assert doc["events"][-1]["path"] == "/p1"


UA_CLAUDE = "Mozilla/5.0 (compatible; Claude-User/1.0; +Claude-User@anthropic.com)"


def test_per_page_windows_7d_prev7d_30d_exclude_probes_and_bots(tmp_path):
    # Mutation: dropping `sources.DEEP and` from the pages branch in livefeed.build (count every kind) turns this red.
    log = write(tmp_path / "a.log", [
        line(ts(days_ago=1), "/services/dme/?q=secret", UA_CGPT),
        line(ts(days_ago=2), "/services/dme", UA_CLAUDE),
        line(ts(days_ago=9), "/services/dme", UA_CGPT),
        line(ts(days_ago=20), "/services/dme", UA_CGPT),
        line(ts(days_ago=3), "/.env", UA_CGPT),  # probe: never a page
        line(ts(days_ago=3), "/backup.sql.gz", UA_CGPT),  # probe suffix
        line(ts(days_ago=3), "/", UA_CGPT),  # home
        line(ts(days_ago=3), "/models/e90", UA_GPTBOT),  # crawler, not a person's question
        line(ts(days_ago=40), "/old", UA_CGPT),  # outside 30d
    ])
    pages = livefeed.build([log], LST, NOW)["pages"]
    assert pages["7d"] == {"/services/dme": 2}
    assert pages["prev7d"] == {"/services/dme": 1}
    assert pages["30d"] == {"/services/dme": 4}
    assert "secret" not in json.dumps(pages)
