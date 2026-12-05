"""A local stand-in for a Payload site with the payload-mcp-publish lane. Tests and the end-to-end run use it so nothing
ever touches a real CMS. Speaks the JSON-RPC shape oxanswer.fix.apply.MCP uses (initialize, tools/list, tools/call) and
mimics publishDraft: dry run returns a diff and a digest, publish needs that digest, a draft that fails the site's own
validation is refused.

    python tests/fixtures/mock_cms.py --port 8799        # standalone
    from mock_cms import MockCMS; m = MockCMS().start(); m.base_url ...

Control endpoints (not part of the real site): GET /_mock/state, POST /_mock/patch {"id", "set": {...}} edits the
pending draft the way a person in the CMS admin would.
"""
from __future__ import annotations

import argparse
import copy
import hashlib
import json
import re
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qs, urlparse

TOKEN = "mock-token"
PUBLISH_DESC = ("Only for a document whose draft has no basis; pass it on the dry run AND the publish. "
                "Not accepted for posts, pages or services.")


def _schema(md_field: str, extra: dict | None = None) -> dict:
    props = {
        "id": {"type": ["string", "number"]}, "draft": {"type": "boolean"}, "title": {"type": "string"}, "slug": {"type": "string"},
        md_field: {"description": 'API only. Markdown for "content": send it to write, read it back. Never stored.', "type": ["string", "null"]},
        "meta": {"type": "object", "properties": {"title": {"type": ["string", "null"]}, "description": {"type": ["string", "null"]},
                                                   "image": {"type": ["number", "null"]}}},
    }
    props.update(extra or {})
    return {"type": "object", "properties": props}


def tools_list() -> list[dict]:
    t = [{"name": "updateServices", "inputSchema": _schema("contentMarkdown")},
         {"name": "updatePosts", "inputSchema": _schema("markdown")},
         {"name": "findServices", "inputSchema": {"type": "object", "properties": {"id": {}, "where": {}, "draft": {}, "limit": {}, "depth": {}, "select": {}, "page": {}}}},
         {"name": "og_audit", "inputSchema": {"type": "object", "properties": {"scope": {}, "limit": {}, "page": {}}}},
         {"name": "publishDraft", "inputSchema": {"type": "object", "properties": {
             "collection": {"enum": ["posts", "pages", "services"]}, "id": {}, "dryRun": {"type": "boolean"}, "digest": {"type": "string"},
             "verification": {"type": "object", "description": PUBLISH_DESC}}}}]
    return t


def initial_docs() -> dict:
    body = "Battery registration tells the car's power management that a new battery has been fitted.\n"
    return {"services": {15: {"id": 15, "title": "Battery Registration", "slug": "battery-registration", "contentMarkdown": body,
                              "meta": {"title": "Volvo Battery Registration, Rivertown and Springfield area", "description": None, "image": None},
                              "_status": "published"},
                         16: {"id": 16, "title": "Other service", "slug": "other-service", "contentMarkdown": "x",
                              "meta": {"title": "t", "description": "d", "image": None}, "_status": "published"}}}


