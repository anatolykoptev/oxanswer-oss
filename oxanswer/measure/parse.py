"""Turn an AI answer into the list of businesses it names (Anthropic, model per common/models.py, JSON-schema
structured output) and decide whether the target is among them (deterministic match on name and domain)."""
from __future__ import annotations

import difflib
import hashlib
import json
import re
import time
from pathlib import Path

import anthropic

from oxanswer.common import anthropic_key, llm_log, local_llm, models

PARSE_MODEL = models.tag("parse")  # "provider:model"; part of the cache key

SCHEMA = {
    "type": "object",
    "additionalProperties": False,
    "properties": {"businesses": {"type": "array", "items": {
        "type": "object",
        "additionalProperties": False,
        "properties": {
            "name": {"type": "string", "description": "Business name as written in the answer"},
            "domain": {"type": ["string", "null"], "description": "Its website domain if the answer gives one, else null"},
        },
        "required": ["name", "domain"],
    }}},
    "required": ["businesses"],
}

SYSTEM = (
    "You extract named service businesses from an AI assistant's answer to a local-service question. "
    "List every specific business, shop, dealer or practitioner the answer presents as an option the "
    "user could hire or visit, in order of first appearance. Include dealerships and individuals who "
    "trade under a name. Do NOT list: car brands or models (Volvo, Polestar), software or tools (diagnostic software, scan tools), "
    "generic categories ('independent shops'), review sites, directories, forums or marketplaces "
    "(Yelp, Reddit, Google Maps), or businesses mentioned only as examples of what to avoid. "
    "Use one entry per business even if named several times; keep the name as the answer writes it. "
    "Return an empty list if the answer names no specific business."
)


def norm(s: str) -> str:
    """Lowercase alphanumerics only: 'Acme Garage' -> 'acmegarage'."""
    return re.sub(r"[^a-z0-9]+", "", s.lower())


def root_domain(d: str | None) -> str:
    d = (d or "").lower().strip().removeprefix("https://").removeprefix("http://").split("/")[0]
    return d.removeprefix("www.")


def name_key(name: str) -> str:
    """Canonical identity of a business name: case, punctuation, '&' vs 'and' and a trailing
    '(alias)' do not matter ('Stage, Lights & Sound (SLS)' == 'Stage Lights and Sound')."""
    s = re.sub(r"\([^)]*\)", " ", name.lower().replace("&", " and "))
    return re.sub(r"[^a-z0-9]+", "", s)


def competitor_key(b: dict) -> str:
    """Name identity of one extracted business; businesses sharing a domain are merged on top of
    this in stats._competitors."""
    return name_key(b["name"]) or root_domain(b.get("domain"))


def target_names(biz: dict) -> list[str]:
    """Normalised name forms of the target: name, aliases, domain ('acme', 'acmegarage', ...)."""
    forms = [biz["name"], *biz.get("aliases", []), root_domain(biz["domain"])]
    return sorted({norm(f) for f in forms if len(norm(f)) >= 4})


def is_target(b: dict, biz: dict) -> bool:
    """Exact or fuzzy match of one extracted business against the target's name, aliases and domain."""
    if root_domain(b.get("domain")) == root_domain(biz["domain"]):
        return True
    n = norm(b["name"])
    return any(n == t or difflib.SequenceMatcher(None, n, t).ratio() >= 0.85 for t in target_names(biz))


def text_mentions_target(text: str, biz: dict) -> bool:
    """Backstop for an extractor miss: a name, alias or the domain appears verbatim in the answer
    (spacing and hyphens ignored, so 'Ac Me', 'Ac-Me' and 'AcMe' all count)."""
    flat = norm(text)
    return any(t in flat for t in target_names(biz))


def locate_target(brands: list[dict], text: str, biz: dict):
    """-> (target_named, target_rank 1-based or None)."""
    for i, b in enumerate(brands, 1):
        if is_target(b, biz):
            return True, i
    return text_mentions_target(text, biz), None


# Parse tags older runs were cached under, before the key carried "provider:model".
LEGACY_PARSE_TAGS = ("claude-sonnet-5-5",)


def _parse_path(text: str, query: str, cache_dir: Path, tag: str | None = None) -> Path:
    key = hashlib.sha256(f"{tag or models.tag('parse')}\n{query}\n{text}".encode()).hexdigest()[:16]
    return cache_dir / f"parse-{key}.json"


def cached_brands(text: str, query: str, cache_dir: Path) -> dict | None:
    """The cached extraction for (query, answer text) under the current or a legacy tag, or None.
    Never calls a model."""
    for tag in (None, *LEGACY_PARSE_TAGS):
        path = _parse_path(text, query, cache_dir, tag)
        if path.exists():
            return {**json.loads(path.read_text()), "cached": True}
    return None


def extract_brands(text: str, query: str, cache_dir: Path, client: anthropic.Anthropic | None = None) -> dict:
    """-> {brands:[{name, domain}], usage:{...}, cached:bool}. Cached by (query, answer text)."""
    path = _parse_path(text, query, cache_dir)
    if path.exists():
        hit = json.loads(path.read_text())
        llm_log.record("parse", *models.spec("parse"), hit.get("usage", {}).get("input_tokens", 0),
                       hit.get("usage", {}).get("output_tokens", 0), 0, 0.0, True)
        return {**hit, "cached": True}
    t0 = time.monotonic()
    prompt = f"Question: {query}\n\nAnswer:\n{text}"
    if models.provider("parse") == "local":
        raw, u = local_llm.chat("parse", SYSTEM, prompt, 2000, schema=SCHEMA, name="parse")
        out = {"brands": json.loads(raw)["businesses"], "usage": {"input_tokens": u["in"], "output_tokens": u["out"]}}
    else:
        client = client or anthropic.Anthropic(api_key=anthropic_key())
        msg = client.messages.create(
            model=models.model("parse"), max_tokens=2000, system=SYSTEM,
            output_config={"format": {"type": "json_schema", "schema": SCHEMA}},
            messages=[{"role": "user", "content": prompt}],
        )
        out = {"brands": json.loads(next(b.text for b in msg.content if b.type == "text"))["businesses"],
               "usage": {"input_tokens": msg.usage.input_tokens, "output_tokens": msg.usage.output_tokens}}
    if models.provider("parse") == "anthropic":  # local calls are recorded by the transport
        u = out["usage"]
        llm_log.record("parse", "anthropic", models.model("parse"), u["input_tokens"], u["output_tokens"],
                       int((time.monotonic() - t0) * 1000), models.cost("anthropic", models.model("parse"), u["input_tokens"], u["output_tokens"]), False)
    cache_dir.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(out, ensure_ascii=False))
    return {**out, "cached": False}
