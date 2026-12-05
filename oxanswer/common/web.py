"""Web fetching through an ox-browser (go-wowa MCP over HTTP) when one is configured, else plain HTTP.

    read(url)        -> clean page text/markdown (JS rendered, Cloudflare handled) -- use this to verify claims
    fetch_html(url)  -> raw HTML as a stealth client sees it (keeps JSON-LD, links) -- use this for structure

Both return a dict: {url, ok, status, title, text|html, fetcher, error?}. `fetcher` names who served it:
`wowa:read`, `wowa:fetch`, or `httpx` (fallback). The ox-browser is OXANSWER_WOWA_URL (unset = plain HTTP only); its auth
header comes from the program named by OXANSWER_WOWA_AUTH_HELPER (optional, run with the URL as its argument) at
connect time and lives only in this process's memory (never argv, env, log or trace).
"""
from __future__ import annotations

import json
import os
import subprocess
import threading

import httpx

WOWA_URL = os.environ.get("OXANSWER_WOWA_URL", "")
HELPER = os.path.expanduser(os.environ.get("OXANSWER_WOWA_AUTH_HELPER", ""))
MAX_CONCURRENCY = 3
_gate = threading.BoundedSemaphore(MAX_CONCURRENCY)


class _Session:
    def __init__(self) -> None:
        self.lock = threading.Lock()
        self.sid: str | None = None
        self.hdr: dict[str, str] = {}
        self.n = 0
        self.proto = "2025-06-18"
        self.http = httpx.Client(timeout=120)
        self.dead = False  # set when auth/transport fails once: stop retrying for this process

    def _rpc(self, method: str, params: dict | None, notify: bool = False) -> dict:
        body: dict = {"jsonrpc": "2.0", "method": method}
        if params is not None:
            body["params"] = params
        if not notify:
            self.n += 1
            body["id"] = self.n
        h = {"Content-Type": "application/json", "Accept": "application/json, text/event-stream", **self.hdr}
        if self.sid:
            h["Mcp-Session-Id"], h["MCP-Protocol-Version"] = self.sid, self.proto
        r = self.http.post(WOWA_URL, content=json.dumps(body), headers=h)
        r.raise_for_status()
        self.sid = r.headers.get("Mcp-Session-Id") or self.sid
        txt = r.text
        if notify or not txt.strip():
            return {}
        if not txt.lstrip().startswith("{"):
            datas = [ln[5:].strip() for ln in txt.splitlines() if ln.startswith("data:")]
            txt = datas[-1] if datas else "{}"
        msg = json.loads(txt)
        if "error" in msg:
            raise RuntimeError("rpc error: " + json.dumps(msg["error"])[:200])
        return msg.get("result", {})

    def connect(self) -> None:
        self.hdr = {}
        if HELPER:
            p = subprocess.run([HELPER, WOWA_URL], capture_output=True, text=True, timeout=30)
            if p.returncode != 0:
                raise RuntimeError("auth helper failed")
            self.hdr = json.loads(p.stdout)
        self.sid, self.n = None, 0
        res = self._rpc("initialize", {"protocolVersion": self.proto, "capabilities": {},
                                       "clientInfo": {"name": "oxanswer", "version": "1"}})
        self.proto = res.get("protocolVersion", self.proto)
        self._rpc("notifications/initialized", None, notify=True)

    def call(self, tool: str, args: dict) -> str:
        """Return the text content of a tool result. One reconnect on a stale session."""
        for attempt in (0, 1):
            try:
                with self.lock:
                    if self.sid is None:
                        self.connect()
                    sid_snapshot = self.sid
                res = self._rpc("tools/call", {"name": tool, "arguments": args})
                text = "".join(c.get("text", "") for c in res.get("content", []) if c.get("type") == "text")
                if res.get("isError"):
                    raise RuntimeError(text[:200] or "tool error")
                return text
            except (httpx.HTTPError, RuntimeError, ValueError, OSError):
                if attempt == 1:
                    raise
                with self.lock:
                    if self.sid == sid_snapshot:
                        self.sid = None  # force reconnect
        raise RuntimeError("unreachable")


