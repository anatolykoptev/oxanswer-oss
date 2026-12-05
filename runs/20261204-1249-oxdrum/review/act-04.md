# Review: Extend /services/event-production: outdoor stage and power, Bay Area and Sacramento

- action: `act-04` (extend)  status: **needs_facts**  approval: **pending**
- draft: `drafts/act-04.md`  sha256: `8f9e7a1548c6f3ce`
- claims: 43 checked, 0 unverified; 3 caught in the first draft and cut or rewritten
- proposed page: `event-production`  target to extend: https://oxdrum.com/services/event-production

## Before -> After

```diff
--- live page
+++ draft
@@ -1,4 +1,6 @@
-Production only
+# Outdoor stage and power for events in the Bay Area and Sacramento
 
-Sound, lighting, stage and power for your event
+Production only: you have the venue and the vendors, and we bring the sound, lighting, stage and generators. We are based in the Bay Area and also work in Sacramento and down to Los Angeles. Our production team sets up, runs and strikes the production. A person at OxDrum sends the quote.
+
+## Sound, lighting, stage and power for your event
 
@@ -6,15 +8,23 @@
 
-The production scope
+## Who supplies an outdoor stage and generators in the Bay Area?
 
-Sound. Speakers, mics and a mixer, run by an operator.
+We do, through our production team. We bring the stage, sound, lighting and power for outdoor and indoor festivals and multi-stage weekends. Our crew sets up, runs and strikes all of it. The Bay Area is our home base. See [From the Bay Area down to Los Angeles](https://oxdrum.com/areas) for the full area.
 
-Lighting. Room, stage and dance floor lighting, set to your venue and program.
+## Do you produce events in Sacramento?
 
-Stage. A platform for speakers, bands and award moments, built to your space.
+Yes. We are based in the Bay Area and work in Sacramento. Distance is one of the inputs to the quote.
 
-Power. Generators and distribution for outdoor and indoor sites.
+## When should I pick Production only for an outdoor site?
 
-Crew. Our production team loads in, runs it and clears it.
+Pick Production only when you have a booked venue and your own vendors, or when the build is a main stage, an outdoor site or a multi-day run. For festivals, see [Stages, sound, light and power, ready for the gate](https://oxdrum.com/events/festivals).
 
-Plan around the venue
+## The production scope
+
+- Sound. Speakers, mics and a mixer, run by an operator.
+- Lighting. Room, stage and dance floor lighting, set to your venue and program.
+- Stage. A platform for speakers, bands and award moments, built to your space.
+- Power. Generators and distribution for outdoor and indoor sites.
+- Crew. Our production team loads in, runs it and clears it.
+
+## Plan around the venue
 
@@ -22,13 +32,16 @@
 
-For planners and producers who bring their own plan
+Venues set their own power terms. At the Palace of Fine Arts Theatre, for example, the house supplies a 400 amp three phase company switch at stage left. See [Venues and what they require of production](https://oxdrum.com/venues).
 
-Corporate planners with a booked venue.
+Event insurance is active. We issue a certificate of insurance (COI) for each venue.
 
-Festival producers with a site, a team and a bill of stages.
+## For planners and producers who bring their own plan
 
-Is this the right mode?
+- Corporate planners with a booked venue.
+- Festival producers with a site, a team and a bill of stages.
 
-Production only fits when you have a booked venue and your own vendors. With no venue or vendors yet, look at Organize it all. With one room and a simple program, look at Gear and crew.
+## Is this the right mode?
 
-What's the difference between Production only and Gear and crew?
+Production only fits when you have a booked venue and your own vendors. With no venue or vendors yet, look at [Organize it all](https://oxdrum.com/services/organize-it-all). With one room and a simple program, look at [Gear and crew](https://oxdrum.com/services/gear-and-crew).
+
+## What's the difference between Production only and Gear and crew?
 
@@ -36,6 +49,20 @@
 
-Who sets the price?
+## Who sets the price?
 
-A person at OxDrum sends the quote, from your date, guests, hours, crew and distance.
+A person at OxDrum sends the quote, from your date, guests, hours, crew and distance. The quote lists vendor costs, production and the fee as separate lines.
 
-Tell us the venue and the date.
+## Facts
+
+- Price: the quote lists vendor costs, production and the fee as separate lines.
+- Service area: the whole Bay Area, Sacramento and down to and including Los Angeles.
+- Insurance: event insurance is active. We issue a certificate of insurance (COI) for each venue.
+- How to book: email hello@oxdrum.com.
+
+## Related
+
+- [From the Bay Area down to Los Angeles](https://oxdrum.com/areas)
+- [Stages, sound, light and power, ready for the gate](https://oxdrum.com/events/festivals)
+- [Venues and what they require of production](https://oxdrum.com/venues)
+- [Gear and crew](https://oxdrum.com/services/gear-and-crew)
+- [Organize it all](https://oxdrum.com/services/organize-it-all)
+- [From your date to the last cable](https://oxdrum.com/how-it-works)
```

