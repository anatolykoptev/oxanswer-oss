"""Facts the owner has stated in writing (read-only docs), curated per business.

Priority is always the live site first; these add what the owner decided and the site may not yet say.
Every line is a verbatim or near-verbatim quote of the source doc (path + section in source_url).
Facts of kind "limit" say what must NOT be claimed; the writer never prints them, the verifier uses them
to mark a claim contradicted. Unknown facts (minimum fee, phone, gear list, rate card, past events) are
deliberately absent: an absent fact can never support a sentence.
"""
from __future__ import annotations

COPY = "~/src/oxdrum-site/docs/COPY.md#Conventions"
PLAN = "~/src/oxdrum-site/docs/plans/2026-12-01-oxdrum-v1.md"

OXDRUM = [
    ("owner:fee", "For Organize it all (event management), our fee is 15% of the total event budget, and the budget includes our production.", COPY + " (BILLING_TEXT, Organize it all)", "owner"),
    ("owner:fee-lines", "The quote lists vendor costs, production and the fee as separate lines.", COPY + " (BILLING_TEXT)", "owner"),
    ("owner:production-team", "OxDrum works with a production team that sets up, runs and strikes the sound, lighting, stage and power and supplies the equipment. OxDrum delivers every event through this team.", COPY + " (Equipment wording, owner 2026-12-02)", "owner"),
    ("owner:we-bring", "We bring the sound, lighting, stage and generators.", COPY + " (Equipment wording)", "owner"),
    ("owner:setup", "OxDrum sets up everything it brings (sound, lighting, stage, power) for every event, in every mode.", COPY + " (Load-in)", "owner"),
    ("owner:load-in", "We plan load-in the day before opening, as standard. This is the standard plan, not a guarantee for every event.", COPY + " (Load-in, owner 2026-12-02)", "owner"),
    ("owner:insurance", "Event insurance is active. We issue a certificate of insurance (COI) for each venue.", COPY + " (Insurance, owner 2026-12-02)", "owner"),
    ("owner:on-site", "An OxDrum lead is on site from load-in to teardown, every event.", COPY + " (Proof strip)", "owner"),
    ("owner:area", "OxDrum works in the Bay Area, Sacramento and down to Los Angeles.", COPY + " (Facts block)", "owner"),
    ("owner:contact", "Book through the quote form at oxdrum.com/quote, or email hello@oxdrum.com.", COPY + " (Facts block)", "owner"),
    ("owner:founder", "Anatoly Koptev, Founder, leads OxDrum.", PLAN + " section 8", "owner"),
    ("owner:scope-vendors", "Venue, catering, talent and permits are sourced and managed through vendors. Sound, lighting, stage and power are delivered by OxDrum through its production team.", PLAN + " section 8 (scope of organize it all)", "owner"),
    ("owner:mode-organize", "Organize it all fits when you have a date and a budget, and no venue or vendors yet.", COPY + " (decision rule)", "owner"),
    ("owner:mode-production", "Production only fits when you have a booked venue and your own vendors, and you need sound, lighting, stage and power.", COPY + " (decision rule)", "owner"),
    ("owner:mode-gear", "Gear and crew fits when you have one room and a simple program.", COPY + " (decision rule)", "owner"),
    ("owner:events", "OxDrum organizes and produces corporate events, festivals and private celebrations.", PLAN + " section 1", "owner"),
    ("limit:fee-scope", "LIMIT: the 15% fee belongs to Organize it all (event management) only. Production only and Gear and crew have no price yet: never state a price, a percentage or a range for them.", COPY + " (Organize it all price line; From-prices are unfilled slots)", "limit"),
    ("limit:no-history", "LIMIT: OxDrum has no past events to cite. Copy states what OxDrum can do, never what it has done: no event counts, clients, recent events, portfolio or track record.", PLAN + " section 2 (proof plan)", "limit"),
    ("limit:no-own-gear", "LIMIT: OxDrum does not own the equipment; its production team supplies it. Never claim OxDrum owns gear, a rig or generators, or that it is not a rental.", COPY + " (Equipment wording)", "limit"),
    ("limit:partner", "LIMIT: the production partner is never named and its record is never claimed as OxDrum's.", COPY, "limit"),
    ("limit:unknowns", "LIMIT: the minimum fee, a phone number, package prices, a gear list and a rate card are not yet decided; they stay off the page.", PLAN + " section 8 (still open)", "limit"),
]


def owner_facts(base: str) -> list[tuple[str, str, str, str]]:
    if "oxdrum" in base:
        return OXDRUM
    return []