_s = _Session()


def _wowa(tool: str, args: dict) -> str | None:
    if _s.dead or not WOWA_URL:
        return None
    try:
        with _gate:
            return _s.call(tool, args)
    except Exception as e:  # noqa: BLE001 - any failure -> fallback
        if isinstance(e, (OSError, httpx.ConnectError)) or "auth helper" in str(e):
            _s.dead = True
        return None


def _plain(url: str, as_html: bool) -> dict:
    try:
        with httpx.Client(follow_redirects=True, timeout=20, headers={
                "User-Agent": "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 Chrome/130.0 Safari/537.36",
                "Accept-Encoding": "gzip"}) as c:
            r = c.get(url)
        out = {"url": url, "ok": r.status_code < 400, "status": r.status_code, "title": "", "fetcher": "httpx"}
        out["html" if as_html else "text"] = r.text
        return out
    except httpx.HTTPError as e:
        return {"url": url, "ok": False, "status": 0, "title": "", "fetcher": "httpx", "error": type(e).__name__}


def read(url: str, max_length: int = 20000, fmt: str = "markdown", respect_robots: bool = False) -> dict:
    """Clean text of one page. ox-browser `read` first (JS render, Cloudflare), plain HTTP as fallback."""
    if respect_robots and not robots_ok(url):
        return {"url": url, "ok": False, "status": 0, "title": "", "text": "", "fetcher": "none", "error": "disallowed by robots.txt"}
    # `text` keeps the most body copy on JS-heavy pages; `markdown` wins where text comes back thin. Best of both.
    best: dict | None = None
    for f in dict.fromkeys([fmt if fmt == "text" else "text", "markdown" if fmt != "text" else "text"]):
        raw = _wowa("read", {"url": url, "format": f, "max_length": 0})  # max_length would cut the JSON envelope itself
        if not raw:
            continue
        try:
            d = json.loads(raw)
        except ValueError:
            continue
        text = (d.get("content") or "")
        if text.strip() and (best is None or len(text) > len(best["text"])):
            best = {"url": url, "ok": True, "status": 200, "title": d.get("title", ""), "text": text, "fetcher": "wowa:read"}
        if best and len(best["text"]) >= 600:
            break
    if best:
        best["text"] = best["text"][:max_length]
        return best
    out = _plain(url, as_html=False)
    out.setdefault("text", "")
    return out


def fetch_html(url: str, respect_robots: bool = False) -> dict:
    """Raw HTML (JSON-LD and links intact). ox-browser stealth `fetch` first, plain HTTP as fallback."""
    if respect_robots and not robots_ok(url):
        return {"url": url, "ok": False, "status": 0, "title": "", "html": "", "fetcher": "none", "error": "disallowed by robots.txt"}
    raw = _wowa("fetch", {"url": url, "format": "html", "max_length": 0})
    if raw:
        try:
            d = json.loads(raw)
            if d.get("status") == 200 and (d.get("body") or "").strip():
                return {"url": url, "ok": True, "status": 200, "title": "", "html": d["body"], "fetcher": "wowa:fetch"}
        except ValueError:
            pass
    out = _plain(url, as_html=True)
    out.setdefault("html", "")
    return out


_robots_cache: dict[str, str | None] = {}


def robots_ok(url: str, agent: str = "*") -> bool:
    """True unless the host's robots.txt disallows the path for `agent` (unreachable robots = allowed)."""
    from urllib.parse import urlparse

    from ..diagnose import robots
    u = urlparse(url)
    host = f"{u.scheme}://{u.netloc}"
    if host not in _robots_cache:
        try:
            r = httpx.get(host + "/robots.txt", timeout=10, follow_redirects=True)
            _robots_cache[host] = r.text if r.status_code == 200 and "html" not in r.headers.get("content-type", "") else None
        except httpx.HTTPError:
            _robots_cache[host] = None
    text = _robots_cache[host]
    if text is None:
        return True
    return robots.is_allowed(robots.parse(text), agent, (u.path or "/") + (f"?{u.query}" if u.query else ""))[0]
