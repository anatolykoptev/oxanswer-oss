"""Per-business content rules, enforced deterministically on every sentence (and on the diagnosis actions).

A company's rules live in its record, `runs/companies/<domain>/company.json`, block `rules` (one place, read at run
time by the brief's domain; see common.run.company_rules):

    scope          {terms, allow, label}      topics ruled out (scope.py)
    regex_rules    [{name, pattern, msg, unless_in_facts, block_action}]   the owner's wording rules
    writer_notes   the voice and hard rules given to the writer
    content_rules  what the diagnosis must not propose (diagnose/run.py)
    schema_type    JSON-LD business type (default LocalBusiness)
    planning_doc   a read-only page map the diagnosis aligns to
    no_em_dash     zero em dashes allowed
    partner        {env, doc, regex, rule_name, msg}  a name that must never appear, read at run time, never stored

No record means generic rules. A rule hit makes a claim unverified no matter what the LLM verifier says: rules are the
owner's words.
"""
from __future__ import annotations

import os
import re
from dataclasses import dataclass, field

from oxanswer.common.run import company_rules, domain_of

from .scope import Scope


@dataclass
class Rule:
    name: str
    rx: re.Pattern
    msg: str
    unless_in_facts: bool = False   # a hit is excused when the matched text is in the facts (e.g. a real brand)
    block_action: bool = False      # also blocks a diagnosis action whose title/job matches


def R(name, pattern, msg, **kw):
    return Rule(name, re.compile(pattern, re.I), msg, **kw)


# the one rule every business gets: an unfilled owner slot means an unknown fact must stay absent
OWNER_SLOT = R("owner-slot", r"\[[^\]]*(?:—|-)\s*owner\]|\[(?:MIN FEE|PHONE|FROM \$|HOURS QUALIFIER|MODE THRESHOLDS|WORKED EXAMPLE)[^\]]*\]",
               "an unfilled owner slot: an unknown fact must stay absent")


@dataclass
class RuleSet:
    name: str
    rules: list[Rule] = field(default_factory=list)
    scope: Scope | None = None   # the company's scope guard
    writer_notes: str = ""
    no_em_dash: bool = False
    schema_type: str = "LocalBusiness"
    partner_names: list[str] = field(default_factory=list)

    def hits(self, text: str, facts_blob: str = "") -> list[str]:
        out = []
        t = text or ""
        if self.scope:
            out += [f"scope term '{h}' ({self.scope.label})" for h in self.scope.hits(t)]
        for r in self.rules:
            for m in r.rx.finditer(t):
                if r.unless_in_facts and m.group(0).lower() in facts_blob:
                    continue
                out.append(f"{r.name}: {r.msg} ('{m.group(0).strip()[:40]}')")
                break
        return out

    def block_reason(self, *texts: str) -> str | None:
        t = " ".join(x for x in texts if x)
        hits = []
        if self.scope:
            hits += [f"scope term '{h}'" for h in self.scope.hits(t)]
        for r in self.rules:
            if r.block_action and (m := r.rx.search(t)):
                hits.append(f"{r.name} ('{m.group(0).strip()[:40]}')")
        return ("out of client rules: " + "; ".join(hits)) if hits else None


def partner_names(partner: dict | None) -> list[str]:
    """A name that must never be printed is not stored in this repo: it is read at run time from the env var the record
    names (comma list) or, failing that, from the owner's doc by the record's regex."""
    if not partner:
        return []
    names = [n.strip() for n in os.environ.get(partner.get("env", ""), "").split(",") if n.strip()]
    if not names and partner.get("doc") and partner.get("regex"):
        try:
            names = re.findall(partner["regex"], open(os.path.expanduser(partner["doc"])).read())
        except OSError:
            names = []
    return names


def ruleset_for(brief: dict, base: str = "") -> RuleSet:
    """The rules of the brief's company, from its record (by the brief's domain, else the site being fixed)."""
    domain = domain_of((brief.get("business") or {}).get("domain") or base)
    block = company_rules(domain)
    if not block:
        return RuleSet("generic", [OWNER_SLOT])
    rules = [R(r["name"], r["pattern"], r["msg"], unless_in_facts=r.get("unless_in_facts", False), block_action=r.get("block_action", False))
             for r in block.get("regex_rules") or []]
    p = block.get("partner")
    names = partner_names(p)
    if names:
        rules.append(R(p.get("rule_name", "partner-named-by-name"), r"\b(?:" + "|".join(re.escape(n) for n in names) + r")\b",
                       p.get("msg", "names a partner that must stay unnamed"), block_action=True))
    return RuleSet(domain, rules, scope=Scope.from_config(block.get("scope")), writer_notes=block.get("writer_notes") or "",
                   no_em_dash=bool(block.get("no_em_dash")), partner_names=names,
                   schema_type=block.get("schema_type") or "LocalBusiness")
