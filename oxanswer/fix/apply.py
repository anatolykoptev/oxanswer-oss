"""APPLY: carry out an APPROVED fix without a human hand-editing the site. Apply never publishes.

- content actions -> a DRAFT in the site's CMS through the payload-mcp-publish lane: the MCP update tool writes the
  draft, then `publishDraft` with dryRun:true returns the diff vs live and a digest, stored for the UI. publishDraft
  without dryRun is never called from here: publishing is a named person's click after a green preflight and a
  dry-run diff (oxanswer/fix/publish.py, behind the workflow's publish_approve gate).
- a real CMS is written only when the process has OXANSWER_CMS_WRITES=on (a loopback mock needs no flag); otherwise
  the payload is recorded as "payload prepared; CMS writes are off on this instance" and nothing is sent.
- no MCP credential reachable (Keychain `mcp-auth:<host>`) -> the exact payload is written and the status says
  "credential_missing". A write is "drafted" only when the MCP answer confirms it, never assumed.
- OxDrum schema action -> a local git branch `oxanswer/<action_id>` in a worktree under ~/.claude-worktrees (no push).
Every apply is traced and recorded in runs/<id>/apply/<action_id>.json and fixes.json.
"""
from __future__ import annotations

import hashlib
import json
import os
import re
import subprocess
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

from .util import now, read_json, run_dir, trace, write_json

COLLECTION_BY_PREFIX = {"services": "services", "symptoms": "symptoms", "models": "chassis", "parts": "parts",
                        "codes": "fault-codes", "work": "projects", "blog": "posts", "guides": "posts"}
# collections whose body is one markdown field the MCP update tool accepts
MARKDOWN_FIELD = {"services": "contentMarkdown", "chassis": "contentMarkdown", "posts": "markdown"}
def mcp_url(base: str) -> str:
    """The CMS MCP endpoint of a site: one rule for every business."""
    return base.rstrip("/") + "/api/mcp"


def host_of(base: str) -> str:
    """`https://acme-garage.test` -> `acme-garage.test`; keeps a port (`http://127.0.0.1:8799` -> `127.0.0.1:8799`),
    which is the Keychain key format `mcp-auth:<host[:port]>`."""
    return urllib.parse.urlparse(base).netloc or base.replace("https://", "").replace("http://", "")


CMS_WRITES_ENV = "OXANSWER_CMS_WRITES"
CMS_WRITES_OFF = "payload prepared; CMS writes are off on this instance"


def cms_writes_allowed(base: str) -> bool:
    """A real CMS is written only by a process started with OXANSWER_CMS_WRITES=on. A loopback target (the local mock
    MCP) needs no flag. Decided from the URL being written to, never from a field of the run folder, which a copy carries.
    The panel mirrors this rule (cmsWritesState in panel/cmd/oxanswer-panel/publish.go)."""
    if os.environ.get(CMS_WRITES_ENV, "").strip().lower() == "on":
        return True
    host = (urllib.parse.urlparse(base).hostname or "").lower()
    return host in ("127.0.0.1", "localhost", "::1")


def _token(host: str) -> str | None:
    r = subprocess.run(["security", "find-generic-password", "-s", f"mcp-auth:{host}", "-w"], capture_output=True, text=True)
    t = r.stdout.strip() if r.returncode == 0 else ""
    return t or None


