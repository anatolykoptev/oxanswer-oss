# Review: Extend /services/organize-it-all: venue, catering, AV and corporate offsites in the Bay Area

- action: `act-06` (extend)  status: **needs_facts**  approval: **pending**
- draft: `drafts/act-06.md`  sha256: `5e7b47f1686c804e`
- claims: 52 checked, 0 unverified; 4 caught in the first draft and cut or rewritten
- proposed page: `organize-it-all`  target to extend: https://oxdrum.com/services/organize-it-all

## Before -> After

```diff
--- live page
+++ draft
@@ -1,4 +1,6 @@
-Organize it all
+# Event planner for a corporate offsite in San Francisco and the Bay Area
 
-One team plans the event and produces it
+We are an event planning and production team based in the Bay Area. With Organize it all, you give us a date and a budget. We plan the event, source the venue, catering and other vendors, and deliver the sound, lighting, stage and power through our production team. We work across the Bay Area, in Sacramento and down to Los Angeles. The fee is 15% of the total event budget.
+
+## One team plans the event and produces it
 
@@ -6,3 +8,7 @@
 
-Which side each piece is on
+## Can one company handle venue, catering and AV in the Bay Area?
+
+Yes. Venue, catering, talent and permits are sourced and managed by us, and vendors provide them. You choose and sign off. Sound, lighting, stage and power are delivered by OxDrum through our production team. That means one team plans the event and produces it.
+
+## Which side each piece is on
 
@@ -12,5 +18,3 @@
 
-Every item on the plan is marked with the side it sits on.
-
-From brief to teardown
+## How does a corporate offsite go from brief to teardown?
 
@@ -18,3 +22,3 @@
 
-We shape the concept, shortlist venues and vendors, and write the run of show.
+We shape the concept, source venues and vendors, and write the run of show.
 
@@ -26,3 +30,11 @@
 
-Pick by what you already have
+## Which San Francisco venues can you source?
+
+We source venues for you. Our [venues page](https://oxdrum.com/venues) lists San Francisco venues and what each one requires of production, including [Fort Mason Festival Pavilion](https://oxdrum.com/venues/fort-mason-festival-pavilion), the [Fairmont San Francisco](https://oxdrum.com/venues/fairmont-san-francisco) and the [Palace Hotel](https://oxdrum.com/venues/palace-hotel-san-francisco). You choose and sign off.
+
+## Do you handle event insurance and venue certificates?
+
+Event insurance is active. We issue a certificate of insurance (COI) for each venue. Some venues also ask vendors such as AV, security and catering for their own certificates, and we manage the vendors we source.
+
+## Pick by what you already have
 
@@ -30,3 +42,3 @@
 
-What's included when you organize an event?
+## What's included when you organize an event?
 
@@ -34,2 +46,27 @@
 
-Tell us the date and the budget.
+## What does it cost?
+
+Our fee is 15% of the total event budget. The budget includes production. The quote lists vendor costs, production and our fee as separate lines.
+
+## Where do you work?
+
+We are based in the Bay Area and work in Sacramento and down to Los Angeles. See [From the Bay Area down to Los Angeles](https://oxdrum.com/areas).
+
+## Tell us the date and the budget.
+
+We start from your date and your budget.
+
+## Facts
+
+- Price: 15% of the total event budget. The budget includes production. The quote lists vendor costs, production and the fee as separate lines.
+- Service area: the whole Bay Area, Sacramento and down to and including Los Angeles. Home base is the Bay Area.
+- Insurance: event insurance is active. We issue a certificate of insurance (COI) for each venue.
+
+## Related
+
+- [From your date to the last cable](https://oxdrum.com/how-it-works)
+- [Venues and what they require of production](https://oxdrum.com/venues)
+- [From the Bay Area down to Los Angeles](https://oxdrum.com/areas)
+- [Questions we get first](https://oxdrum.com/faq)
+- [Fort Mason Festival Pavilion](https://oxdrum.com/venues/fort-mason-festival-pavilion)
+
```

## Claims and evidence

