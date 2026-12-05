# Review: Extend /events/festivals: stage, power and permit roles for California festivals

- action: `act-05` (extend)  status: **needs_facts**  approval: **pending**
- draft: `drafts/act-05.md`  sha256: `1fc976826f6da26e`
- claims: 49 checked, 0 unverified; 4 caught in the first draft and cut or rewritten
- proposed page: `festivals`  target to extend: https://oxdrum.com/events/festivals

## Before -> After

```diff
--- live page
+++ draft
@@ -1,10 +1,22 @@
-Stages, sound, light and power, ready for the gate
+# Who can produce a festival stage with sound and lighting in California?
 
-Stages, sound, lighting and power for outdoor and indoor festivals and multi-stage weekends, with one of our people on site through the whole run.
+OxDrum can, from the Bay Area to Los Angeles. Stages, sound, lighting and power for outdoor and indoor festivals and multi-stage weekends, with one of our people on site through the whole run. Our production team sets up, runs and strikes the sound, lighting, stage and power. Permits, venue or site, catering and talent go through vendors, which we source and manage when you choose [Organize it all](https://oxdrum.com/services/organize-it-all).
 
-The list we plan around
+## The list we plan around
 
-Stages. Sound. Lighting. Power for the whole site. Crew through every day. A load-in that finishes before the gate opens. We plan load-in the day before opening, as standard.
+Stages. Sound. Lighting. Power for the whole site. Crew through every day. We plan load-in the day before opening, as standard.
 
-What goes through vendors
+## Who handles sound, lighting and the stage?
+
+We do, through our production team. We bring the sound, lighting, stage and generators. Our production team sets up, runs and strikes the sound, lighting, stage and power. See [Production only](https://oxdrum.com/services/event-production) for how a designed production works: stage, sound, lighting, power and crew planned together.
+
+## Who handles power for a festival in California?
+
+ We plan the power around your site, and we bring the generators. Power covers the whole site, and it goes into the load-in schedule and the stage plan. See our [Venues](https://oxdrum.com/venues) page.
+
+## Who handles permits for a music festival in California?
+
+Permits go through vendors. When you choose Organize it all, we source and manage those vendors, along with the venue or site, catering and talent. Sound, lighting, stage and power stay with OxDrum. The detail is on [Organize it all](https://oxdrum.com/services/organize-it-all).
+
+## What goes through vendors
 
@@ -12,5 +24,5 @@
 
-Bring your team, or bring us the whole job
+## Bring your team, or bring us the whole job
 
-You have a producer and a plan. Production only: our production on your site.
+You have a producer and a plan. Production only: our production on your site. Production only fits when you have a booked venue and your own vendors, and you need sound, lighting, stage and power.
 
@@ -18,2 +30,29 @@
 
-Send the site, the dates and the stages you plan.
+## How much does a festival cost with OxDrum?
+
+With Organize it all, our fee is 15% of the total event budget, and the budget includes production. The quote lists vendor costs, production and the fee as separate lines.
+
+## Do you carry event insurance?
+
+Event insurance is active. We issue a certificate of insurance (COI) for each venue.
+
+## How do I start?
+
+Send the site, the dates and the stages you plan. Email hello@oxdrum.com. The steps from your date to the last cable are on [From your date to the last cable](https://oxdrum.com/how-it-works), and common questions are in [Questions we get first](https://oxdrum.com/faq).
+
+## Facts
+
+- Fee with Organize it all: 15% of the total event budget. The budget includes production. The quote lists vendor costs, production and the fee as separate lines.
+- Service area: from the Bay Area to Los Angeles, California
+- Load-in: we plan it the day before opening, as standard
+- Insurance: event insurance is active, and we issue a COI for each venue
+
+## Related
+
+- [Production only](https://oxdrum.com/services/event-production)
+- [Organize it all](https://oxdrum.com/services/organize-it-all)
+- [From your date to the last cable](https://oxdrum.com/how-it-works)
+- [Venues and what they require of production](https://oxdrum.com/venues)
+- [Gear and crew](https://oxdrum.com/services/gear-and-crew)
+- [Questions we get first](https://oxdrum.com/faq)
+
```

## Claims and evidence

