"""PREFLIGHT: the checklist a CMS draft must pass before a person may publish it. Read-only.

One row per field, green ("ok") or red, the reason in plain words. Every input comes from the CMS draft as it stands NOW
(find<Collection> with draft:true, og_audit), never from what Apply once sent, plus the fix stage's own claim records
(fixes.json). A check that cannot run, times out or has no credential is RED with "could not check: <reason>".

Which checks apply to a collection is derived from the update tool's input schema (tools/list): a field the schema does
not have has no row. The markdown body field is the schema property documented as `Markdown for "content"`. What a
schema cannot say (length bounds, placeholder patterns, how many H1) is in the module-level constants below.
"""
from __future__ import annotations

import json
import re
import threading
import urllib.error
import urllib.parse
import urllib.request

from .apply import MARKDOWN_FIELD, MCP, _body_for_cms, _token, host_of, mcp_url
from .util import now, read_json, run_dir, trace, write_json

# --- what the CMS schema cannot tell us (one place; owner rules, 2026-12-04) -------------------------------------------
META_TITLE_LEN = (30, 60)
META_DESC_LEN = (70, 160)
H1_REQUIRED = 1  # the CMS title renders as the page's H1: it counts as one, so the body must add none
CHECK_TIMEOUT_S = 20  # every check: MCP call, link probe, whole-check ceiling
LINK_TIMEOUT_S = 8
PLACEHOLDER_RE = re.compile(r"\bTODO\b|\bTBD\b|\bFIXME\b|\bXXX\b|lorem ipsum|\{\{.*?\}\}|\[[^\]\n]*\](?!\()", re.I)
LOCAL_PATH_RE = re.compile(r"(?<![\w:/.-])(?:~/|/Users/|/home/|/Volumes/|/private/|/tmp/|/var/|/opt/|/etc/|[A-Za-z]:\\)[^\s)\]]*|file://\S+")
_LINK_RE = re.compile(r"(?<!!)\[[^\]]*\]\(([^)\s]+)(?:\s+\"[^\"]*\")?\)")
_H1_RE = re.compile(r"^# \S", re.M)
_JSONLD_RE = re.compile(r"<script[^>]*application/ld\+json[^>]*>(.*?)</script>|```json\n(.*?)\n```", re.S | re.I)

# row id -> (label, short name for "Fix the red fields first: ...", word shown when red)
ROWS = {
    "title": ("Title", "title", "Missing"),
    "slug": ("Slug, present and unique", "slug", "Missing"),
    "meta_title": (f"Meta title, {META_TITLE_LEN[0]} to {META_TITLE_LEN[1]} characters", "meta title", "Missing"),
    "meta_description": (f"Meta description, {META_DESC_LEN[0]} to {META_DESC_LEN[1]} characters", "meta description", "Missing"),
    "og_image": ("OG image", "OG image", "Missing"),
    "body": ("Body, not empty, one H1", "body", "Missing"),
    "links": ("Internal links resolve", "internal links", "Problem"),
    "placeholders": ("No placeholder text", "placeholder text", "Problem"),
    "claims": ("Every sentence is a verified claim or from the owner or an expert", "claims", "Problem"),
    "paths": ("No local file paths", "local paths", "Problem"),
    "jsonld": ("Structured data parses", "structured data", "Problem"),
}


class CouldNotCheck(Exception):
    """A check's input was unreachable: the row is red, never green."""


def guarded(fn, seconds: float = CHECK_TIMEOUT_S):
    """Run fn in a daemon thread with a ceiling. Returns (value, None) or (None, 'could not check: <reason>')."""
    box: dict = {}

    def target():
        try:
            box["v"] = fn()
        except CouldNotCheck as e:
            box["e"] = str(e)
        except Exception as e:  # any failure of the check itself is a red row
            box["e"] = f"{type(e).__name__}: {str(e)[:200]}"

    t = threading.Thread(target=target, daemon=True)
    t.start()
    t.join(seconds)
    if t.is_alive():
        return None, f"could not check: timed out after {seconds:g} s"
    if "e" in box:
        e = box["e"]
        return None, e if e.startswith("could not check") else f"could not check: {e}"
    return box["v"], None