class MockCMS:
    def __init__(self, live_paths=("/services/lighting-module-repair", "/services/electrical-diagnostics-wiring-repair", "/contact", "/services/battery-registration", "/symptoms/battery-discharge-message-parked", "/symptoms/new-battery-still-dies")):
        self.docs = initial_docs()
        self.drafts: dict = {}
        self.published = copy.deepcopy(self.docs)
        self.calls: list[dict] = []
        self.live_paths = set(live_paths)
        self.og_rows = {"services": [{"id": 15, "slug": "battery-registration", "kind": "own", "url": "http://mock/card-15.jpg", "stored": False, "hasDescription": False}]}
        self.reject_publish: str | None = None  # a validation message the site's own rules would return
        self.lock = threading.Lock()
        self.httpd = None

    # --- tool behaviour -------------------------------------------------------------------------
    def _digest(self, collection, doc, verification):
        return hashlib.sha256(json.dumps([collection, doc, verification], sort_keys=True).encode()).hexdigest()

    def tool(self, name: str, a: dict) -> tuple[str, bool]:
        with self.lock:
            self.calls.append({"tool": name, "args": copy.deepcopy(a)})
            if name == "updateServices":
                i = int(a["id"])
                d = copy.deepcopy(self.drafts.get(("services", i)) or self.docs["services"][i])
                for k, v in a.items():
                    if k in ("id", "draft", "depth"):
                        continue
                    if k == "meta":
                        d["meta"] = dict(d.get("meta") or {}, **v)
                    else:
                        d[k] = v
                d["_status"] = "draft"
                self.drafts[("services", i)] = d
                return f"Updated services {i} as draft", False
            if name == "findServices":
                if "id" in a:
                    i = int(a["id"])
                    d = (self.drafts.get(("services", i)) if a.get("draft") else None) or self.docs["services"].get(i)
                    return ("Collection: \"services\"\n\n```json\n" + json.dumps(d) + "\n```", False) if d else ("not found", True)
                w = json.loads(a.get("where") or "{}")
                slug = (w.get("slug") or {}).get("equals")
                docs = [{"id": d["id"], "slug": d["slug"]} for d in self.docs["services"].values() if d["slug"] == slug]
                for (c, i), d in self.drafts.items():
                    if c == "services" and d.get("slug") == slug and not any(x["id"] == i for x in docs):
                        docs.append({"id": i, "slug": slug})
                return "Total: %d\n\n```json\n%s\n```" % (len(docs), "\n```\n\n```json\n".join(json.dumps(d) for d in docs)), False
            if name == "og_audit":
                rows = self.og_rows.get(a.get("scope"), [])
                return json.dumps({"scope": a.get("scope"), "page": 1, "total": len(rows), "hasNext": False, "rows": rows}), False
            if name == "publishDraft":
                key = (a["collection"], int(a["id"]))
                d = self.drafts.get(key)
                if d is None:
                    return "refused: there is no pending draft", True
                if a["collection"] == "services" and "verification" in a:
                    return "refused: verification is not accepted for services", True
                dig = self._digest(a["collection"], d, a.get("verification"))
                live = self.docs[a["collection"]][key[1]]
                changes = [{"field": k, "before": live.get(k), "after": d.get(k)} for k in sorted(set(live) | set(d)) if k != "_status" and live.get(k) != d.get(k)]
                if a.get("dryRun"):
                    return json.dumps({"dryRun": True, "collection": a["collection"], "id": key[1], "changes": changes, "digest": dig}), False
                if self.reject_publish:
                    return "validation failed: " + self.reject_publish, True
                if not (d.get("meta") or {}).get("description"):
                    return "validation failed: meta.description: required for publish", True
                if a.get("digest") != dig:
                    return "refused: the draft or the arguments changed since the dry run (digest mismatch)", True
                d["_status"] = "published"
                self.docs[a["collection"]][key[1]] = d
                del self.drafts[key]
                return json.dumps({"published": True, "changes": [c["field"] for c in changes], "url": f"{self.base_url}/{a['collection']}/{d['slug']}"}), False
            return f"unknown tool {name}", True

    # --- http ------------------------------------------------------------------------------------
    def start(self, port: int = 0, host: str = "127.0.0.1"):
        m = self

        class H(BaseHTTPRequestHandler):
            def log_message(self, *a):
                pass

            def _send(self, code, body=b"", ctype="application/json"):
                self.send_response(code)
                self.send_header("Content-Type", ctype)
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                if self.command != "HEAD":
                    self.wfile.write(body)

            def do_HEAD(self):
                self.do_GET()

            def do_GET(self):
                u = urlparse(self.path)
                if u.path == "/_mock/state":
                    with m.lock:
                        return self._send(200, json.dumps({"calls": m.calls, "drafts": {f"{c}/{i}": d for (c, i), d in m.drafts.items()},
                                                            "docs": {c: {str(i): d for i, d in v.items()} for c, v in m.docs.items()}}).encode())
                if u.path.startswith("/api/services"):
                    q = parse_qs(u.query)
                    slug = (q.get("where[slug][equals]") or [""])[0]
                    docs = [d for d in m.docs["services"].values() if d["slug"] == slug]
                    return self._send(200, json.dumps({"docs": [{"id": d["id"], "title": d["title"], "slug": d["slug"]} for d in docs]}).encode())
                if u.path in m.live_paths:
                    return self._send(200, b"<html>ok</html>", "text/html")
                return self._send(404, b"not found", "text/plain")

            def do_POST(self):
                n = int(self.headers.get("Content-Length") or 0)
                raw = self.rfile.read(n).decode() if n else ""
                u = urlparse(self.path)
                if u.path == "/_mock/patch":
                    p = json.loads(raw)
                    with m.lock:
                        d = m.drafts[("services", int(p["id"]))]
                        for k, v in p["set"].items():
                            d[k] = dict(d.get(k) or {}, **v) if k == "meta" else v
                    return self._send(200, b"{}")
                if u.path != "/api/mcp":
                    return self._send(404)
                if self.headers.get("Authorization") != f"Bearer {TOKEN}":
                    return self._send(401, b'{"error":"unauthorized"}')
                req = json.loads(raw)
                if "id" not in req:  # notification
                    return self._send(202)
                meth, p = req["method"], req.get("params") or {}
                if meth == "initialize":
                    res = {"protocolVersion": "2025-06-18", "capabilities": {"tools": {}}, "serverInfo": {"name": "mock-cms", "version": "0"}}
                elif meth == "tools/list":
                    res = {"tools": tools_list()}
                elif meth == "tools/call":
                    text, err = m.tool(p["name"], p.get("arguments") or {})
                    res = {"content": [{"type": "text", "text": text}], "isError": err}
                else:
                    return self._send(200, json.dumps({"jsonrpc": "2.0", "id": req["id"], "error": {"code": -32601, "message": "no such method"}}).encode())
                self._send(200, json.dumps({"jsonrpc": "2.0", "id": req["id"], "result": res}).encode())

        self.httpd = ThreadingHTTPServer((host, port), H)
        self.base_url = f"http://{host}:{self.httpd.server_address[1]}"
        threading.Thread(target=self.httpd.serve_forever, daemon=True).start()
        return self

    def stop(self):
        if self.httpd:
            self.httpd.shutdown()
            self.httpd.server_close()


if __name__ == "__main__":
    ap = argparse.ArgumentParser()
    ap.add_argument("--port", type=int, default=8799)
    a = ap.parse_args()
    s = MockCMS().start(a.port)
    print("mock CMS on", s.base_url, "token", "(mock)", flush=True)
    threading.Event().wait()
