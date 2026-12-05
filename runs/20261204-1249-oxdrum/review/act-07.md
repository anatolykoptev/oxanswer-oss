# Review: Extend /areas: how one team covers the Bay Area, Sacramento and Los Angeles

- action: `act-07` (extend)  status: **needs_facts**  approval: **pending**
- draft: `drafts/act-07.md`  sha256: `03eaaa75c40bfb3c`
- claims: 41 checked, 0 unverified; 3 caught in the first draft and cut or rewritten
- proposed page: `areas-bay-area-sacramento-los-angeles`  target to extend: https://oxdrum.com/areas

## Before -> After

```diff
--- live page
+++ draft
@@ -1,2 +1,6 @@
-From the Bay Area down to Los Angeles
+# Event company for the Bay Area, Sacramento and Los Angeles
+
+OxDrum plans events and delivers their sound, lighting and stage. We are based in the Bay Area and work across the whole Bay Area, Sacramento and down to and including Los Angeles. One team plans the event and produces it.
+
+## From the Bay Area down to Los Angeles
 
@@ -4,3 +8,7 @@
 
+### Bay Area
+
 Our home base.
+
+### Sacramento
 
@@ -8,5 +16,19 @@
 
+### Los Angeles
+
 We work down to and including Los Angeles. Distance is part of the quote.
 
-The same everywhere
+## Can one company plan and produce my event anywhere from Los Angeles to San Francisco?
+
+Yes. You give us a date and a budget. We plan the event, source the vendors and deliver the production. Our production team sets up, runs and strikes the sound, lighting, stage and power. That is the same service in every city we cover. See [Organize it all](https://oxdrum.com/services/organize-it-all).
+
+## Do you serve both the Bay Area and Southern California?
+
+Yes. We cover the whole Bay Area, Sacramento and down to and including Los Angeles. The Bay Area is our home base. We work in the other two areas from that base.
+
+## How does distance change the price?
+
+Distance from our base is part of the quote. The quote lists vendor costs, production and our fee as separate lines.
+
+### The same everywhere
 
@@ -14,3 +36,13 @@
 
-Not sure we reach your venue?
+Event insurance is active. We issue a certificate of insurance (COI) for each venue.
+
+## What kinds of events do you cover across these areas?
+
+We plan and produce corporate events: launches, team events, exhibitions and company parties, all by one team. See [Corporate events](https://oxdrum.com/events/corporate).
+
+## Which venues do you have details for?
+
+Our venue pages cover what each venue requires of production.
+
+## Not sure we reach your venue?
 
@@ -19 +51,18 @@
 Tell us where the event is.
+
+## Facts
+
+- Home base: the Bay Area
+- Service area: the whole Bay Area, Sacramento and down to and including Los Angeles
+- Quote: distance from our base is part of the quote
+- Insurance: event insurance is active, and we issue a certificate of insurance (COI) for each venue
+- On site: an OxDrum lead from load-in to teardown
+
+## Related
+
+- [From the Bay Area down to Los Angeles](https://oxdrum.com/areas)
+- [Organize it all](https://oxdrum.com/services/organize-it-all)
+- [Corporate events](https://oxdrum.com/events/corporate)
+- [Venues and what they require of production](https://oxdrum.com/venues)
+- [Questions we get first](https://oxdrum.com/faq)
+
```

## Claims and evidence