def _row(rid: str, ok: bool, reason: str, word: str | None = None) -> dict:
    label, short, red = ROWS[rid]
    return {"id": rid, "label": label, "short": short, "ok": ok, "word": "OK" if ok else (word or red), "reason": reason}


def _unchecked(rid: str, why: str) -> dict:
    r = _row(rid, False, why)
    r["word"] = "Could not check"
    return r


# ---------------------------------------------------------------------------------------------------------------- CMS ---

class CMS:
    """The read side of the site's MCP: schema, the draft document, slug uniqueness, og_audit. One session."""

    def __init__(self, base: str, collection: str, doc_id, mcp: MCP | None = None):
        self.base, self.collection, self.doc_id = base, collection, doc_id
        self.coll_word = collection.title().replace("-", "")
        if mcp is None:
            host = host_of(base)
            token = _token(host)
            if not token:
                raise CouldNotCheck(f"no CMS credential (Keychain mcp-auth:{host})")
            mcp = MCP(mcp_url(base), token, timeout=CHECK_TIMEOUT_S)
        self.mcp = mcp
        self._schema: dict | None = None

    def _call(self, tool: str, args: dict) -> str:
        r = self.mcp.call(tool, args)
        if r["is_error"]:
            raise CouldNotCheck(f"{tool} refused: {r['text'][:160]}")
        return r["text"]

    def schema(self) -> dict:
        """Fields of the collection, from the update tool's input schema (None-safe fallbacks live in MARKDOWN_FIELD)."""
        if self._schema is None:
            tools = {t["name"]: t for t in self.mcp.list_tools()}
            t = tools.get(f"update{self.coll_word}")
            if not t:
                raise CouldNotCheck(f"the site has no update{self.coll_word} tool")
            props = (t.get("inputSchema") or {}).get("properties", {})
            md = next((k for k, v in props.items() if isinstance(v, dict) and 'Markdown for "content"' in (v.get("description") or "")),
                      MARKDOWN_FIELD.get(self.collection))
            meta = (props.get("meta") or {}).get("properties", {})
            self._schema = {"title": "title" in props, "slug": "slug" in props, "markdown": md,
                            "meta_title": "title" in meta, "meta_description": "description" in meta, "meta_image": "image" in meta,
                            "meta": "meta" in props}
        return self._schema

    @staticmethod
    def _json_block(text: str):
        m = re.search(r"```json\n(.*?)\n```", text, re.S)
        return json.loads(m.group(1) if m else text)

    def draft_doc(self) -> dict:
        text = self._call(f"find{self.coll_word}", {"id": self.doc_id, "draft": True, "depth": 0})
        doc = self._json_block(text)
        if isinstance(doc, dict) and "docs" in doc:
            doc = (doc["docs"] or [None])[0]
        if not isinstance(doc, dict) or not doc:
            raise CouldNotCheck(f"document {self.doc_id} not found in {self.collection}")
        return doc

    def slug_owners(self, slug: str) -> list:
        text = self._call(f"find{self.coll_word}", {"where": json.dumps({"slug": {"equals": slug}}), "limit": 5, "depth": 0, "select": {"slug": True}})
        out = []
        for m in re.finditer(r"```json\n(.*?)\n```", text, re.S):
            if not m.group(1).strip():
                continue
            d = json.loads(m.group(1))
            out += d["docs"] if isinstance(d, dict) and "docs" in d else [d]
        return [x.get("id") for x in out if isinstance(x, dict)]

    def og_row(self, slug: str) -> dict | None:
        page = 1
        while page <= 10:
            d = json.loads(self._call("og_audit", {"scope": self.collection, "limit": 100, "page": page}))
            for row in d.get("rows", []):
                if str(row.get("id")) == str(self.doc_id) or row.get("slug") == slug:
                    return row
            if not d.get("hasNext"):
                return None
            page += 1
        raise CouldNotCheck("og_audit: the document was not on the first 1000 rows")

    def accepts_verification(self) -> bool:
        """publishDraft's schema says which collections take `verification` ("Not accepted for posts, pages or services")."""
        tools = {t["name"]: t for t in self.mcp.list_tools()}
        desc = json.dumps(((tools.get("publishDraft") or {}).get("inputSchema") or {}).get("properties", {}).get("verification", {}))
        m = re.search(r"Not accepted for ([\w, ]+?)[.\"]", desc)
        if not m:
            return True
        refused = {w.strip() for w in re.split(r",| and | or ", m.group(1)) if w.strip()}
        return self.collection not in refused


