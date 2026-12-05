# Review: Extend /events/corporate: Bay Area corporate production, product launches, holiday parties

- action: `act-01` (extend)  status: **needs_facts**  approval: **pending**
- draft: `drafts/act-01.md`  sha256: `9f819bdcfe2aa143`
- claims: 60 checked, 0 unverified; 3 caught in the first draft and cut or rewritten
- proposed page: `corporate`  target to extend: https://oxdrum.com/events/corporate

## Before -> After

```diff
--- live page
+++ draft
@@ -1,4 +1,6 @@
-Corporate events
+# Who produces corporate events in the Bay Area?
 
-Walk into a room that's already working
+We do. OxDrum organizes and produces corporate events, including product launches and company holiday parties. We are based in the Bay Area and work in Sacramento and down to Los Angeles. Our production team sets up, runs and strikes the sound, lighting, stage and power. For full event management, our fee is 15% of the total event budget, and the budget includes production.
+
+## Walk into a room that's already working
 
@@ -6,3 +8,11 @@
 
-Two things to get right
+## Can you produce a product launch in San Francisco?
+
+Yes. Product and media launches are on our list, and the Bay Area is our home base. We read the venue's rules before we plan, then mark which pieces we deliver and which go through vendors. Our [venues page](https://oxdrum.com/venues) lists San Francisco venues, for example [Palace of Fine Arts Theatre](https://oxdrum.com/venues/palace-of-fine-arts-theatre), [Asian Art Museum](https://oxdrum.com/venues/asian-art-museum) and [California Academy of Sciences](https://oxdrum.com/venues/california-academy-of-sciences).
+
+## Can you produce a company holiday party in the Bay Area?
+
+Yes. Holiday parties are one of the corporate events we organize and produce. Tell us the date and the size. If you have a venue, put it in the form. If you don't, we can organize the whole event, including finding the venue and vendors.
+
+## Two things to get right
 
@@ -12,5 +22,16 @@
 
-What we set up
+## What do venue rules look like in practice?
 
-Product and media launches. Team building. Exhibitions. Awards and brand events. Holiday parties. Real estate events.
+They differ by venue, and they change the plan. A few examples from our venue pages:
+
+- The Asian Art Museum lists corporate and non-profit events from 5:30 PM to 10:30 PM.
+- The Palace of Fine Arts Theatre has a 400 amp three phase company switch at stage left, which the house supplies.
+- Events within 100 feet of the Bay shoreline on Treasure Island need BCDC approval with 180 days notice.
+- The California Academy of Sciences lists $750 per hour for clean-up assistance, or for an area not vacated within 1.5 hours after the event ends.
+
+We plan load-in the day before, as standard. Event insurance is active. We issue a certificate of insurance (COI) for each venue.
+
+## What we set up
+
+Product and media launches.   Awards and brand events. Holiday parties. Real estate events.
 
@@ -18,3 +39,7 @@
 
-Match the mode to what you already have
+## Which service fits my corporate event?
+
+Match the mode to what you already have.
+
+### Match the mode to what you already have
 
@@ -26,2 +51,31 @@
 
-Send the date and the size.
+Read more on [Production only](https://oxdrum.com/services/event-production) and [Gear and crew](https://oxdrum.com/services/gear-and-crew).
+
+## How much does corporate event production cost?
+
+For Organize it all (event management), our fee is 15% of the total event budget, and the budget includes our production. The quote lists vendor costs, production and our fee as separate lines.
+
+## Where do you work?
+
+The whole Bay Area, Sacramento and down to and including Los Angeles. See [From the Bay Area down to Los Angeles](https://oxdrum.com/areas).
+
+## Send the date and the size.
+
+Email hello@oxdrum.com.
+
+## Facts
+
+- Price: for Organize it all (event management), 15% of the total event budget. The budget includes production.
+- Quote: vendor costs, production and our fee are listed as separate lines.
+- Service area: the Bay Area (home base), Sacramento and down to and including Los Angeles.
+- Insurance: event insurance is active. We issue a certificate of insurance (COI) for each venue.
+
+## Related
+
+- [Corporate events](https://oxdrum.com/events/corporate)
+- [Venues and what they require of production](https://oxdrum.com/venues)
+- [Production only](https://oxdrum.com/services/event-production)
+- [Gear and crew](https://oxdrum.com/services/gear-and-crew)
+- [From the Bay Area down to Los Angeles](https://oxdrum.com/areas)
+- [Questions we get first](https://oxdrum.com/faq)
+
```