| verdict | claim | evidence | note |
|---|---|---|---|
| verified | OxDrum plans events. | `site:footerBlurb` https://oxdrum.com/ | Footer blurb states OxDrum plans events. |
| verified | OxDrum delivers the sound, lighting and stage for events. | `site:footerBlurb` https://oxdrum.com/ | Stated directly that OxDrum delivers sound, lighting, stage. |
| verified | OxDrum is based in the Bay Area. | `page:areas:2` https://oxdrum.com/areas | Areas page: 'We are based in the Bay Area'. |
| verified | OxDrum works across the whole Bay Area. | `page:faq:26` https://oxdrum.com/faq | FAQ says the whole Bay Area, Sacramento and down to Los Angeles. |
| verified | OxDrum works in Sacramento. | `owner:area` ~/src/oxdrum-site/docs/COPY.md#Conventions (Facts block) | Owner and areas page state they work in Sacramento. |
| verified | OxDrum works down to and including Los Angeles. | `page:areas:5` https://oxdrum.com/areas | Stated 'down to and including Los Angeles'. |
| verified | One OxDrum team plans the event and produces it. | `page:services-organize-it-all:2` https://oxdrum.com/services/organize-it-all | Site states one team plans and produces the event. |
| verified | OxDrum is based in the Bay Area. | `page:areas:2` https://oxdrum.com/areas | Areas page: 'We are based in the Bay Area'. |
| verified | OxDrum works in Sacramento and down to Los Angeles. | `owner:area` ~/src/oxdrum-site/docs/COPY.md#Conventions (Facts block) | Owner and page state Sacramento and down to Los Angeles. |
| verified | The Bay Area is OxDrum's home base. | `page:areas:2` https://oxdrum.com/areas | 'We are based in the Bay Area'; Bay Area labeled home base. |
| verified | OxDrum works in Sacramento and Los Angeles areas as well as its home base. | `owner:area` ~/src/oxdrum-site/docs/COPY.md#Conventions (Facts block) | Works in Sacramento and LA; based in Bay Area. |
| verified | Distance from OxDrum's base is part of the quote. | `page:areas:4` https://oxdrum.com/areas | Distance from our base is part of the quote. |
| verified | OxDrum works down to and including Los Angeles. | `page:areas:5` https://oxdrum.com/areas | Explicitly 'down to and including Los Angeles'. |
| verified | Distance is part of the OxDrum quote. | `page:areas:5` https://oxdrum.com/areas | Distance is stated as part of the quote. |
| verified | The client gives OxDrum a date and a budget. | `page:services-organize-it-all:3` https://oxdrum.com/services/organize-it-all | For Organize it all, client gives date and budget. |
| verified | OxDrum plans the event. | `page:services-organize-it-all:3` https://oxdrum.com/services/organize-it-all | OxDrum plans events, stated directly. |
| verified | OxDrum sources the vendors for the event. | `page:how-it-works:20` https://oxdrum.com/how-it-works | With Organize it all, OxDrum sources and manages venue, catering, talent, permits through vendors; 'sources the vendors' follows closely. |
| verified | OxDrum delivers the production. | `page:how-it-works:18` https://oxdrum.com/how-it-works | OxDrum delivers sound, lighting, stage, power through its production team. |
| verified | OxDrum's production team sets up, runs and strikes the sound, lighting, stage and power. | `page:services-gear-and-crew:4` https://oxdrum.com/services/gear-and-crew | Stated verbatim. |
| verified | OxDrum provides the same service in every city it covers. | `page:areas:6` https://oxdrum.com/areas | Areas page states 'The same everywhere' with the same insurance and on-site lead. |
| verified | OxDrum covers the whole Bay Area, Sacramento and down to and including Los Angeles. | `page:faq:26` https://oxdrum.com/faq | FAQ states this nearly verbatim. |
| verified | The Bay Area is OxDrum's home base. | `page:areas:2` https://oxdrum.com/areas | Based in the Bay Area; 'home base' stated. |
| verified | OxDrum works in Sacramento and Los Angeles areas from its Bay Area base. | `page:areas:2` https://oxdrum.com/areas | Based in Bay Area and works in Sacramento and down to Los Angeles. |
| verified | Distance from OxDrum's base is part of the quote. | `page:areas:4` https://oxdrum.com/areas | Distance from base is part of the quote. |
| verified | The OxDrum quote lists vendor costs, production and OxDrum's fee as separate lines. | `owner:fee-lines` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT) | Owner states the quote lists vendor costs, production and the fee as separate lines. |
| verified | OxDrum provides event insurance. | `owner:insurance` ~/src/oxdrum-site/docs/COPY.md#Conventions (Insurance, owner 2026-12-02) | Event insurance is stated as active, with a COI issued for each venue. |
| verified | OxDrum provides a certificate of insurance (COI) for each venue. | `owner:insurance` ~/src/oxdrum-site/docs/COPY.md#Conventions (Insurance, owner 2026-12-02) | The owner states a COI is issued for each venue. |
| verified | OxDrum provides an OxDrum lead on site from load-in to teardown. | `owner:on-site` ~/src/oxdrum-site/docs/COPY.md#Conventions (Proof strip) | The owner states an OxDrum lead is on site from load-in to teardown at every event. |
| verified | OxDrum's event insurance is active. | `owner:insurance` ~/src/oxdrum-site/docs/COPY.md#Conventions (Insurance, owner 2026-12-02) | The owner states event insurance is active. |
| verified | OxDrum issues a certificate of insurance (COI) for each venue. | `owner:insurance` ~/src/oxdrum-site/docs/COPY.md#Conventions (Insurance, owner 2026-12-02) | The owner states a COI is issued for each venue. |
| verified | OxDrum plans and produces corporate events. | `owner:events` ~/src/oxdrum-site/docs/plans/2026-12-01-oxdrum-v1.md section 1 | The owner states OxDrum organizes and produces corporate events. |
| verified | OxDrum's corporate events include launches, team events, exhibitions and company parties. | `page:events-corporate:3` https://oxdrum.com/events/corporate | The corporate events page lists launches, team events, exhibitions and company parties. |
| verified | OxDrum plans and produces corporate events all by one team. | `page:services-organize-it-all:2` https://oxdrum.com/services/organize-it-all | Site states corporate events are planned and produced by one team. |
| verified | OxDrum's venue pages cover what each venue requires of production. | `page:venues:2` https://oxdrum.com/venues | Venues page covers each venue's published guidelines on sound, power, load-in and hours; the claim's 'requires of production' matches. |
| verified | OxDrum says yes to a venue or tells the client what changes. | `page:areas:9` https://oxdrum.com/areas | Site says 'We say yes or tell you what changes' after the venue is entered. |
| verified | OxDrum's home base is the Bay Area. | `page:areas:2` https://oxdrum.com/areas | Site says based in the Bay Area and calls it home base. |
| verified | OxDrum's service area is the whole Bay Area, Sacramento and down to and including Los Angeles. | `page:faq:26` https://oxdrum.com/faq | FAQ states this service area verbatim. |
| verified | Distance from OxDrum's base is part of the quote. | `page:areas:4` https://oxdrum.com/areas | Site says distance from base is part of the quote. |
| verified | OxDrum's event insurance is active. | `site:coiStatement` https://oxdrum.com/ | Evidence directly states event insurance is active. |
| verified | OxDrum issues a certificate of insurance (COI) for each venue. | `page:how-it-works:13` https://oxdrum.com/how-it-works | Evidence directly states a COI is issued for each venue. |
| verified | OxDrum has a lead on site from load-in to teardown. | `owner:on-site` ~/src/oxdrum-site/docs/COPY.md#Conventions (Proof strip) | Owner and site state a lead is on site from load-in to teardown, every event. |

## Caught by the fact-checker in the first draft (not in the final page)

| verdict | claim | why |
|---|---|---|
| no_evidence | Clients deal with one company from San Francisco to LA. | One team is stated, but 'one company from San Francisco to LA' is not stated explicitly. |
| no_evidence | OxDrum's fee is 15% of the total event budget. | 15% applies only to Organize it all, not to OxDrum's fee generally; claim omits that scope. |
| contradicted | OxDrum's fee is 15% of the total event budget. | The 15% fee applies only to Organize it all (event management), not to OxDrum's fees in general. |

## Questions for the client (facts that would complete this page)

- Can we confirm that clients deal with a single company across all areas from San Francisco to Los Angeles?

## AI-tell scan

clean

Nothing here is published. Approve with: `oxanswer approve 20261204-1249-oxdrum act-07 --by <name>`
