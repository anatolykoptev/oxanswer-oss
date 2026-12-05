"""robots.txt parsing for AI-retrieval bots (RFC 9309 semantics).

Group selection: the group whose user-agent token equals the bot's (case-insensitive) wins;
otherwise the `*` group; otherwise everything is allowed. Inside a group the longest matching
path pattern wins, Allow wins a tie. `*` and `$` are supported in patterns.
"""
from __future__ import annotations

import re
from dataclasses import dataclass, field

# Retrieval/answer-engine bots. role = what the bot does for answer engines.
AI_BOTS: dict[str, str] = {
    "OAI-SearchBot": "ChatGPT search index",
    "ChatGPT-User": "ChatGPT live fetch for a user question",
    "GPTBot": "OpenAI training crawler",
    "Claude-SearchBot": "Claude search index",
    "Claude-User": "Claude live fetch for a user question",
    "ClaudeBot": "Anthropic training crawler",
    "PerplexityBot": "Perplexity search index",
    "Perplexity-User": "Perplexity live fetch for a user question",
    "Google-Extended": "Gemini/Vertex training + grounding opt-out token",
    "Bingbot": "Bing index (ChatGPT search leans on Bing)",
}


@dataclass
class Group:
    agents: list[str] = field(default_factory=list)
    rules: list[tuple[str, str]] = field(default_factory=list)  # (allow|disallow, pattern)


def parse(text: str) -> list[Group]:
    groups: list[Group] = []
    cur: Group | None = None
    last_was_agent = False
    for raw in text.splitlines():
        line = raw.split("#", 1)[0].strip()
        if not line or ":" not in line:
            continue
        key, _, val = line.partition(":")
        key, val = key.strip().lower(), val.strip()
        if key == "user-agent":
            if cur is None or not last_was_agent:
                cur = Group()
                groups.append(cur)
            cur.agents.append(val.lower())
            last_was_agent = True
        elif key in ("allow", "disallow"):
            last_was_agent = False
            if cur is not None:
                cur.rules.append((key, val))
        else:  # sitemap, crawl-delay, host...
            last_was_agent = False
    return groups


def _pattern_to_re(pat: str) -> re.Pattern[str]:
    anchored = pat.endswith("$")
    if anchored:
        pat = pat[:-1]
    body = "".join(".*" if ch == "*" else re.escape(ch) for ch in pat)
    return re.compile("^" + body + ("$" if anchored else ""))


def select_group(groups: list[Group], bot: str) -> tuple[Group | None, str]:
    b = bot.lower()
    exact = [g for g in groups if b in g.agents]
    if exact:
        merged = Group(agents=[b], rules=[r for g in exact for r in g.rules])
        return merged, bot
    star = [g for g in groups if "*" in g.agents]
    if star:
        merged = Group(agents=["*"], rules=[r for g in star for r in g.rules])
        return merged, "*"
    return None, "none"


def is_allowed(groups: list[Group], bot: str, path: str = "/") -> tuple[bool, str]:
    """Return (allowed, matched_rule_description)."""
    group, via = select_group(groups, bot)
    if group is None:
        return True, "no robots group for this bot -> allowed"
    best: tuple[int, str, str] | None = None  # (len, kind, pattern)
    for kind, pat in group.rules:
        if pat == "":
            continue  # empty Disallow = allow all; empty Allow = no-op
        if _pattern_to_re(pat).match(path):
            cand = (len(pat), kind, pat)
            if best is None or cand[0] > best[0] or (cand[0] == best[0] and kind == "allow"):
                best = cand
    if best is None:
        return True, f"group '{via}': no rule matches {path} -> allowed"
    return best[1] == "allow", f"group '{via}': {best[1].capitalize()}: {best[2]}"


def evaluate(text: str | None, paths: list[str] | None = None) -> dict:
    """Map every AI bot to allowed|blocked|unknown. `text=None` -> robots.txt unreachable -> unknown.

    A bot is `blocked` when the site root is disallowed, `allowed` otherwise. `partial` paths
    (a key page blocked while the root is open) are listed in `details[bot].blocked_paths`.
    """
    paths = paths or ["/"]
    out: dict[str, str] = {}
    details: dict[str, dict] = {}
    if text is None:
        return {"status": {b: "unknown" for b in AI_BOTS}, "details": {}}
    groups = parse(text)
    for bot in AI_BOTS:
        root_ok, why = is_allowed(groups, bot, "/")
        blocked_paths = [p for p in paths if p != "/" and not is_allowed(groups, bot, p)[0]]
        out[bot] = "allowed" if root_ok else "blocked"
        details[bot] = {"rule": why, "blocked_paths": blocked_paths, "role": AI_BOTS[bot]}
    return {"status": out, "details": details}


def sitemaps(text: str | None) -> list[str]:
    if not text:
        return []
    return [m.group(1).strip() for m in re.finditer(r"(?im)^\s*sitemap\s*:\s*(\S+)", text)]