# -------------------------------------------------------------------------------------------------------------- checks ---

def _norm_sentence(s: str) -> str:
    s = re.sub(r"\[([^\]]*)\]\([^)]*\)", r"\1", s)
    return re.sub(r"[^a-z0-9$%]+", " ", s.lower()).strip()


def _sentences(md: str) -> list[str]:
    out = []
    for ln in md.split("\n"):
        s = re.sub(r"^(?:#+\s+|[-*]\s+|\d+\.\s+|>\s*)", "", ln.strip())
        for part in re.split(r"(?<=[.!?])\s+", s):
            n = _norm_sentence(part)
            if len(n) >= 12:
                out.append(n)
    return out


def check_length(rid: str, value, bounds, what: str) -> dict:
    v = (value or "").strip()
    if not v:
        return _row(rid, False, f"{what} is empty.")
    lo, hi = bounds
    if not lo <= len(v) <= hi:
        return _row(rid, False, f"{what} is {len(v)} characters; it should be {lo} to {hi}.", "Not OK")
    return _row(rid, True, f"{len(v)} characters.")


def _internal_url(base: str, target: str) -> str | None:
    if target.startswith(("mailto:", "tel:", "#", "media:", "javascript:")):
        return None
    if target.startswith("/") and not target.startswith("//"):
        return base.rstrip("/") + target
    if urllib.parse.urlparse(target).netloc == urllib.parse.urlparse(base).netloc:
        return target
    return None


def head_status(url: str, timeout: float = LINK_TIMEOUT_S) -> int:
    """HEAD the URL, follow redirects; the final status. A site that refuses HEAD (405) gets one GET."""
    for method in ("HEAD", "GET"):
        req = urllib.request.Request(url, method=method, headers={"User-Agent": "oxanswer-preflight/0.1"})
        try:
            with urllib.request.urlopen(req, timeout=timeout) as r:
                return r.status
        except urllib.error.HTTPError as e:
            if e.code == 405 and method == "HEAD":
                continue
            return e.code
    return 405


def check_links(base: str, md: str) -> dict:
    urls = []
    for t in _LINK_RE.findall(md):
        u = _internal_url(base, t)
        if u and u not in urls:
            urls.append(u)
    if not urls:
        return _row("links", True, "No internal links in the text.")
    bad, results = [], {}

    def probe(u):
        v, err = guarded(lambda: head_status(u), LINK_TIMEOUT_S + 2)
        results[u] = v if err is None else err

    ts = [threading.Thread(target=probe, args=(u,), daemon=True) for u in urls]
    for t in ts:
        t.start()
    for t in ts:
        t.join(LINK_TIMEOUT_S + 4)
    for u in urls:
        r = results.get(u, "could not check: no answer")
        if r != 200:
            bad.append(f"{urllib.parse.urlparse(u).path or u} ({'HTTP ' + str(r) if isinstance(r, int) else r})")
    if bad:
        return _row("links", False, f"{len(bad)} of {len(urls)} links do not answer 200 on the live site: " + ", ".join(bad[:4]) + ".")
    return _row("links", True, f"All {len(urls)} links answer 200 on the live site.")


