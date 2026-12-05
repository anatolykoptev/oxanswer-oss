# Review: Get listed on visitsacramento.com

- action: `act-12` (listing)  status: **ready**  approval: **pending**
- draft: `drafts/act-12.md`  sha256: `80e24f2493190615`
- claims: 16 checked, 0 unverified; 7 caught in the first draft and cut or rewritten
- proposed page: `oxdrum-visit-sacramento-listing`  target to extend: new page

## Draft

OxDrum organizes and produces events. We work with a production team that sets up, runs and strikes the sound, lighting, stage and power, and we bring the equipment. For outdoor sites without power, we bring generators and plan the power around your location. An OxDrum lead is on site while our crew works.

For Organize it all, our fee is 15% of the total event budget, and the budget includes production. Your quote lists vendor costs, production and our fee as separate lines.

Event insurance is active. We issue a certificate of insurance (COI) for each venue. We plan load-in the day before, as standard.

To get a quote, email hello@oxdrum.com.

## Claims and evidence

| verdict | claim | evidence | note |
|---|---|---|---|
| verified | OxDrum organizes events. | `owner:events` ~/src/oxdrum-site/docs/plans/2026-12-01-oxdrum-v1.md section 1 | Owner states OxDrum organizes and produces events. |
| verified | OxDrum produces events. | `owner:events` ~/src/oxdrum-site/docs/plans/2026-12-01-oxdrum-v1.md section 1 | Owner states OxDrum organizes and produces events. |
| verified | OxDrum works with a production team that sets up the sound, lighting, stage and power. | `owner:production-team` ~/src/oxdrum-site/docs/COPY.md#Conventions (Equipment wording, owner 2026-12-02) | Production team sets up sound, lighting, stage and power. |
| verified | OxDrum's production team runs the sound, lighting, stage and power during the event. | `owner:production-team` ~/src/oxdrum-site/docs/COPY.md#Conventions (Equipment wording, owner 2026-12-02) | Team sets up, runs and strikes these elements. |
| verified | OxDrum's production team strikes the sound, lighting, stage and power after the event. | `owner:production-team` ~/src/oxdrum-site/docs/COPY.md#Conventions (Equipment wording, owner 2026-12-02) | Team explicitly sets up, runs and strikes; striking follows the event. |
| verified | OxDrum brings the equipment. | `owner:production-team` ~/src/oxdrum-site/docs/COPY.md#Conventions (Equipment wording, owner 2026-12-02) | Production team supplies the equipment; OxDrum brings and sets it up. |
| verified | For outdoor sites without power, OxDrum brings generators. | `page:services-gear-and-crew:6` https://oxdrum.com/services/gear-and-crew | Site says it brings generators for outdoor sites without power. |
| verified | For outdoor sites without power, OxDrum plans the power around the client's location. | `page:faq:16` https://oxdrum.com/faq | Evidence says OxDrum plans power around the client's site. |
| verified | An OxDrum lead is on site while the OxDrum crew works. | `owner:on-site` ~/src/oxdrum-site/docs/COPY.md#Conventions (Proof strip) | An OxDrum lead is on site from load-in to teardown, every event, so during crew work. |
| verified | For the Organize it all service, OxDrum's fee is 15% of the total event budget. | `owner:fee` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT, Organize it all) | Owner states the fee is 15% of total event budget for Organize it all. |
| verified | For the Organize it all service, the event budget includes production. | `owner:fee` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT, Organize it all) | Owner says the budget includes our production. |
| verified | OxDrum's quote lists vendor costs, production and OxDrum's fee as separate lines. | `owner:fee-lines` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT) | Owner states the quote lists vendor costs, production and fee as separate lines. |
| verified | OxDrum's event insurance is active. | `site:coiStatement` https://oxdrum.com/ | Stated directly: event insurance is active. |
| verified | OxDrum issues a certificate of insurance (COI) for each venue. | `site:coiStatement` https://oxdrum.com/ | Stated directly that a COI is issued for each venue. |
| verified | OxDrum plans load-in the day before the event as standard. | `owner:load-in` ~/src/oxdrum-site/docs/COPY.md#Conventions (Load-in, owner 2026-12-02) | Load-in planned the day before opening as standard; the claim's 'event' is a close paraphrase of opening. |
| verified | OxDrum's email address for quotes is hello@oxdrum.com. | `owner:contact` ~/src/oxdrum-site/docs/COPY.md#Conventions (Facts block) | Owner says to email hello@oxdrum.com to book via quote. |

## Caught by the fact-checker in the first draft (not in the final page)

| verdict | claim | why |
|---|---|---|
| no_evidence | OxDrum brings the equipment to the client's event site. | Evidence says OxDrum brings and sets up equipment, but never states delivery to the client's site explicitly. |
| no_evidence | OxDrum's pricing is simple. | No evidence characterizes OxDrum's pricing as simple; 'simple program' refers to event scope, not pricing. |
| contradicted | OxDrum's fee is 15% of the total event budget. | The 15% fee applies only to Organize it all, not to OxDrum's fee generally. |
| no_evidence | The separate lines in OxDrum's quote let clients see what each part covers. | Separate lines are stated, but the purpose of letting clients see what each covers is not stated. |
| no_evidence | OxDrum publishes venue guides. | Venue pages exist, but nothing says OxDrum publishes 'venue guides'. |
| no_evidence | OxDrum's venue guides include addresses, capacities and venue procedures. | Venue pages show addresses and some procedures, but no mention of guides or capacities. |
| no_evidence | OxDrum's venue guides cover venues in San Francisco, Oakland, Richmond and Napa. | SF, Richmond, Napa venues shown; no Oakland venue, and 'guides' unconfirmed. |

## Questions for the client (facts that would complete this page)

- Which kinds of events should the listing name (for example corporate, wedding, festival)? I kept it to "events" because the facts don't list them.
- Is there a phone number or a website address you want shown in the listing?
- How is the fee set for Production only events, and does the 15% apply to it?

## AI-tell scan

clean

Nothing here is published. Approve with: `oxanswer approve 20261204-1249-oxdrum act-12 --by <name>`