| verdict | claim | evidence | note |
|---|---|---|---|
| verified | OxDrum provides its services from the Bay Area to Los Angeles. | `site:footerBlurb` https://oxdrum.com/ | Footer and areas page state Bay Area to Los Angeles. |
| verified | OxDrum provides stages, sound, lighting and power for outdoor festivals. | `page:home:16` https://oxdrum.com/ | Stages, sound, lighting, power for outdoor and indoor festivals stated. |
| verified | OxDrum provides stages, sound, lighting and power for indoor festivals. | `page:home:16` https://oxdrum.com/ | Explicitly covers indoor festivals. |
| verified | OxDrum provides stages, sound, lighting and power for multi-stage weekends. | `page:home:16` https://oxdrum.com/ | Multi-stage weekends explicitly listed. |
| verified | OxDrum has one of its people on site through the whole run of the event. | `page:events-festivals:2` https://oxdrum.com/events/festivals | A lead is on site from load-in to teardown, every event. |
| verified | OxDrum's production team sets up the sound, lighting, stage and power. | `page:services-gear-and-crew:4` https://oxdrum.com/services/gear-and-crew | Production team sets up sound, lighting, stage and power. |
| verified | OxDrum's production team runs the sound, lighting, stage and power. | `page:services-gear-and-crew:4` https://oxdrum.com/services/gear-and-crew | Production team runs the sound, lighting, stage and power. |
| verified | OxDrum's production team strikes the sound, lighting, stage and power. | `page:services-gear-and-crew:4` https://oxdrum.com/services/gear-and-crew | Production team strikes the sound, lighting, stage and power. |
| verified | Permits, venue or site, catering and talent go through vendors. | `page:events-festivals:6` https://oxdrum.com/events/festivals | Multiple sources state venue, catering, talent and permits go through vendors. |
| verified | When the client chooses Organize it all, OxDrum sources and manages the vendors for permits, venue or site, catering and talent. | `page:events-festivals:6` https://oxdrum.com/events/festivals | Explicitly stated: with Organize it all, OxDrum sources and manages these vendors. |
| verified | OxDrum provides stages. | `owner:scope-vendors` ~/src/oxdrum-site/docs/plans/2026-12-01-oxdrum-v1.md section 8 (scope of organize it all) | Owner says stage is delivered by OxDrum through its production team. |
| verified | OxDrum provides sound. | `owner:scope-vendors` ~/src/oxdrum-site/docs/plans/2026-12-01-oxdrum-v1.md section 8 (scope of organize it all) | Sound is delivered by OxDrum through its production team. |
| verified | OxDrum provides lighting. | `owner:scope-vendors` ~/src/oxdrum-site/docs/plans/2026-12-01-oxdrum-v1.md section 8 (scope of organize it all) | Lighting is delivered by OxDrum through its production team. |
| verified | OxDrum provides power for the whole site. | `page:events-festivals:4` https://oxdrum.com/events/festivals | Festival page lists 'Power for the whole site'; owner confirms power delivered by OxDrum. |
| verified | OxDrum provides crew through every day of the event. | `page:events-festivals:4` https://oxdrum.com/events/festivals | Festivals page states 'Crew through every day'; production team sets up, runs, strikes. |
| verified | OxDrum plans load-in the day before opening, as standard. | `owner:load-in` ~/src/oxdrum-site/docs/COPY.md#Conventions (Load-in, owner 2026-12-02) | Owner states load-in is planned the day before opening as standard. |
| verified | OxDrum provides this service through its production team. | `owner:production-team` ~/src/oxdrum-site/docs/COPY.md#Conventions (Equipment wording, owner 2026-12-02) | OxDrum delivers its sound, lighting, stage and power through its production team. 'This service' is vague, but the evidence states this delivery model directly. |
| verified | OxDrum brings the sound, lighting, stage and generators. | `owner:we-bring` ~/src/oxdrum-site/docs/COPY.md#Conventions (Equipment wording) | Owner states 'We bring the sound, lighting, stage and generators.' Verbatim. |
| verified | OxDrum's production team sets up the sound, lighting, stage and power. | `page:services-gear-and-crew:4` https://oxdrum.com/services/gear-and-crew | Production team sets up the sound, lighting, stage and power. |
| verified | OxDrum's production team runs the sound, lighting, stage and power. | `page:services-gear-and-crew:4` https://oxdrum.com/services/gear-and-crew | Production team sets up, runs and strikes the sound, lighting, stage and power. |
| verified | OxDrum's production team strikes the sound, lighting, stage and power. | `page:services-gear-and-crew:4` https://oxdrum.com/services/gear-and-crew | Production team sets up, runs and strikes the sound, lighting, stage and power. |
| verified | Production only is a designed production in which stage, sound, lighting, power and crew are planned together. | `page:services-event-production:18` https://oxdrum.com/services/event-production | Page defines Production only as a designed production with stage, sound, lighting, power and crew planned together. |
| verified | OxDrum plans the power around the client's site. | `page:services-gear-and-crew:7` https://oxdrum.com/services/gear-and-crew | Site states 'We plan the power around your site.' |
| verified | OxDrum brings the generators. | `owner:we-bring` ~/src/oxdrum-site/docs/COPY.md#Conventions (Equipment wording) | Evidence states OxDrum brings generators; the limit forbids claiming ownership, but the claim doesn't assert it. |
| verified | OxDrum's power covers the whole site. | `page:events-festivals:4` https://oxdrum.com/events/festivals | Festivals page says 'Power for the whole site.' |
| verified | The power goes into the load-in schedule. | `page:how-it-works:11` https://oxdrum.com/how-it-works | Run of show, load-in schedule, power and stage plan are planned; load-in plan covers power. |
| verified | The power goes into the stage plan. | `page:how-it-works:11` https://oxdrum.com/how-it-works | Plan includes load-in schedule, power and stage plan. |
| verified | Permits go through vendors. | `page:events-festivals:6` https://oxdrum.com/events/festivals | Permits explicitly go through vendors. |
| verified | When the client chooses Organize it all, OxDrum sources and manages the vendors for permits, the venue or site, catering and talent. | `page:how-it-works:20` https://oxdrum.com/how-it-works | With Organize it all, OxDrum sources and manages venue, catering, talent, permits via vendors. |
| verified | Sound, lighting, stage and power stay with OxDrum. | `owner:scope-vendors` ~/src/oxdrum-site/docs/plans/2026-12-01-oxdrum-v1.md section 8 (scope of organize it all) | OxDrum delivers sound, lighting, stage and power through its production team. |
| verified | Venue or site, catering, talent and permits go through vendors. | `page:events-festivals:6` https://oxdrum.com/events/festivals | Stated directly in multiple places. |
| verified | OxDrum sources and manages these vendors when the client chooses Organize it all. | `page:how-it-works:20` https://oxdrum.com/how-it-works | Evidence states OxDrum sources and manages vendors in Organize it all. |
| verified | Production only is OxDrum's production on the client's site. | `page:events-festivals:8` https://oxdrum.com/events/festivals | Directly stated: 'Production only: our production on your site.' |
| verified | Production only fits when the client has a booked venue and their own vendors and needs sound, lighting, stage and power. | `owner:mode-production` ~/src/oxdrum-site/docs/COPY.md#Conventions (decision rule) | Owner statement matches the claim exactly. |
| verified | With Organize it all, OxDrum's fee is 15% of the total event budget. | `owner:fee` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT, Organize it all) | Owner states 15% of total event budget for Organize it all. |
| verified | The total event budget under Organize it all includes production. | `owner:fee` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT, Organize it all) | Owner states the budget includes OxDrum's production. |
| verified | The quote lists vendor costs, production and the fee as separate lines. | `owner:fee-lines` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT) | Owner states the quote lists these as separate lines. |
| verified | OxDrum's event insurance is active. | `site:coiStatement` https://oxdrum.com/ | Stated directly: event insurance is active. |
| verified | OxDrum issues a certificate of insurance (COI) for each venue. | `site:coiStatement` https://oxdrum.com/ | Stated directly: COI issued for each venue. |
| verified | OxDrum's email address is hello@oxdrum.com. | `site:email` https://oxdrum.com/contact | Email stated directly as hello@oxdrum.com. |
| verified | The steps from the client's date to the last cable are on the page From your date to the last cable. | `page:how-it-works:1` https://oxdrum.com/how-it-works | The page titled 'From your date to the last cable' lays out the eight steps. |
| verified | Common questions are on the page Questions we get first. | `page:faq:1` https://oxdrum.com/faq | FAQ page titled 'Questions we get first' holds the common questions. |
| verified | OxDrum's fee with Organize it all is 15% of the total event budget. | `owner:fee` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT, Organize it all) | Owner states 15% of total event budget for Organize it all. |
| verified | The budget includes production. | `owner:fee` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT, Organize it all) | Owner states the budget includes OxDrum's production. |
| verified | The quote lists vendor costs, production and the fee as separate lines. | `owner:fee-lines` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT) | Owner states the quote lists these as separate lines. |
| verified | OxDrum's service area is from the Bay Area to Los Angeles, California. | `page:areas:2` https://oxdrum.com/areas | Bay Area to Los Angeles; the claim omits Sacramento, but 'California' is consistent with the evidence. |
| verified | OxDrum plans load-in the day before opening, as standard. | `owner:load-in` ~/src/oxdrum-site/docs/COPY.md#Conventions (Load-in, owner 2026-12-02) | Owner states load-in is planned the day before opening as standard. |
| verified | OxDrum's event insurance is active. | `site:coiStatement` https://oxdrum.com/ | Multiple sources state directly that event insurance is active. |
| verified | OxDrum issues a COI for each venue. | `site:coiStatement` https://oxdrum.com/ | Evidence states OxDrum issues a COI for each venue. |