def check_placeholders(texts: dict[str, str]) -> dict:
    hits = []
    for where, t in texts.items():
        m = PLACEHOLDER_RE.search(re.sub(r"```.*?```", "", t or "", flags=re.S))  # code fences hold JSON arrays, not placeholders
        if m:
            hits.append(f"{where}: {m.group(0)[:40]!r}")
    if hits:
        return _row("placeholders", False, "Placeholder text left in " + "; ".join(hits[:3]) + ".")
    return _row("placeholders", True, "None found in the title, meta tags or body.")


def check_paths(texts: dict[str, str]) -> dict:
    hits = []
    for where, t in texts.items():
        m = LOCAL_PATH_RE.search(t or "")
        if m:
            hits.append(f"{where}: {m.group(0)[:50]}")
    if hits:
        return _row("paths", False, "A local file path is in the " + "; ".join(hits[:3]) + ".")
    return _row("paths", True, "None found.")


def check_jsonld(md: str) -> dict:
    blocks = [a or b for a, b in _JSONLD_RE.findall(md or "") if "@context" in (a or b)]
    if not blocks:
        return _row("jsonld", True, "No structured data in this text.")
    for i, b in enumerate(blocks, 1):
        try:
            d = json.loads(b)
        except json.JSONDecodeError as e:
            return _row("jsonld", False, f"Structured data block {i} is not valid JSON: {e.msg} at character {e.pos}.")
        if not isinstance(d, (dict, list)) or not (d.get("@type") if isinstance(d, dict) else all(isinstance(x, dict) and x.get("@type") for x in d)):
            return _row("jsonld", False, f"Structured data block {i} has no @type.")
    return _row("jsonld", True, f"{len(blocks)} block(s) parse as JSON-LD.")


def check_claims(d: dict, draft_md: str, cms_body: str | None, expected_body: str) -> dict:
    """Reuses the fix stage's records: fixes.json claims and its sentence units. Nothing is re-checked here, and
    nothing the fix stage did not see may be in the CMS draft."""
    from .factcheck import entities, units  # the fix stage's own sentence splitter and hard-entity detector

    claims = d.get("claims", [])
    if d.get("unverified_count") or any(not c.get("verified") for c in claims):
        n = sum(1 for c in claims if not c.get("verified")) or d.get("unverified_count")
        return _row("claims", False, f"{n} claim(s) in the fix stage's record have no source.")
    if d.get("approval", {}).get("state") != "approved":
        return _row("claims", False, "The draft is not approved.")
    import hashlib
    if hashlib.sha256(draft_md.encode()).hexdigest() != d.get("sha256"):
        return _row("claims", False, "The draft file changed after it was fact-checked.")
    no_prov = [c for c in claims if not (c.get("provenance") or {}).get("source_kind") and not c.get("fact_id") and not c.get("source_url")]
    if no_prov:
        return _row("claims", False, f"{len(no_prov)} claim(s) carry no provenance.")
    covered = {c.get("sentence_idx") for c in claims if c.get("verified")}
    loose = [u["plain"] for u in units(draft_md) if u["idx"] not in covered and entities(u["plain"])]
    if loose:
        return _row("claims", False, f"{len(loose)} sentence(s) with hard facts have no verified claim: {loose[0][:70]!r}.")
    if cms_body is not None:
        have, want = set(_sentences(cms_body)), set(_sentences(expected_body))
        extra = sorted(have - want)
        if extra:
            return _row("claims", False, f"The CMS draft has {len(extra)} sentence(s) the fact-check never saw, for example: {extra[0][:80]!r}. Re-check the draft.")
    return _row("claims", True, f"{len(claims)} claims verified; the CMS text matches the fact-checked draft.")