## Claims and evidence

| verdict | claim | evidence | note |
|---|---|---|---|
| verified | OxDrum's Production only service is for clients who already have the venue and the vendors. | `owner:mode-production` ~/src/oxdrum-site/docs/COPY.md#Conventions (decision rule) | Production only fits clients with a booked venue and their own vendors. |
| verified | OxDrum brings the sound, lighting, stage and generators for Production only. | `owner:we-bring` ~/src/oxdrum-site/docs/COPY.md#Conventions (Equipment wording) | Owner says OxDrum brings sound, lighting, stage and generators; Production only covers sound, lighting, stage, power in every mode. |
| verified | OxDrum is based in the Bay Area. | `page:areas:2` https://oxdrum.com/areas | The areas page states OxDrum is based in the Bay Area. |
| verified | OxDrum also works in Sacramento. | `owner:area` ~/src/oxdrum-site/docs/COPY.md#Conventions (Facts block) | Owner states OxDrum works in Sacramento. |
| verified | OxDrum also works down to Los Angeles. | `owner:area` ~/src/oxdrum-site/docs/COPY.md#Conventions (Facts block) | Owner and site state work down to and including Los Angeles. |
| verified | OxDrum's production team sets up the production. | `owner:production-team` ~/src/oxdrum-site/docs/COPY.md#Conventions (Equipment wording, owner 2026-12-02) | The production team sets up the sound, lighting, stage and power. |
| verified | OxDrum's production team runs the production. | `owner:production-team` ~/src/oxdrum-site/docs/COPY.md#Conventions (Equipment wording, owner 2026-12-02) | The production team sets up, runs and strikes the production. |
| verified | OxDrum's production team strikes the production. | `owner:production-team` ~/src/oxdrum-site/docs/COPY.md#Conventions (Equipment wording, owner 2026-12-02) | The production team strikes the equipment. |
| verified | A person at OxDrum sends the quote. | `page:home:26` https://oxdrum.com/ | Multiple pages state a person at OxDrum sends the quote. |
| verified | OxDrum brings the stage, sound, lighting and power for outdoor festivals. | `page:home:16` https://oxdrum.com/ | Stages, sound, lighting and power for outdoor festivals stated directly. |
| verified | OxDrum brings the stage, sound, lighting and power for indoor festivals. | `page:home:16` https://oxdrum.com/ | Indoor festivals explicitly listed. |
| verified | OxDrum brings the stage, sound, lighting and power for multi-stage weekends. | `page:home:16` https://oxdrum.com/ | Multi-stage weekends explicitly listed. |
| verified | OxDrum's crew sets up, runs and strikes the stage, sound, lighting and power. | `page:services-gear-and-crew:4` https://oxdrum.com/services/gear-and-crew | Production team sets up, runs and strikes; delivered by OxDrum through this team. |
| verified | The Bay Area is OxDrum's home base. | `page:areas:2` https://oxdrum.com/areas | We are based in the Bay Area; 'Our home base'. |
| verified | OxDrum is based in the Bay Area and works in Sacramento. | `page:areas:2` https://oxdrum.com/areas | Based in Bay Area and works in Sacramento, stated directly. |
| verified | Distance is one of the inputs to OxDrum's quote. | `page:services-event-production:20` https://oxdrum.com/services/event-production | Distance is listed as a quote input. |
| verified | Production only is appropriate when the client has a booked venue and their own vendors. | `page:services-event-production:16` https://oxdrum.com/services/event-production | Multiple facts state Production only fits with a booked venue and own vendors. |
| verified | Production only is appropriate when the build is a main stage, an outdoor site or a multi-day run. | `page:services-gear-and-crew:15` https://oxdrum.com/services/gear-and-crew | Gear-and-crew page says pick Production only when build is main stage, outdoor site or multi-day run. |
| verified | OxDrum's sound service consists of speakers, mics and a mixer, run by an operator. | `page:services-event-production:5` https://oxdrum.com/services/event-production | Stated verbatim. |
| verified | OxDrum's lighting service covers room, stage and dance floor lighting, set to the client's venue and program. | `page:services-event-production:6` https://oxdrum.com/services/event-production | Stated verbatim. |
| verified | OxDrum's stage is a platform for speakers, bands and award moments, built to the client's space. | `page:services-event-production:7` https://oxdrum.com/services/event-production | Stated verbatim. |
| verified | OxDrum's power service provides generators and distribution for outdoor and indoor sites. | `page:services-event-production:8` https://oxdrum.com/services/event-production | Stated verbatim. |
| verified | OxDrum's production team loads in, runs and clears the production. | `page:services-event-production:9` https://oxdrum.com/services/event-production | Crew line says production team loads in, runs and clears it. |
| verified | OxDrum plans load-in the day before opening as standard. | `page:how-it-works:14` https://oxdrum.com/how-it-works | Load-in the day before opening is stated as standard plan. |
| verified | OxDrum reads the venue's rules before planning load-in, power and sound when the venue is put in the form. | `page:faq:20` https://oxdrum.com/faq | Evidence states this almost verbatim. |
| verified | Venues set their own power terms. | `page:events-corporate:5` https://oxdrum.com/events/corporate | Venues set load-in windows, power limits and paperwork; power limits are power terms, a direct follow. |
| verified | At the Palace of Fine Arts Theatre, the house supplies a 400 amp three phase company switch at stage left. | `page:venues-palace-of-fine-arts-theatre:11` https://oxdrum.com/venues/palace-of-fine-arts-theatre | Stated directly for the Theatre. |
| verified | OxDrum's event insurance is active. | `site:coiStatement` https://oxdrum.com/ | Stated directly: event insurance is active. |
| verified | OxDrum issues a certificate of insurance (COI) for each venue. | `page:how-it-works:13` https://oxdrum.com/how-it-works | Stated directly. |
| verified | Production only is for corporate planners with a booked venue. | `page:services-event-production:13` https://oxdrum.com/services/event-production | Listed as an audience for Production only, though not the only one; claim matches the listing. |
| verified | Production only is for festival producers with a site, a team and a bill of stages. | `page:services-event-production:14` https://oxdrum.com/services/event-production | Stated directly as an audience for Production only. |
| verified | Production only fits when the client has a booked venue and their own vendors. | `owner:mode-production` ~/src/oxdrum-site/docs/COPY.md#Conventions (decision rule) | Stated directly by owner and page. |
| verified | Clients with no venue or vendors yet should look at the Organize it all service. | `page:services-event-production:16` https://oxdrum.com/services/event-production | Evidence directly says with no venue or vendors, look at Organize it all. |
| verified | Clients with one room and a simple program should look at the Gear and crew service. | `page:services-event-production:16` https://oxdrum.com/services/event-production | Evidence directly says one room and simple program: look at Gear and crew. |
| verified | Production only is a designed production for a venue or site, with stage, sound, lighting, power and crew planned together. | `page:services-event-production:18` https://oxdrum.com/services/event-production | Verbatim statement on the services page. |
| verified | Gear and crew is a smaller rental with an operator, for one room and a simple program. | `page:services-event-production:18` https://oxdrum.com/services/event-production | Verbatim statement on the services page. |
| verified | A person at OxDrum sends the quote, based on the client's date, guests, hours, crew and distance. | `page:services-event-production:20` https://oxdrum.com/services/event-production | Page states a person sends the quote from date, guests, hours, crew, distance. |
| verified | OxDrum's quote lists vendor costs, production and the fee as separate lines. | `owner:fee-lines` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT) | Owner states the quote lists these as separate lines. |
| verified | OxDrum's quote lists vendor costs, production and the fee as separate lines. | `owner:fee-lines` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT) | Owner states the quote lists these as separate lines. |
| verified | OxDrum's service area is the whole Bay Area, Sacramento and down to and including Los Angeles. | `page:faq:26` https://oxdrum.com/faq | FAQ states this service area verbatim. |
| verified | OxDrum's event insurance is active. | `site:coiStatement` https://oxdrum.com/ | Multiple sources state directly that event insurance is active. |
| verified | OxDrum issues a certificate of insurance (COI) for each venue. | `page:how-it-works:13` https://oxdrum.com/how-it-works | Stated directly: a COI is issued for each venue. |
| verified | OxDrum's booking email is hello@oxdrum.com. | `owner:contact` ~/src/oxdrum-site/docs/COPY.md#Conventions (Facts block) | Owner says to book via quote form or email hello@oxdrum.com. |

## Caught by the fact-checker in the first draft (not in the final page)

| verdict | claim | why |
|---|---|---|
| no_evidence | Sacramento events get the same Production only scope as other areas. | 'The same everywhere' heading is fragmentary; Production only scope in Sacramento isn't explicitly stated. |
| contradicted | OxDrum starts planning from the venue and the date the client sends. | Planning starts from a date and a budget, with no venue yet; claim says venue and date. |
| no_evidence | To book OxDrum, email hello@oxdrum.com with the venue and the date. | Email is a valid booking route, but the evidence doesn't say to include venue and date, and it also lists the quote form. |

## Questions for the client (facts that would complete this page)

- Do you want to name any Sacramento venues or areas on this page?
- Is there a stage size range or power capacity we can state for outdoor builds?
- Do you help with outdoor event permits, and if so, in which cities?
- Is the quote form a booking route alongside email, and what is its link?

## AI-tell scan

clean

Nothing here is published. Approve with: `oxanswer approve 20261204-1249-oxdrum act-04 --by <name>`
