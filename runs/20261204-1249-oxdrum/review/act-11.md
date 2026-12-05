# Review: Get listed on linkedin.com

- action: `act-11` (listing)  status: **ready**  approval: **pending**
- draft: `drafts/act-11.md`  sha256: `5370b13b356c7a00`
- claims: 15 checked, 0 unverified; 1 caught in the first draft and cut or rewritten
- proposed page: `oxdrum-linkedin-listing`  target to extend: new page

## Draft

OxDrum organizes and produces events in the San Francisco Bay Area, including community events and galas. Our production team sets up, runs and strikes the sound, lighting, stage and power, and an OxDrum lead is on site. We bring the sound, lighting, stage and generators, and we plan the power around your site. We plan load-in the day before, as standard.

For Organize it all, our fee is 15% of the total event budget, and the budget includes production. Your quote lists vendor costs, production and our fee as separate lines.

Event insurance is active. We issue a certificate of insurance (COI) for each venue.

To get a quote, email hello@oxdrum.com.

## Claims and evidence

| verdict | claim | evidence | note |
|---|---|---|---|
| verified | OxDrum organizes and produces events in the San Francisco Bay Area. | `page:areas:2` https://oxdrum.com/areas | Organizes/produces events; based in the Bay Area and works there. Stated directly. |
| verified | OxDrum's events include community events and galas. | `page:home:19` https://oxdrum.com/ | Site says community events and galas are welcome. Claim is of scope, not past events. |
| verified | OxDrum's production team sets up the sound, lighting, stage and power. | `page:services-gear-and-crew:4` https://oxdrum.com/services/gear-and-crew | Production team sets up sound, lighting, stage and power. |
| verified | OxDrum's production team runs the sound, lighting, stage and power. | `page:services-gear-and-crew:4` https://oxdrum.com/services/gear-and-crew | Team sets up, runs and strikes; 'runs' stated directly. |
| verified | OxDrum's production team strikes the sound, lighting, stage and power. | `page:services-gear-and-crew:4` https://oxdrum.com/services/gear-and-crew | 'Strikes' explicitly stated for the production team. |
| verified | An OxDrum lead is on site at events. | `owner:on-site` ~/src/oxdrum-site/docs/COPY.md#Conventions (Proof strip) | An OxDrum lead is on site every event, load-in to teardown. |
| verified | OxDrum brings the sound, lighting, stage and generators to events. | `owner:we-bring` ~/src/oxdrum-site/docs/COPY.md#Conventions (Equipment wording) | Owner states 'We bring the sound, lighting, stage and generators.' |
| verified | OxDrum plans the power around the client's site. | `page:services-gear-and-crew:7` https://oxdrum.com/services/gear-and-crew | Site states 'We plan the power around your site.' |
| verified | OxDrum plans load-in the day before the event as standard. | `owner:load-in` ~/src/oxdrum-site/docs/COPY.md#Conventions (Load-in, owner 2026-12-02) | Evidence states load-in is planned for the day before opening as standard. |
| verified | For the Organize it all service, OxDrum's fee is 15% of the total event budget. | `owner:fee` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT, Organize it all) | Owner states the fee is 15% of total event budget for Organize it all. |
| verified | For the Organize it all service, the event budget includes production. | `owner:fee` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT, Organize it all) | Owner says the budget includes OxDrum's production. |
| verified | OxDrum's quote lists vendor costs, production and OxDrum's fee as separate lines. | `owner:fee-lines` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT) | Owner states the quote lists vendor costs, production and fee as separate lines. |
| verified | OxDrum's event insurance is active. | `site:coiStatement` https://oxdrum.com/ | Stated directly: event insurance is active. |
| verified | OxDrum issues a certificate of insurance (COI) for each venue. | `site:coiStatement` https://oxdrum.com/ | Stated directly: a COI is issued for each venue. |
| verified | OxDrum's email address for quotes is hello@oxdrum.com. | `owner:contact` ~/src/oxdrum-site/docs/COPY.md#Conventions (Facts block) | Owner says to email hello@oxdrum.com for booking via quote. |

## Caught by the fact-checker in the first draft (not in the final page)

| verdict | claim | why |
|---|---|---|
| no_evidence | OxDrum's quote format lets the client see where each dollar goes. | Evidence says a person sends a quote based on date, guests, hours, crew, distance; nothing about itemized dollar breakdown. |

## Questions for the client (facts that would complete this page)

- How is the fee set for Production only events?

## AI-tell scan

clean

Nothing here is published. Approve with: `oxanswer approve 20261204-1249-oxdrum act-11 --by <name>`