def check_body(title: str, md: str | None) -> dict:
    if not (md or "").strip():
        return _row("body", False, "The body is empty.")
    in_fence, h1 = False, 0
    for ln in md.split("\n"):
        if ln.strip().startswith("```"):
            in_fence = not in_fence
        elif not in_fence and _H1_RE.match(ln):
            h1 += 1
    total = h1 + (1 if (title or "").strip() else 0)
    if total != H1_REQUIRED:
        return _row("body", False, f"The page would have {total} H1 headings; it needs exactly {H1_REQUIRED}"
                    + (" (the title is one, so the body adds none)." if title.strip() else "."), "Not OK")
    return _row("body", True, f"{len(md.split())} words; the title is the one H1.")


def provenance_summary(d: dict) -> tuple[str, str]:
    """(sentence, suggested basis) for the 'What is this based on?' field, from the draft's claim records."""
    kinds: dict[str, int] = {}
    for c in d.get("claims", []):
        if c.get("verified"):
            k = (c.get("provenance") or {}).get("source_kind") or "live_page"
            kinds[k] = kinds.get(k, 0) + 1
    words = {"live_page": "the live site", "owner_docs": "the owner's documents", "owner_statement": "the owner's statements",
             "expert_interview": "the expert interview", "cited_source": "cited public sources", "forum": "community reports"}
    parts = [f"{n} from {words.get(k, k.replace('_', ' '))}" for k, n in sorted(kinds.items(), key=lambda kv: -kv[1])]
    sentence = f"{sum(kinds.values())} verified claims" + (": " + ", ".join(parts) if parts else "")
    basis = "own-experience" if kinds.get("expert_interview") or kinds.get("owner_statement") or kinds.get("owner_docs") else "documented-source"
    return sentence, basis



# --------------------------------------------------------------------------------------------------------------- run ---