## Claims and evidence

| verdict | claim | evidence | note |
|---|---|---|---|
| verified | OxDrum organizes and produces corporate events. | `owner:events` ~/src/oxdrum-site/docs/plans/2026-12-01-oxdrum-v1.md section 1 | Owner states OxDrum organizes and produces corporate events. |
| verified | OxDrum's corporate events include product launches. | `page:events-corporate:8` https://oxdrum.com/events/corporate | Product and media launches listed among corporate events. |
| verified | OxDrum's corporate events include company holiday parties. | `page:events-corporate:8` https://oxdrum.com/events/corporate | Holiday parties listed among corporate events. |
| verified | OxDrum is based in the Bay Area. | `page:areas:2` https://oxdrum.com/areas | Site states 'We are based in the Bay Area.' |
| verified | OxDrum works in Sacramento. | `owner:area` ~/src/oxdrum-site/docs/COPY.md#Conventions (Facts block) | Owner and site state OxDrum works in Sacramento. |
| verified | OxDrum works in areas south down to Los Angeles. | `owner:area` ~/src/oxdrum-site/docs/COPY.md#Conventions (Facts block) | Works down to and including Los Angeles. |
| verified | OxDrum's production team sets up, runs and strikes the sound. | `owner:production-team` ~/src/oxdrum-site/docs/COPY.md#Conventions (Equipment wording, owner 2026-12-02) | Production team sets up, runs and strikes sound. |
| verified | OxDrum's production team sets up, runs and strikes the lighting. | `owner:production-team` ~/src/oxdrum-site/docs/COPY.md#Conventions (Equipment wording, owner 2026-12-02) | Production team sets up, runs and strikes lighting. |
| verified | OxDrum's production team sets up, runs and strikes the stage. | `owner:production-team` ~/src/oxdrum-site/docs/COPY.md#Conventions (Equipment wording, owner 2026-12-02) | Evidence says the production team sets up, runs and strikes sound, lighting, stage and power. |
| verified | OxDrum's production team sets up, runs and strikes the power. | `owner:production-team` ~/src/oxdrum-site/docs/COPY.md#Conventions (Equipment wording, owner 2026-12-02) | Power is explicitly listed among what the team sets up, runs and strikes. |
| verified | For full event management, OxDrum's fee is 15% of the total event budget. | `owner:fee` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT, Organize it all) | Fee for Organize it all (event management) is 15% of total event budget. |
| verified | For full event management, the event budget on which the fee is calculated includes production. | `owner:fee` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT, Organize it all) | Owner states the budget includes OxDrum's production. |
| verified | OxDrum plans and produces launches, team events, exhibitions and company parties with one team. | `page:events-corporate:3` https://oxdrum.com/events/corporate | Page states launches, team events, exhibitions and company parties are planned and produced by one team. |
| verified | OxDrum handles product and media launches. | `page:events-corporate:8` https://oxdrum.com/events/corporate | Product and media launches are listed among the events OxDrum does. |
| verified | The Bay Area is OxDrum's home base. | `page:areas:3` https://oxdrum.com/areas | Site says it is based in the Bay Area and calls it home base. |
| verified | OxDrum reads the venue's rules before planning an event. | `page:events-corporate:5` https://oxdrum.com/events/corporate | Site says it reads the venue's rules before planning, once the venue is put in the form. |
| verified | OxDrum marks which pieces it delivers and which go through vendors. | `page:events-corporate:6` https://oxdrum.com/events/corporate | The corporate events page states this nearly verbatim. |
| verified | OxDrum's venues page lists San Francisco venues. | `page:venues:15` https://oxdrum.com/venues | The venues page lists many San Francisco venues. |
| verified | OxDrum's venues page lists the Palace of Fine Arts Theatre. | `page:venues:37` https://oxdrum.com/venues | Palace of Fine Arts Theatre appears as an entry on the venues page. |
| verified | OxDrum's venues page lists the Asian Art Museum. | `page:venues:3` https://oxdrum.com/venues | Asian Art Museum appears on the venues page. |
| verified | OxDrum's venues page lists the California Academy of Sciences. | `page:venues:7` https://oxdrum.com/venues | California Academy of Sciences appears on the venues page. |
| verified | Holiday parties are one of the corporate events OxDrum organizes and produces. | `page:events-corporate:8` https://oxdrum.com/events/corporate | Holiday parties are listed among the corporate events, which OxDrum organizes and produces. |
| verified | If a client has no venue, OxDrum can organize the whole event. | `page:events-corporate:11` https://oxdrum.com/events/corporate | The Organize it all service targets clients with no venue or vendors yet. |
| verified | OxDrum can find the venue for a client. | `page:how-it-works:20` https://oxdrum.com/how-it-works | With Organize it all, OxDrum sources venues, and the home page lists venue in the scope. |
| verified | OxDrum can find vendors for a client. | `page:how-it-works:20` https://oxdrum.com/how-it-works | With Organize it all, OxDrum sources and manages venue, catering, talent, permits through vendors. |
| verified | Venues set load-in windows. | `page:events-corporate:5` https://oxdrum.com/events/corporate | Stated directly: venues set load-in windows. |
| verified | Venues set power limits. | `page:events-corporate:5` https://oxdrum.com/events/corporate | Stated directly: venues set power limits. |
| verified | Venues set paperwork requirements. | `page:events-corporate:5` https://oxdrum.com/events/corporate | Stated directly: venues set paperwork. |
| verified | When a client puts the venue in the form, OxDrum reads its rules before planning. | `page:events-corporate:5` https://oxdrum.com/events/corporate | Stated directly on multiple pages. |
| verified | OxDrum's plan marks which pieces OxDrum delivers and which go through vendors. | `page:events-corporate:6` https://oxdrum.com/events/corporate | Stated verbatim. |
| verified | Venue rules differ by venue. | `page:venues-santa-clara-convention-center:6` https://oxdrum.com/venues/santa-clara-convention-center | Different venues list different specific rules, though this is not stated as an explicit generalization. |
| verified | Venue rules change the event plan. | `page:services-event-production:11` https://oxdrum.com/services/event-production | OxDrum reads venue rules before planning load-in, power and sound; a plan is built around the venue. |
| verified | The Asian Art Museum lists corporate and non-profit events from 5:30 PM to 10:30 PM. | `page:venues-asian-art-museum:10` https://oxdrum.com/venues/asian-art-museum | Evidence states corporate and non-profit events 5:30 PM to 10:30 PM. |
| verified | The Palace of Fine Arts Theatre has a 400 amp three phase company switch at stage left. | `page:venues-palace-of-fine-arts-theatre:11` https://oxdrum.com/venues/palace-of-fine-arts-theatre | Evidence states 400 amp three phase company switch at stage left. |
| verified | The house supplies the 400 amp three phase company switch at the Palace of Fine Arts Theatre. | `page:venues-palace-of-fine-arts-theatre:11` https://oxdrum.com/venues/palace-of-fine-arts-theatre | Evidence states the house supplies it. |
| verified | Events within 100 feet of the Bay shoreline on Treasure Island need BCDC approval. | `page:venues-treasure-island-tida-special-events:9` https://oxdrum.com/venues/treasure-island-tida-special-events | Evidence states events within 100 feet of Bay shoreline need BCDC approval. |
| verified | BCDC approval for events within 100 feet of the Bay shoreline on Treasure Island requires 180 days notice. | `page:venues-treasure-island-tida-special-events:9` https://oxdrum.com/venues/treasure-island-tida-special-events | Evidence states BCDC approval with 180 days notice. |
| verified | The California Academy of Sciences lists $750 per hour for clean-up assistance. | `page:venues-california-academy-of-sciences:21` https://oxdrum.com/venues/california-academy-of-sciences | Evidence lists $750 per hour for clean-up assistance. |
| verified | The California Academy of Sciences charges $750 per hour for an area not vacated within 1.5 hours after the event ends. | `page:venues-california-academy-of-sciences:21` https://oxdrum.com/venues/california-academy-of-sciences | Evidence states $750 per hour for area not vacated within 1.5 hours. |
| verified | OxDrum plans load-in the day before the event as standard. | `owner:load-in` ~/src/oxdrum-site/docs/COPY.md#Conventions (Load-in, owner 2026-12-02) | Owner states load-in planned day before opening as standard. |
| verified | OxDrum's event insurance is active. | `site:coiStatement` https://oxdrum.com/ | Evidence states directly that event insurance is active. |
| verified | OxDrum issues a certificate of insurance (COI) for each venue. | `page:how-it-works:13` https://oxdrum.com/how-it-works | Stated directly: a COI is issued for each venue. |
| verified | OxDrum's event list includes product and media launches. | `page:events-corporate:8` https://oxdrum.com/events/corporate | Event list explicitly includes product and media launches. |
| verified | OxDrum's event list includes awards and brand events. | `page:home:15` https://oxdrum.com/ | Event list includes awards and brand events. |
| verified | OxDrum's event list includes holiday parties. | `page:events-corporate:8` https://oxdrum.com/events/corporate | Event list includes holiday parties. |
| verified | OxDrum's event list includes real estate events. | `page:home:15` https://oxdrum.com/ | Event list includes real estate events. |
| verified | The 'Organize it all' mode is for clients with no venue and no vendors yet. | `owner:mode-organize` ~/src/oxdrum-site/docs/COPY.md#Conventions (decision rule) | Evidence states Organize it all fits with no venue or vendors yet (plus a date and budget). |
| verified | The 'Production only' mode is for clients with a booked venue and their own vendors. | `owner:mode-production` ~/src/oxdrum-site/docs/COPY.md#Conventions (decision rule) | Directly stated: Production only fits a booked venue and own vendors. |
| verified | The 'Gear and crew' mode is for one room and a simple program. | `owner:mode-gear` ~/src/oxdrum-site/docs/COPY.md#Conventions (decision rule) | Directly stated: Gear and crew fits one room and a simple program. |
| verified | For Organize it all (event management), OxDrum's fee is 15% of the total event budget. | `owner:fee` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT, Organize it all) | Owner states 15% of total event budget for Organize it all. |
| verified | For Organize it all, the budget includes OxDrum's production. | `owner:fee` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT, Organize it all) | Owner states the budget includes OxDrum's production. |
| verified | OxDrum's quote lists vendor costs, production and OxDrum's fee as separate lines. | `owner:fee-lines` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT) | Owner states the quote lists vendor costs, production and the fee as separate lines. |
| verified | OxDrum's service area is the whole Bay Area, Sacramento and down to and including Los Angeles. | `page:faq:26` https://oxdrum.com/faq | FAQ states this exact service area. |
| verified | OxDrum's email address is hello@oxdrum.com. | `site:email` https://oxdrum.com/contact | Email hello@oxdrum.com stated directly. |
| verified | For Organize it all (event management), OxDrum's price is 15% of the total event budget. | `owner:fee` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT, Organize it all) | Owner states 15% of total event budget for Organize it all. |
| verified | The budget includes production. | `owner:fee` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT, Organize it all) | Owner states the budget includes OxDrum's production. |
| verified | OxDrum's quote lists vendor costs, production and OxDrum's fee as separate lines. | `owner:fee-lines` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT) | Owner states quote lists vendor costs, production and fee as separate lines. |
| verified | OxDrum's service area includes the Bay Area (home base), Sacramento and down to and including Los Angeles. | `owner:area` ~/src/oxdrum-site/docs/COPY.md#Conventions (Facts block) | Bay Area home base, Sacramento, down to and including Los Angeles. |
| verified | OxDrum's event insurance is active. | `site:coiStatement` https://oxdrum.com/ | Evidence states event insurance is active. |
| verified | OxDrum issues a certificate of insurance (COI) for each venue. | `site:coiStatement` https://oxdrum.com/ | Stated directly that a COI is issued for each venue. |

## Caught by the fact-checker in the first draft (not in the final page)

| verdict | claim | why |
|---|---|---|
| no_evidence | OxDrum's venues page lists San Francisco venues and what each requires of production. | San Francisco venues listed with capacity; evidence doesn't show the page lists production requirements for each. |
| no_evidence | OxDrum's venues page includes Palace of Fine Arts Theatre, Asian Art Museum, California Academy of Sciences and The Midway. | Three venues confirmed; The Midway not found in the evidence. |
| no_evidence | Questions about what changes the price are answered in 'Questions we get first'. | The question and the heading exist, but no answer or placement under the heading is shown. |

## Questions for the client (facts that would complete this page)

- What guest counts do you take for corporate launches and holiday parties?
- Is there a phone number or reply time you want listed for booking?
- Is The Midway listed on the venues page, and does it have its own venue page?
- What does the "Questions we get first" page say about what changes the price?

## AI-tell scan

clean

Nothing here is published. Approve with: `oxanswer approve 20261204-1249-oxdrum act-01 --by <name>`