class MCP:
    """Minimal streamable-HTTP MCP client (JSON-RPC). The bearer token never leaves this object."""

    def __init__(self, url: str, token: str, timeout: float = 60):
        self.timeout = timeout
        self.url, self._h = url, {"Authorization": f"Bearer {token}", "Content-Type": "application/json",
                                  "Accept": "application/json, text/event-stream", "User-Agent": "oxanswer-apply/0.1"}
        self.n = 0
        self._rpc("initialize", {"protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "oxanswer-apply", "version": "0.1"}})
        self._notify("notifications/initialized")

    def _post(self, body: dict):
        req = urllib.request.Request(self.url, data=json.dumps(body).encode(), headers=self._h, method="POST")
        with urllib.request.urlopen(req, timeout=self.timeout) as r:
            sid = r.headers.get("mcp-session-id")
            if sid:
                self._h["mcp-session-id"] = sid
            raw = r.read().decode()
            ctype = r.headers.get("content-type", "")
        if not raw.strip():
            return None
        if "event-stream" in ctype:
            datas = [l[5:].strip() for l in raw.splitlines() if l.startswith("data:")]
            return json.loads(datas[-1]) if datas else None
        return json.loads(raw)

    def _notify(self, method: str):
        self._post({"jsonrpc": "2.0", "method": method})

    def _rpc(self, method: str, params: dict):
        self.n += 1
        d = self._post({"jsonrpc": "2.0", "id": self.n, "method": method, "params": params})
        if d is None or "error" in d:
            raise RuntimeError(f"mcp {method}: {(d or {}).get('error', 'empty answer')}")
        return d["result"]

    def list_tools(self) -> list[dict]:
        return self._rpc("tools/list", {}).get("tools", [])

    def call(self, tool: str, args: dict) -> dict:
        res = self._rpc("tools/call", {"name": tool, "arguments": args})
        text = "".join(c.get("text", "") for c in res.get("content", []) if c.get("type") == "text")
        return {"is_error": bool(res.get("isError")), "text": text}


def _get_json(url: str):
    req = urllib.request.Request(url, headers={"User-Agent": "oxanswer-apply/0.1"})
    with urllib.request.urlopen(req, timeout=30) as r:
        return json.load(r)


def resolve_target(base: str, url: str | None) -> dict:
    """Live page URL -> {collection, slug, id} through the site's public REST (published docs only)."""
    if not url:
        return {"collection": None, "reason": "new page: no existing document to extend"}
    path = url.replace(base, "").strip("/")
    first, _, rest = path.partition("/")
    cands = []
    if first in COLLECTION_BY_PREFIX and rest:
        cands.append((COLLECTION_BY_PREFIX[first], rest))
    cands += [("pages", path.replace("/", "-") or "home"), ("pages", path.split("/")[-1] or "home")]
    last = {}
    for collection, slug in cands:
        try:
            d = _get_json(f"{base}/api/{collection}?where[slug][equals]={slug}&limit=1&depth=0")
        except Exception as e:
            last = {"collection": collection, "slug": slug, "reason": f"lookup failed: {e}"}
            continue
        doc = (d.get("docs") or [None])[0]
        if doc:
            return {"collection": collection, "slug": slug, "id": doc["id"], "live_title": doc.get("title")}
        last = {"collection": collection, "slug": slug, "reason": "no published document with that slug"}
    return last


def _body_for_cms(md: str) -> tuple[str, str]:
    """The CMS has its own title field: strip the H1 and return (title, body)."""
    lines = md.strip().split("\n")
    title = ""
    if lines and lines[0].startswith("# "):
        title = lines[0][2:].strip()
        lines = lines[1:]
    # the CMS renders its own facts card and related cards: our Facts / Related sections are not part of the body
    body = re.sub(r"^## (?:Facts|Related)\b.*?(?=^## |\Z)", "", "\n".join(lines), flags=re.S | re.M)
    return title, body.strip() + "\n"


def _parse_org(src: str):
    m = re.search(r"export const organizationLd\b.*?=>\s*\(\{", src, re.S)
    if not m:
        return None, "organizationLd object literal not found"
    open_i = m.end() - 1
    depth = 0
    for i in range(open_i, len(src)):
        depth += {"{": 1, "}": -1}.get(src[i], 0)
        if depth == 0:
            break
    else:
        return None, "unbalanced braces in organizationLd"
    body = src[open_i + 1:i]
    if "orNull(settings?" not in body:
        return None, "organizationLd no longer reads CMS settings through orNull(settings?...)"
    keys = [(mm.start() + open_i + 1, mm.group(1).strip("'")) for mm in re.finditer(r"^  ('?[\w@-]+'?):", body, re.M)]
    return (i, keys), None


def _insert_props(src: str, props: dict[str, str]) -> tuple[str, list[str], str | None]:
    """Insert top-level keys into the CURRENT `organizationLd` object literal, in alphabetical position.
    Works on structure (brace matching and key scan), not on a pre-computed anchor."""
    added = []
    for key, code in props.items():
        parsed, err = _parse_org(src)
        if err:
            return src, added, err
        close_i, keys = parsed
        if key in {k for _, k in keys}:
            continue
        pos = next((off for off, k in keys if not k.startswith("@") and k > key), None)
        if pos is None:
            src = src[:close_i].rstrip("\n") + "\n" + code + src[close_i:]
        else:
            src = src[:pos] + code + src[pos:]
        added.append(key)
    return src, added, None


FOUNDER_CODE = ("  founder: orNull(settings?.founderName)\n"
                "    ? { '@type': 'Person', jobTitle: orNull(settings?.founderRole), name: orNull(settings?.founderName) }\n"
                "    : null,\n")
DESCRIPTION_CODE = "  description: orNull(settings?.footerBlurb),\n"


def _typecheck(wt: Path) -> str:
    if not (wt / "node_modules").exists():
        main_nm = Path(os.path.expanduser("~/src/oxdrum-site/node_modules"))
        if main_nm.exists():
            (wt / "node_modules").symlink_to(main_nm)
        else:
            return "unchecked: no node_modules in ~/src/oxdrum-site (a typecheck needs pnpm install)"
    try:
        r = subprocess.run(["pnpm", "exec", "tsc", "--noEmit"], cwd=wt, capture_output=True, text=True, timeout=300)
    except subprocess.TimeoutExpired:
        return "unchecked: tsc --noEmit timed out after 300 s"
    return "tsc --noEmit passed" if r.returncode == 0 else "tsc --noEmit FAILED: " + (r.stdout + r.stderr)[-600:]


def _oxdrum_schema_branch(run_id: str, d: dict, draft_md: str, facts: dict) -> dict:
    """Local branch with a JSON-LD builder patch, written against the CURRENT source. Fields come from CMS
    settings (single source) and only for facts verified in this draft."""
    repo = Path(os.path.expanduser("~/src/oxdrum-site"))
    ld = json.loads(re.search(r"```json\n(.*?)\n```", draft_md, re.S).group(1))
    props = {}
    if "description" in ld:
        props["description"] = DESCRIPTION_CODE
    if "founder" in ld:
        props["founder"] = FOUNDER_CODE
    if not props:
        return {"status": "nothing_to_patch", "reason": "the draft carries no field the site's JSON-LD builders lack (FAQPage is already emitted from the FAQ block)"}
    wt = Path(os.path.expanduser(f"~/.claude-worktrees/oxdrum-site-{d['action_id']}"))
    branch = f"oxanswer/{d['action_id']}"
    if not wt.exists():
        subprocess.run(["git", "-C", str(repo), "worktree", "add", "-b", branch, str(wt), "main"], check=True, capture_output=True)
    f = wt / "src/utilities/structuredData.ts"
    src = f.read_text()
    new_src, added, err = _insert_props(src, props)
    if err:
        return {"status": "patch_failed", "reason": err, "branch": branch, "worktree": str(wt)}
    if added:
        f.write_text(new_src)
    subprocess.run(["git", "-C", str(wt), "add", "src/utilities/structuredData.ts"], check=True)
    diff = subprocess.run(["git", "-C", str(wt), "diff", "main", "--", "src/utilities/structuredData.ts"], capture_output=True, text=True).stdout
    if added:
        msg = (f"feat(jsonld): organization description and founder from site settings (OxAnswer {d['action_id']})\n\n"
               f"Added: {', '.join(added)}. Values still come from the site-settings global; each field matches a fact verified by OxAnswer.\n"
               f"Local branch, not pushed; owner review before merge.\n\nCo-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>")
        c = subprocess.run(["git", "-C", str(wt), "-c", "user.name=OxAnswer", "-c", "user.email=oxanswer@localhost", "commit", "-m", msg],
                           capture_output=True, text=True)
        if c.returncode != 0:
            return {"status": "patch_failed", "reason": "commit failed: " + (c.stdout + c.stderr)[-300:], "branch": branch, "worktree": str(wt)}
    sha = subprocess.run(["git", "-C", str(wt), "rev-parse", "HEAD"], capture_output=True, text=True).stdout.strip()
    return {"status": "branch_ready", "branch": branch, "worktree": str(wt), "commit": sha, "fields": list(props), "added": added,
            "already_present": [k for k in props if k not in added], "patch": diff, "typecheck": _typecheck(wt),
            "note": "local branch only: not pushed, no PR, nothing published"}


def apply(run_id: str, action_id: str, by: str = "oxanswer", dry_run: bool = False) -> dict:
    rd = run_dir(run_id)
    fx = read_json(rd / "fixes.json")
    d = next((x for x in fx["drafts"] if x["action_id"] == action_id), None)
    if d is None:
        raise SystemExit(f"no draft for action {action_id}")
    out_dir = rd / "apply"
    out_dir.mkdir(exist_ok=True)

    def refuse(why: str):
        trace(run_id, "apply", "refused", f"{action_id}: {why}", "fixes.json")
        raise SystemExit(f"refused: {why}")

    if d["approval"]["state"] != "approved":
        refuse(f"approval is '{d['approval']['state']}'; approve it first (oxanswer fix approve {run_id} {action_id} --by <name>)")
    md = (rd / d["path"]).read_text()
    if hashlib.sha256(md.encode()).hexdigest() != d["sha256"]:
        refuse("the draft changed after it was fact-checked and approved")
    gaps_ok = d["status"] == "needs_facts" and "accepted_open_questions" in d["approval"]
    if (d["status"] != "ready" and not gaps_ok) or d["unverified_count"]:
        refuse(f"draft is '{d['status']}' with {d['unverified_count']} unverified claims")

    prev, prev_path = d.get("apply") or {}, out_dir / f"{action_id}.json"
    if prev.get("published"):
        refuse("this draft is already published")
    if prev.get("status") == "drafted" and not dry_run and prev_path.exists() and read_json(prev_path).get("draft_sha256") == d["sha256"]:
        # a CMS draft of exactly this text exists: a second round must not overwrite what people did to it in the CMS since
        trace(run_id, "apply", "unchanged", f"{action_id}: the CMS draft of this text exists; not sent again", f"apply/{action_id}.json")
        return read_json(prev_path)

    facts = read_json(rd / "facts.json")
    base = facts["base_url"].rstrip("/")
    host = host_of(base)
    rec = {"action_id": action_id, "kind": d["kind"], "title": d["title"], "base_url": base, "applied_at": now(),
           "approved_by": d["approval"]["by"], "approved_at": d["approval"]["at"], "draft_sha256": d["sha256"], "status": None}

    if d["kind"] == "schema" and "oxdrum" in host:
        rec.update(_oxdrum_schema_branch(run_id, d, md, facts))
    elif d["kind"] in ("schema", "llms_txt"):
        rec.update({"status": "payload_only", "reason": "structured data / llms.txt are site code or generated files, not CMS content: owner PR",
                    "artifact": md})
    elif d["kind"] == "listing":
        rec.update({"status": "payload_only", "reason": "a third-party directory listing is submitted by the owner on that site; there is no CMS target",
                    "markdown": md})
    else:
        tgt = resolve_target(base, d.get("target_page_url"))
        title, body = _body_for_cms(md)
        field = MARKDOWN_FIELD.get(tgt.get("collection") or "")
        rec["target"] = tgt
        rec["suggested_title"] = title
        rec["payload"] = {"tool": f"update{(tgt.get('collection') or 'x').title().replace('-', '')}", "arguments": {"id": tgt.get("id"), field or "?": body, "draft": True}}
        if not tgt.get("id"):
            rec.update({"status": "payload_only", "reason": tgt.get("reason", "no target document"), "markdown": md})
        elif not field:
            rec.update({"status": "payload_only", "markdown": md,
                        "reason": f"'{tgt['collection']}' bodies are block layouts with no markdown field; replacing them would drop existing blocks, so a human places this text"})
        elif dry_run:
            rec.update({"status": "dry_run", "reason": "payload built, nothing sent"})
        elif not cms_writes_allowed(base):
            rec.update({"status": "dry_run", "reason": CMS_WRITES_OFF})
        else:
            token = _token(host)
            if not token:
                rec.update({"status": "credential_missing", "reason": f"no Keychain item mcp-auth:{host}; payload written, nothing sent"})
            else:
                try:
                    c = MCP(mcp_url(base), token)
                    w = c.call(rec["payload"]["tool"], rec["payload"]["arguments"])
                    rec["write_answer"] = w["text"][:4000]
                    if w["is_error"]:
                        rec.update({"status": "failed", "reason": "the CMS refused the draft write"})
                    else:
                        dry = c.call("publishDraft", {"collection": tgt["collection"], "id": tgt["id"], "dryRun": True})
                        rec["publish_dry_run"] = dry["text"][:60000]  # diff vs live + digest, for the owner's review
                        m = re.search(r'digest["\s:=`*]+([A-Za-z0-9+/=_-]{16,})', dry["text"])
                        rec["digest"] = m.group(1) if m else None
                        rec["status"] = "drafted" if (not dry["is_error"] and rec["digest"]) else "drafted_no_digest"
                except Exception as e:  # never report success for a write that did not confirm
                    rec.update({"status": "failed", "reason": f"{type(e).__name__}: {str(e)[:300]}"})
    rec["published"] = False
    write_json(out_dir / f"{action_id}.json", rec)
    d["apply"] = {"status": rec["status"], "at": rec["applied_at"], "path": f"apply/{action_id}.json", "published": False,
                  "digest": rec.get("digest"), "branch": rec.get("branch"), "reason": rec.get("reason")}
    write_json(rd / "fixes.json", fx)
    trace(run_id, "apply", rec["status"], f"{action_id} by approval of {d['approval']['by']}: {rec.get('reason') or rec.get('branch') or rec.get('digest') or ''}"[:300],
          f"apply/{action_id}.json")
    return rec