def preflight(run_id: str, action_id: str, cms: CMS | None = None) -> dict:
    """Run every applicable check for one applied draft and write runs/<id>/preflight/<action>.json."""
    rd = run_dir(run_id)
    fx = read_json(rd / "fixes.json")
    d = next((x for x in fx["drafts"] if x["action_id"] == action_id), None)
    if d is None:
        raise SystemExit(f"no draft for action {action_id}")
    ap = (d.get("apply") or {})
    rec_path = rd / "apply" / f"{action_id}.json"
    out: dict = {"action_id": action_id, "checked_at": now(), "rows": [], "all_green": False, "collection": None, "doc_id": None}
    if ap.get("status") not in ("drafted", "drafted_no_digest") or not rec_path.exists():
        out["rows"] = [_unchecked("title", f"There is no CMS draft to check (apply status: {ap.get('status') or 'not applied'}).")]
        return _save(rd, run_id, out)
    arec = read_json(rec_path)
    tgt = arec.get("target") or {}
    out["collection"], out["doc_id"], out["base_url"] = tgt.get("collection"), tgt.get("id"), arec["base_url"]
    base = arec["base_url"].rstrip("/")
    draft_md = (rd / d["path"]).read_text()
    _, expected_body = _body_for_cms(draft_md)

    rows: dict[str, dict] = {}
    # --- inputs from the CMS (each one guarded; a failure turns the rows that need it red)
    if cms is None:
        cms, err = guarded(lambda: CMS(base, tgt["collection"], tgt["id"]))
    else:
        err = None
    doc, schema, og, owners, doc_err = None, None, None, None, err
    if cms is not None:
        schema, doc_err = guarded(cms.schema)
        if doc_err is None:
            doc, doc_err = guarded(cms.draft_doc)
        if doc is not None and schema.get("slug") and doc.get("slug"):
            owners, _o_err = guarded(lambda: cms.slug_owners(doc["slug"]))
            if _o_err:
                rows["slug"] = _unchecked("slug", _o_err)
        if doc is not None:
            og, og_err = guarded(lambda: cms.og_row(doc.get("slug") or ""))
            if og_err:
                rows["og_image"] = _unchecked("og_image", og_err)
    if doc is None or schema is None:
        why = doc_err or "could not check: the CMS draft was not read"
        for rid in ("title", "slug", "meta_title", "meta_description", "og_image", "body", "claims"):
            rows[rid] = _unchecked(rid, why)
    else:
        md_field = schema.get("markdown")
        body = doc.get(md_field) if md_field else None
        meta = doc.get("meta") or {}
        if schema["title"]:
            rows["title"] = _row("title", bool((doc.get("title") or "").strip()), "Present." if (doc.get("title") or "").strip() else "The title is empty.")
        if schema["slug"] and "slug" not in rows:
            slug = (doc.get("slug") or "").strip()
            if not slug:
                rows["slug"] = _row("slug", False, "The slug is empty.")
            elif owners is None:
                rows["slug"] = _unchecked("slug", "could not check: slug lookup failed")
            else:
                clash = [o for o in owners if str(o) != str(cms.doc_id)]
                rows["slug"] = _row("slug", not clash, f"/{slug} is used only by this page." if not clash else f"/{slug} is also used by document {clash[0]}.", "Not OK")
        if schema["meta_title"]:
            rows["meta_title"] = check_length("meta_title", meta.get("title"), META_TITLE_LEN, "The meta title")
        if schema["meta_description"]:
            rows["meta_description"] = check_length("meta_description", meta.get("description"), META_DESC_LEN, "The meta description")
        if "og_image" not in rows:
            if meta.get("image"):
                rows["og_image"] = _row("og_image", True, "The share image is set on the page.")
            elif og and og.get("url"):
                rows["og_image"] = _row("og_image", True, "The site serves a share card for this page (og_audit).")
            elif og is None:
                rows["og_image"] = _row("og_image", False, "No share image is set, and the site's og_audit lists published pages only; set meta image in the CMS.")
            else:
                rows["og_image"] = _row("og_image", False, "og_audit lists the page but no share card URL.")
        rows["body"] = check_body(doc.get("title") or "", body)
        rows["claims"] = check_claims(d, draft_md, body, expected_body)
        texts = {"title": doc.get("title") or "", "meta title": meta.get("title") or "", "meta description": meta.get("description") or "", "body": body or ""}
        rows["placeholders"] = check_placeholders(texts)
        rows["paths"] = check_paths(texts)
        rows["jsonld"] = check_jsonld(body or "")
        links, lerr = guarded(lambda: check_links(base, body or ""), CHECK_TIMEOUT_S + 10)
        rows["links"] = links if lerr is None else _unchecked("links", lerr)
    out["rows"] = [rows[r] for r in ROWS if r in rows]
    return _save(rd, run_id, out)


def _save(rd, run_id: str, out: dict) -> dict:
    out["all_green"] = bool(out["rows"]) and all(r["ok"] for r in out["rows"])
    out["red"] = [r["short"] for r in out["rows"] if not r["ok"]]
    try:  # what the reviewer's "What is this based on?" field starts from
        d = next(x for x in read_json(rd / "fixes.json")["drafts"] if x["action_id"] == out["action_id"])
        out["provenance_summary"], out["suggested_basis"] = provenance_summary(d)
    except Exception:
        out["provenance_summary"], out["suggested_basis"] = "", "own-experience"
    write_json(rd / "preflight" / f"{out['action_id']}.json", out)
    trace(run_id, "preflight", "green" if out["all_green"] else "red",
          f"{out['action_id']}: " + ("all rows green" if out["all_green"] else "red: " + ", ".join(out["red"])), f"preflight/{out['action_id']}.json")
    return out


def preflight_run(run_id: str) -> list[dict]:
    """Every drafted, not yet published CMS draft of the run."""
    fx = read_json(run_dir(run_id) / "fixes.json")
    ids = [d["action_id"] for d in fx["drafts"]
           if (d.get("apply") or {}).get("status") in ("drafted", "drafted_no_digest") and not (d.get("apply") or {}).get("published")]
    return [preflight(run_id, a) for a in ids]