## Caught by the fact-checker in the first draft (not in the final page)

| verdict | claim | why |
|---|---|---|
| no_evidence | OxDrum's load-in finishes before the gate opens. | Page claims it, but owner says the day-before plan is standard, not a guarantee for every event. |
| no_evidence | OxDrum's team sets up, runs and strikes the sound, lighting, stage and generators for every festival OxDrum produces. | Evidence covers every event, but 'for every festival' with generators specifically is not stated; 'power' is stated, not generators. |
| no_evidence | OxDrum has a Venues page covering power specs at named venues and what they require of production. | Venues page exists with requirements, but a page-level statement of power specs isn't shown for the venues page itself. |
| no_evidence | OxDrum's fee is 15% of the total event budget. | 15% applies only to Organize it all; claim states it as OxDrum's general fee, omitting scope. |

## Questions for the client (facts that would complete this page)

- What festival sizes (stages, attendance) do you plan for, if you want a range stated?
- Which permits do your vendors typically handle for a California festival (for example amplified sound, fire, temporary power)?
- Is there a phone number to list for festival inquiries?
- Does the Venues page list power specs for the venues it covers?

## AI-tell scan

clean

Nothing here is published. Approve with: `oxanswer approve 20261204-1249-oxdrum act-05 --by <name>`