| verdict | claim | evidence | note |
|---|---|---|---|
| verified | The business is an event planning and production team based in the Bay Area. | `page:home:3` https://oxdrum.com/ | Event planning and production, based in the Bay Area, stated directly. |
| verified | With the Organize it all service, the client provides a date and a budget. | `page:services-organize-it-all:3` https://oxdrum.com/services/organize-it-all | Organize it all starts from the client giving a date and a budget. |
| verified | The business plans the event. | `page:services-organize-it-all:3` https://oxdrum.com/services/organize-it-all | OxDrum plans events, stated directly. |
| verified | The business sources the venue, catering and other vendors. | `owner:scope-vendors` ~/src/oxdrum-site/docs/plans/2026-12-01-oxdrum-v1.md section 8 (scope of organize it all) | Venue, catering, talent and permits are sourced and managed via vendors in Organize it all. |
| verified | The business delivers sound, lighting, stage and power through its production team. | `owner:scope-vendors` ~/src/oxdrum-site/docs/plans/2026-12-01-oxdrum-v1.md section 8 (scope of organize it all) | Delivered by OxDrum through its production team, stated directly. |
| verified | The business works across the Bay Area. | `page:faq:26` https://oxdrum.com/faq | Covers the whole Bay Area. |
| verified | The business works in Sacramento. | `owner:area` ~/src/oxdrum-site/docs/COPY.md#Conventions (Facts block) | Sacramento is explicitly listed as a work area. |
| verified | The business works down to Los Angeles. | `owner:area` ~/src/oxdrum-site/docs/COPY.md#Conventions (Facts block) | Works down to and including Los Angeles. |
| verified | The business's fee is 15% of the total event budget. | `owner:fee` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT, Organize it all) | Owner states fee is 15% of total event budget (for Organize it all). |
| verified | The client provides a date and a budget. | `page:services-organize-it-all:3` https://oxdrum.com/services/organize-it-all | Client gives a date and a budget, stated directly. |
| verified | The business plans the event, sources the vendors and delivers the production. | `page:services-organize-it-all:3` https://oxdrum.com/services/organize-it-all | Stated verbatim on the Organize it all page. |
| verified | Venue, catering, talent and permits are sourced and managed by the business. | `owner:scope-vendors` ~/src/oxdrum-site/docs/plans/2026-12-01-oxdrum-v1.md section 8 (scope of organize it all) | Venue, catering, talent, permits go through vendors that OxDrum sources and manages. |
| verified | Vendors provide the venue, catering, talent and permits. | `page:how-it-works:20` https://oxdrum.com/how-it-works | Page says OxDrum sources and manages them, vendors provide them. |
| verified | The client chooses and signs off on the venue, catering, talent and permits. | `page:how-it-works:20` https://oxdrum.com/how-it-works | Page says 'you choose and sign off' for venue, catering, talent, permits. |
| verified | Sound, lighting, stage and power are delivered by OxDrum through the business's production team. | `owner:scope-vendors` ~/src/oxdrum-site/docs/plans/2026-12-01-oxdrum-v1.md section 8 (scope of organize it all) | Owner states these are delivered by OxDrum through its production team. |
| verified | One team plans the event and produces it. | `page:services-organize-it-all:2` https://oxdrum.com/services/organize-it-all | Stated verbatim on the page. |
| verified | Sound, lighting, stage, power and the run of show are delivered by OxDrum through the business's production team. | `page:services-organize-it-all:5` https://oxdrum.com/services/organize-it-all | Stated directly: OxDrum delivers these through its production team. |
| verified | Venue, catering, talent and permits are sourced and managed through vendors. | `page:services-organize-it-all:6` https://oxdrum.com/services/organize-it-all | Stated verbatim in the evidence. |
| verified | The client tells the business the date, the place, the size and the budget. | `page:services-organize-it-all:9` https://oxdrum.com/services/organize-it-all | Stated directly on the Organize it all page. |
| verified | The business shapes the concept. | `page:services-organize-it-all:10` https://oxdrum.com/services/organize-it-all | 'We shape the concept' stated directly. |
| verified | The business sources venues and vendors. | `page:how-it-works:20` https://oxdrum.com/how-it-works | OxDrum sources and manages venues and vendors in Organize it all. |
| verified | The business writes the run of show. | `page:how-it-works:19` https://oxdrum.com/how-it-works | OxDrum writes the run of show. |
| verified | Vendors are confirmed and the load-in schedule is set. | `page:services-organize-it-all:11` https://oxdrum.com/services/organize-it-all | Stated verbatim. |
| verified | The business runs the production on site. | `page:services-organize-it-all:13` https://oxdrum.com/services/organize-it-all | Evidence states OxDrum runs the production on site. |
| verified | The business clears the production at teardown. | `page:services-organize-it-all:13` https://oxdrum.com/services/organize-it-all | Evidence says the team clears it at teardown. |
| verified | The business sources venues for clients. | `page:how-it-works:20` https://oxdrum.com/how-it-works | With Organize it all, OxDrum sources and manages venue. |
| verified | The business's venues page lists San Francisco venues and what each one requires of production. | `page:venues:1` https://oxdrum.com/venues | Page titled venues and what they require of production, lists SF venues. |
| verified | The venues page includes Fort Mason Festival Pavilion, the Fairmont San Francisco and the Palace Hotel. | `page:venues:17` https://oxdrum.com/venues | All three venues appear on the venues page. |
| verified | The client chooses and signs off on the venue. | `page:how-it-works:20` https://oxdrum.com/how-it-works | Evidence says you choose and sign off. |
| verified | The business's event insurance is active. | `site:coiStatement` https://oxdrum.com/ | Directly stated multiple times. |
| verified | The business issues a certificate of insurance (COI) for each venue. | `site:coiStatement` https://oxdrum.com/ | Directly stated. |
| verified | Some venues also ask vendors such as AV, security and catering for their own certificates. | `page:venues-fort-mason-festival-pavilion:20` https://oxdrum.com/venues/fort-mason-festival-pavilion | Fort Mason requires certificates from vendors (AV, security, catering), which is a venue that does so. |
| verified | The business manages the vendors it sources. | `page:how-it-works:20` https://oxdrum.com/how-it-works | OxDrum sources and manages vendors, specifically under Organize it all. |
| verified | Organize it all fits clients who have a date and a budget and no venue or vendors yet. | `owner:mode-organize` ~/src/oxdrum-site/docs/COPY.md#Conventions (decision rule) | Stated nearly verbatim. |
| verified | Clients who already have a booked venue and their own vendors should look at the Production only service. | `page:services-event-production:16` https://oxdrum.com/services/event-production | Production only fits booked venue plus own vendors. |
| verified | Clients who have one room and a simple program should look at the Gear and crew service. | `owner:mode-gear` ~/src/oxdrum-site/docs/COPY.md#Conventions (decision rule) | Gear and crew fits one room and a simple program. |
| verified | Organize it all covers concept, venue sourcing, vendor management, the run of show and production. | `page:faq:8` https://oxdrum.com/faq | Scope list stated verbatim. |
| verified | Venue, catering, talent and permits go through vendors the business sources and manages. | `owner:scope-vendors` ~/src/oxdrum-site/docs/plans/2026-12-01-oxdrum-v1.md section 8 (scope of organize it all) | Stated directly; sourcing and managing applies in Organize it all. |
| verified | Sound, lighting, stage and power are delivered by OxDrum. | `owner:scope-vendors` ~/src/oxdrum-site/docs/plans/2026-12-01-oxdrum-v1.md section 8 (scope of organize it all) | OxDrum delivers sound, lighting, stage, power through its production team. |
| verified | The business's fee is 15% of the total event budget. | `owner:fee` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT, Organize it all) | Owner states the 15% fee for Organize it all only; the claim gives no scope. |
| verified | The budget includes production. | `owner:fee` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT, Organize it all) | Owner states the budget includes our production. |
| verified | The quote lists vendor costs, production and the business's fee as separate lines. | `owner:fee-lines` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT) | Owner states the quote lists vendor costs, production and fee separately. |
| verified | The business is based in the Bay Area. | `page:areas:2` https://oxdrum.com/areas | Site says based in the Bay Area, our home base. |
| verified | The business works in Sacramento and down to Los Angeles. | `owner:area` ~/src/oxdrum-site/docs/COPY.md#Conventions (Facts block) | Owner and site state work in Sacramento and down to Los Angeles. |
| verified | The business starts from the client's date and budget. | `page:services-organize-it-all:3` https://oxdrum.com/services/organize-it-all | Planning starts from a date and a budget. |
| verified | The price is 15% of the total event budget. | `owner:fee` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT, Organize it all) | 15% applies to Organize it all only; the claim gives no scope. |
| verified | The budget includes production. | `owner:fee` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT, Organize it all) | Owner states the budget includes our production. |
| verified | The quote lists vendor costs, production and the fee as separate lines. | `owner:fee-lines` ~/src/oxdrum-site/docs/COPY.md#Conventions (BILLING_TEXT) | Owner statement matches the claim exactly. |
| verified | The service area is the whole Bay Area, Sacramento and down to and including Los Angeles. | `page:faq:26` https://oxdrum.com/faq | FAQ states this scope verbatim; owner and areas page agree. |
| verified | The business's home base is the Bay Area. | `page:areas:2` https://oxdrum.com/areas | Areas page says the business is based in the Bay Area and calls it the home base. |
| verified | The business's event insurance is active. | `owner:insurance` ~/src/oxdrum-site/docs/COPY.md#Conventions (Insurance, owner 2026-12-02) | Owner and site state event insurance is active. |
| verified | The business issues a certificate of insurance (COI) for each venue. | `owner:insurance` ~/src/oxdrum-site/docs/COPY.md#Conventions (Insurance, owner 2026-12-02) | Owner and pages state a COI is issued for each venue. |

## Caught by the fact-checker in the first draft (not in the final page)

| verdict | claim | why |
|---|---|---|
| no_evidence | One team plans the event and produces it, so the client does not coordinate separate companies. | One team is stated; 'client does not coordinate separate companies' is not stated. |
| no_evidence | The business shortlists venues based on the client's date, size and budget. | Shortlisting is stated, but not that it's based on date, size and budget. |
| no_evidence | The business starts from the date and budget the client emails. | Evidence says client gives date and budget, but not that they email it; quote form is the channel. |
| no_evidence | To book, email hello@oxdrum.com with the date and the budget. | Email is a booking route, but nothing says to include date and budget in the email, or that booking is by email with those details. |

## Questions for the client (facts that would complete this page)

- What is the usual lead time between the first email and the event date for a corporate offsite?
- What is the minimum event budget you take on for Organize it all?
- Is there a phone number clients can call to book?
- On what basis do you shortlist venues for a client (date, size, budget, or other factors)?

## AI-tell scan

clean

Nothing here is published. Approve with: `oxanswer approve 20261204-1249-oxdrum act-06 --by <name>`
