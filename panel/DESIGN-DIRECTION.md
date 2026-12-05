# OxAnswer panel — design direction (2026-12-04)

Scope: the go-panel app in `panel/` (`http://127.0.0.1:8792/admin/`). Reviewed
from `panel/shots/*.png` and `panel/screenshots/light-*.png` (1512 × 945,
light), the run `runs/20261204-1249-oxdrum`, and go-panel's `DESIGN.md`.
The Overview has its own build spec: [`OVERVIEW-SPEC.md`](OVERVIEW-SPEC.md).
This file does not repeat it.

## 1. Verdict

1. What still reads as generated is repetition: one orange badge on every row, mono caps labels, numbered stat cards, a card around every page.
2. The query becomes the spine: Overview says "named or not, who instead, do this now"; Queries is the working table; every other page links to and from a query.
3. "Not named" is the quiet default; colour and badges mark only what differs or waits on a person; one blue primary per region.

## 2. Information architecture

Sidebar, in this order, in three labelled groups (a `shell.NavItem` with `Group` set is the group header; the group caption is go-panel's 11 px micro style):

| Group | Item | The page's job (the decision it drives) |
|---|---|---|
| | **Overview** | One glance: named or not, who instead, where the run stands, the one next action. |
| Measure | **Queries** | Every buyer question × every engine: named or not, who was named, what we are doing about it. Open one to read the answers. |
| Measure | **Competitors and sources** (today "Visibility") | Who the assistants name and which sites they cite, with the measured rate and its interval. Decides which third-party listings and pages to go after. |
| Improve | **Gaps** (today "Why") | Why competitors win each job, with evidence. Decides which fixes are worth approving. |
| Improve | **Expert interview** | Questions only the business can answer. Each answer unblocks named drafts. |
| Improve | **Fixes** | Fact-checked drafts: approve by name, apply as CMS draft. |
| Audit | **Trace** | Every agent step and every human decision, with cost. |

- Sidebar counts (`NavItem` badge, plain number): Expert interview = blocking
  questions unanswered; Fixes = drafts ready and not approved. No count on the
  other items.
- Sidebar icons: remove the Unicode glyphs (`◐ ☰ ◔ ? ✎ ✓ ≡`). They are six
  unrelated shapes from a font fallback. Labels alone, as Linear does for
  second-level items, unless go-panel requires an icon; then one family only.
- "Logout" should leave the sidebar (the panel is loopback-only with no
  login); go-panel renders it unconditionally, so this is later work upstream.
- Run switcher (OxDrum / Acme) stays as `.filter-chip`s in the page header.
- Re-measure is not a page: it is a step on the Overview loop and, once a
  second measurement exists, a delta column on Queries.

Cross-links that make the spine (all joins exist in the data): query →
gap (`diagnosis.gaps[].query_ids`) → fix (`diagnosis.actions[].query_ids`,
`fixes.drafts[].action_id`) → question (`interview.questions[].action_ids`,
`.query_ids`). Every gap, fix and question shows its queries as links to
`/queries/?q=<id>`; every query shows its gap, fixes and questions.

## 3. Pages

Shared page frame, every page: go-panel `.page-header` (business name `h2`,
meta line), then the page's own title as a 17 px section title with its filter
chips on the same row. **The page is not wrapped in one big `.pm7-card`**
(today every page is `oxa-panel pm7-card`): tables and lists sit directly on
`--bg-base` per canon "air and 1px rules before a box". Content max-width
1400; prose blocks max 72ch.

### 3.1 Overview

Built to [`OVERVIEW-SPEC.md`](OVERVIEW-SPEC.md): headline sentence, hero count,
"Named instead" bars, the six-step loop, Why / Your move / Proof. No scroll.

### 3.2 Queries (list)

```
Queries   15                [All 15] [Not named 15] [Named 0] [Draft ready 10] [Needs facts 5]

QUERY                                  CHATGPT CLAUDE GEMINI PERPLEXITY  NAMED    NAMED INSTEAD              NEXT STEP
Corporate event production company     0/2     0/2    0/2    0/2         0 of 8   AVT Productions 5 of 8 +4  Draft ready
in the Bay Area
Who can produce a festival stage…      0/2     0/2    0/2    0/2         0 of 8   Eden USA 6 of 8 +4         Needs 3 answers
…
Each engine answered each question twice. A cell is answers naming OxDrum out of answers given.
```

- Component: `.crm-table` (rows navigate, so not `--static`) with
  `data-stack="cards"`; chips are `.filter-chip` buttons in a GET form
  (existing). Later: a `resource.Resource` (see build list).
- Columns:
  - **Query**: the question text, 15 px, 600 (`.row-name`); wraps to 2 lines.
  - **One column per engine**: `named/runs` as a count, tabular. Zero is
    `--text-secondary` plain text. A cell with at least one naming is
    `--text-primary` 600 on `--accent-soft` (app-built cell class,
    **upstream candidate**: table heat cell). Never a percent, bar or
    interval on n = 2.
  - **Named**: `0 of 8`; with a second measurement, `0 → 3 of 8`.
  - **Named instead**: the top competitor as a count of answers
    (`AVT Productions 5 of 8`) and `+N` for the rest. Counts, not "75%".
    One source for every competitor figure in the panel: `visibility.json`
    (`competitors[]` overall, `per_query[].top_competitors` per query,
    count = rate × total). The page does not recount from `answers.jsonl`
    or `diagnosis.query_summary`; today those give 75% where
    `visibility.json` gives 62.5% for the same query.
  - **Next step**: plain text link, derived per query from its fixes and
    questions: `Draft ready` → Fixes; `Needs 3 answers` → Expert interview;
    `Approved`; `Applied`; `No fix planned`. `.badge-warning` only on
    `Needs N answers`; `.badge-positive` only on `Applied`.
- **Drop a column whose value is the same on every row**: `Set` (all
  "vendor") and `Rank` (all "—") are not rendered; when sets differ, Set
  becomes filter chips, not a column. Rank appears only when a rank exists.
- Chips carry counts; the "Not named" chip replaces any per-row "not named" badge.
- Footnote: the one sentence above, 13 px `--text-secondary`.
- States: no measurement → "No measurement yet." as text (a Measure button
  is later work); measuring → rows appear as answers land, cells not
  yet answered show `·`, header shows "62 of 120 answers in"; filter with no
  rows → "No queries match. Show all." (link).

### 3.3 Query detail (`/queries/?q=O01`)

```
‹ All queries                                                        ‹ Previous   Next ›
Corporate event production company in the Bay Area
Named in 0 of 8 answers. Named instead: AVT Productions (5), Entire Productions (4), GEO Events (4).

┌ Answers ──────────────────────────────────────────┐  ┌ What we are doing about it ────┐
│ [All 8] [ChatGPT 2] [Claude 2] [Gemini 2] [Perpl 2]│  │ Gap                            │
│                                                    │  │ Corporate event production in  │
│ ▾ ChatGPT · run 1 · not named · 9 companies named  │  │ the Bay Area…            →     │
│   Here are some solid corporate event production   │  │ Fixes                          │
│   companies in the Bay Area…                       │  │ Extend /events/corporate       │
│   Sources cited: indigolive.com · seriesgroup.com… │  │   Needs facts · 4 questions    │
│ ▸ ChatGPT · run 2 · not named · 7 companies named  │  │ Add Organization schema  Ready │
│ ▸ Claude · run 1 · not named · 6 companies named   │  │ Expert questions (4)           │
│ …                                                  │  │ How many weeks before…         │
└────────────────────────────────────────────────────┘  │ Sources cited for this query   │
                                                        │ stagelightsandsound.com  5     │
                                                        └────────────────────────────────┘
```

- Grid 8 / 4 columns, gap 24. Left: answers, no card. Right: one `.pm7-card`
  rail, `position: sticky; top: 24px`, with four `.detail-section-title`
  groups (Gap, Fixes, Expert questions, Sources cited). The current "This
  query feeds" list of nine blue lines becomes this rail.
- Summary sentence under the title replaces the `O01 · set vendor` meta line
  (ids are not shown to the user).
- Engine chips filter the answers (GET param). Each answer is a native
  `<details>`; the first is open. The `<summary>` line carries what differs:
  engine, run, `named at position 2` or `not named`, how many companies were
  named. Body: the answer text at 15 px / 1.6, max 72ch, rendered markdown;
  the target's name wrapped in `<mark>` (`--accent-soft` ground,
  `--accent-text`); then "Sources cited" as a wrapped list of domains
  (`answers.jsonl` `cited_urls`).
- Engine display names are proper names (ChatGPT, Claude, Gemini,
  Perplexity), not the lowercase keys. Model ids appear once, on Competitors
  and sources.
- The `not named` gray badge on every answer goes away (it is in the summary
  text); a `.badge-positive` "named" appears only on an answer that names the target.
- States: no answers for an engine → "Perplexity returned no answer for this
  run." in the list; query with no gap or fix → rail says "No fix planned for
  this query yet."

### 3.4 Competitors and sources

```
OxDrum was named in 0 of 120 answers.   95% interval: 0% to 3.1% (see note)

ENGINE       MODEL              NAMED      INTERVAL
ChatGPT      gpt-5.4-mini       0 of 30    0% to 11%
Claude       claude-sonnet-5-5  0 of 30    0% to 11%
…
┌ Named instead (8 cols) ───────────────────┐ ┌ Sources cited (4 cols) ────────┐
│ COMPANY            ANSWERS   ENGINES       │ │ DOMAIN                  CITES  │
│ Entire Productions 15 ████   Gemini, Perpl │ │ stagelightsandsound.com    36  │
│ ABCey Events       11 ███    3             │ │ nextlevelproduction…       23  │
└────────────────────────────────────────────┘ └────────────────────────────────┘
```

- Engines become a `.crm-table--static` (four rows), not four full-width
  bars. **Remove the bar that paints an accent segment at 0%**: it draws the
  interval's upper bound as if it were the rate.
- Interval: render `ci_low`/`ci_high` (Wilson) with the run's own caveat as
  the note line: "Answers to one question are correlated, so the true
  interval is wider." Do not render `boot_ci_*` while it is 0 to 0: it would
  print as certainty.
- "Named instead": `.crm-table--static`, count of answers with a 6 px
  neutral bar (`--text-secondary` on `--track`), engines as names. The
  target's own row is first, `--accent-text`. A competitor row links to
  Queries filtered by that competitor (later).
- "Sources cited": `visibility.json` `cited_domains`. One line above it says
  why it matters: "Assistants quote these sites. A listing or mention there
  is a fix." Domains that are directories or third parties (not competitor
  sites) are what a marketer acts on; marking them is later work.

### 3.5 Gaps

- Top: crawlability. Passing → one 13 px line of plain text: "All 10 AI
  crawlers allowed, llms.txt and sitemap present, 7 schema types." with a
  `<details>` for the list. Failing → `components.NoticeView` (`NoticeDanger`)
  naming the blocked crawler. The green badge strip goes away.
- List: `components.QueueList`. Per gap: `Title` = the job; `Subtitle` = why
  the competitor wins, clamped to 2 lines; `Meta` = `3 queries` (link to
  Queries filtered to them); `Secondary` = its fix and state ("Extend
  /events/corporate · needs facts"); row action: `Open fix` (secondary). `Evidence (9)` is a `<details>` under
  the row, app-built (`QueueRow` actions are links or posts only).
- The "Page partly answers it" badge appears only when gaps differ in kind;
  today all are the same, so it becomes the list's subtitle ("6 jobs where
  the page partly answers the question").
- States: diagnosis not run → "Diagnosis has not run for this measurement."
  as text; no gaps → "No gaps found: every measured query has a page that
  answers it."

### 3.6 Expert interview

```
Expert interview   0 of 15 answered · 10 unblock a draft      [Unblock a draft 10] [Other 5] [Answered 0]

What is the lowest price you would quote for the small Gear and crew package, and what does it cover?
Unblocks: Extend /services/gear-and-crew · Pricing page          ▸ Why we ask
[ textarea                                                   ]
[Save answer]
────────────────────────────────────────────────────────────
…
┌ sticky footer ──────────────────────────────────────────────────────────────┐
│ 2 answers saved. Re-drafting updates 3 drafts.            [Re-draft with answers] │
└──────────────────────────────────────────────────────────────────────────────┘
```

- One column, max 72ch for question and textarea (today the textarea is
  920 px wide). Questions separated by a 1px `--border-subtle` rule, 40 px apart.
- Question text 17 px 600. Under it, "Unblocks:" with the drafts as links
  (`action_ids`): the consequence of answering, which is what moves a busy
  expert. `q-01 · number` and the per-row "blocks a draft" badge go away
  (the chips carry that split).
- Textarea `.pm7-input`, label = the question (`aria-labelledby`), placeholder
  an example of the answer kind ("For example: from $450, covers two
  speakers, a mixer and one technician for 4 hours").
- `Save answer` is `.btn-secondary`; after save the row shows "Saved 14:02"
  and the answer as text with an `Edit` ghost link.
- The page's one primary, `Re-draft with answers`, sits in a sticky footer
  bar (`--bg-raised`, 1px top `--border`); disabled with its reason until one
  answer is saved.
- States: no questions → "Every draft in this run was written from facts
  already on the site. Nothing to ask."; all answered → footer primary only.

### 3.7 Fixes

```
Fixes   14            [Ready 6] [Needs facts 8] [Approved 0] [Applied 0]

Ready for approval
  Add Organization/LocalBusiness and Service schema across job pages
  Schema · 4 claims checked · 0 removed · 3 queries           [View draft] [Approve] Reject
  …
Needs expert facts
  Extend /events/corporate: Bay Area corporate production, product launches, holiday parties
  Page · 60 claims checked · 3 removed · 4 open questions     [View draft] [Answer 4 questions]
```

- Component: `components.QueueList` in sections titled by state, in the
  order Approved-not-applied, Ready, Needs facts, Applied. Section titles
  replace the per-row "needs facts" badge and the per-row orange "Waiting
  for a human".
- Row: `Title` = fix title; `Meta` = kind as a word (`extend` → Page, `schema` → Schema, `listing` → Listing, `llms_txt` → llms.txt)
  · `60 claims checked · 3 removed` · queries count (link). Kind is text, not
  a gray mono badge.
- Actions (`components.PostAction`, CSRF): Ready → `Approve` is
  `.btn-primary .btn-sm`, `View draft` `.btn-secondary .btn-sm`, `Reject` a
  ghost. Needs facts → `Answer N questions` `.btn-secondary` (link to the
  interview filtered to this fix); approving the verified part is offered
  inside the draft view, not on the row. Approved → `Apply as CMS draft`
  primary. Applied → no button; "Applied by Anna · 14:10" and the CMS link.
- Approving without a reviewer name: the error renders under the pressed
  button ("Enter your name in Reviewer to approve") and focus moves to the
  field. The Reviewer label is sentence case 13 px (not mono caps), and the
  field shows only on pages whose actions record a name: Fixes, the draft
  view, and Expert interview if answers are attributed.
- Every action that shells out (Approve, Apply, Re-draft) has three visible
  states at the pressed button: pending (button disabled, label "Approving…",
  `.badge-info` Running on the row), done (the row moves to its new section
  with "Approved by NAME · time"), failed (`NoticeDanger` under the row with
  the CLI's last line and a Retry). A press never ends in silence.

**Draft view** (the strongest screen; keep its sentence-level check):

- Sticky top bar: back link, fix title, `60 checked · 3 removed · 4 open`,
  `Approve` / `Reject`.
- 8 / 4 grid. Left: the draft at 15 px / 1.6, max 72ch. Verified sentences
  keep the `--positive-bg` ground, removed sentences `--negative-bg` +
  strikethrough, connective text plain: this is status colour used for
  status. Each checked sentence is a link to its claim (`#c-12`).
- Right rail, sticky: the claim list with provenance in view, not on hover:
  claim text clamped to 2 lines, verdict, source as a link (`claims[]`
  `source_url`, `fact_ids`, `check_note`). The selected claim is highlighted
  with `:target` (CSS only, no script). **Upstream candidate**: provenance rail.
- Legend line reads "Green: checked against a source. Struck through:
  removed, no source." "Hover a sentence for the check." goes away.

### 3.8 Trace

- Component: `components.Timeline` (replaces the hand-built dot list).
- Header: `786 steps · $30.41 · 50 min` (line count, summed `cost_usd`, first to last `ts`); chips: `All`, `Human decisions`,
  then stages (`Measure`, `Diagnose`, `Fix`).
- Human decisions are `TimelineItem`s with `Author` set and a
  `TimelineChip` ("Approved", positive tone); they are the reason the page
  exists and are listed first under the `Human decisions` chip.
- Rows are sentences. Raw payloads (`done: {"drafts": 14, "ready": 6, …}`)
  render as "Fix stage done: 14 drafts, 6 ready, 8 need facts, 403 claims
  checked, 39 removed." Fourteen consecutive `gate` rows collapse into one
  row with a `<details>`. Snake-case keys (`needs_facts`) never reach the screen.
- States: run in progress → newest row first, polled every 3 s (existing).

## 4. Visual rules

**Colour: go-panel graphite tokens only.**

| Was | Now |
|---|---|
| Orange/amber highlight on every row ("needs facts", "blocks a draft", "Waiting for a human", "Page partly answers it") | A section title or a filter-chip count. `.badge-warning` only where one row differs from its neighbours because a person must act. |
| Green buttons (old UI `.btn.ap`) | `.btn-primary` (`--accent` blue), one per region. |
| Green "all crawlers allowed" badge strip | Plain 13 px text; colour only on failure (`NoticeDanger`). |
| Blue bar at 0% | No bar. Counts as text; neutral bars only for ranked competitor lists. |
| Blue link stacks (nine links in a column) | Grouped rail with section titles; link colour only on the item name. |

- `--accent` is interaction only: primary button, active nav, active chip,
  links, the target's own row or `<mark>`. Under 10% of any screen.
- Status roles: positive = applied / approved / checked sentence; warning =
  waiting on a person; negative = removed claim, blocked crawler, failed
  step; info = agent running. `special` (orange) is not used in this app.
- Competitors are always neutral. Zero is never red.
- No gradients, shadows, glows, tinted card borders or side stripes.

**Type: go-panel scale, unchanged** (page title 22 / section 17 / body 15 /
meta 13 / badge 12 / micro 11), `--font-sans`. `--font-mono` only for real
identifiers the user copies (a URL path, a model id) and go-panel's own table
heads. No mono for numbers, labels, badges-as-decoration or stat values. The
Overview alone uses the projector sizes in its spec. For the demo, show the
other pages at browser zoom 125%; the Queries table must hold at 1200 CSS px
(sidebar collapsed).

**Buttons.**

| Level | Class | Use | Limit |
|---|---|---|---|
| Primary | `.btn .btn-primary` | The step that moves the run: Review drafts, Approve, Apply as CMS draft, Re-draft with answers. | One per page region; on list rows only in the section whose rows are ready. |
| Secondary | `.btn .btn-secondary` | View draft, Save answer, Answer N questions, Open fix. | |
| Ghost | `.btn .btn-ghost` | Reject, Edit, Back, Previous / Next. | |
| Danger | `.btn .btn-danger` | Not used: nothing here is destructive (a reject is reversible). | |

**Badges allowed** (closed list, built from a `switch`, sentence case):

| Badge | Class | When |
|---|---|---|
| Named | `.badge-positive` | An answer or query that names the target. |
| Applied / Approved by NAME | `.badge-positive` | A fix after the human step. |
| Your move / Needs N answers | `.badge-warning` | Only on the row or step waiting on a person, and only when its siblings are not all in the same state. |
| Removed / Blocked / Failed | `.badge-negative` | A removed claim count > 0 in the draft view, a blocked crawler, a failed stage. |
| Running | `.badge-info` | The stage the agent is in right now. |

Not badges: kind (extend, schema), ids (q-01, act-03, O01), "not named",
answer kind (number, fact), set names. They are text or they are not shown.

**Copy.** Sentence case. Counts over percents when n ≤ 30. Engines by proper
name. No internal ids, no snake_case, no "Hypothesis:" prefixes. A number says
what it counts ("403 claims checked against a source").

## 5. Build list

One builder until 15:45. Order is the order to build in.

**Must ship by 15:45**

| # | Item | Size |
|---|---|---|
| 1 | Overview rebuilt to `OVERVIEW-SPEC.md` (hero, named instead, loop, three cards, viewport-fit). | M |
| 2 | Queries list and detail: drop constant columns, counts not percents, Named instead and Next step columns, chips with counts; detail gets the summary sentence, the right rail, collapsed answers with a summary line, `<mark>` on the target, proper engine names. | M |
| 3 | Repetition sweep: remove uniform badges and "Waiting for a human" from Fixes, Interview, Gaps; section titles and chips carry the state; kind and ids out of badges. | S |
| 4 | Fixes grouped by state with one primary per ready row; error under the pressed button when the reviewer name is missing. | S |
| 5 | Competitors and sources: engines as a 4-row table, remove the 0% accent bar, competitor counts with neutral bars, cited-domains table, interval note. | S |
| 6 | Frame: remove the page-wide `pm7-card` wrapper, nav order and renames, remove nav glyph icons, Reviewer label in sentence case and only on Fixes. | S |
| 7 | Trace: raw JSON and snake_case rows rendered as sentences; steps, cost in the header. | S |

**Later**

| Item | Size |
|---|---|
| Draft view provenance rail with `:target` selection (upstream candidate). | M |
| Interview: 72ch column, "Unblocks" links, sticky Re-draft footer, saved state. | S |
| Trace on `components.Timeline`, Human decisions chip, collapsed gate rows. | S |
| Sidebar groups and counts (`NavItem` badge); remove Logout (go-panel always renders it: upstream option). | S |
| Measure / Re-measure / Diagnose buttons (new server actions; a measurement spends API money, so behind a confirm with the cost). | M |
| Re-measure: second measurement, delta on the Overview hero and the Queries Named column. | M |
| Queries as a `resource.Resource` with `Views` for the chips and a Detailer page (needs the current run passed to the Lister). | M |
| Keyboard layer: `j`/`k` rows, `Enter` open, `[`/`]` previous and next query, `g` then a letter for pages; one served script, no inline handlers (upstream candidate). | M |
| Competitor filter on Queries; third-party versus competitor marking on cited domains. | S |
| Dark theme pass of the new blocks; stacked layout under 1100 px. | S |
| Upstream to go-panel: stepper with value line and link, table heat cell, ranked bar list, provenance rail, viewport-fit dashboard grid. | M |

## 6. Anti-list (delete)

- The five numbered stat cards on Overview ("1 · MEASURE" …) and the
  sentence under them.
- The page-wide card: `oxa-panel pm7-card` around each page.
- Mono type on stat values, badges and labels; uppercase mono "REVIEWER".
- A badge that is identical on every row: "needs facts", "blocks a draft",
  "Page partly answers it", "not named", "extend" / "schema".
- "Waiting for a human" in orange under every fix.
- The accent bar segment at 0% and the per-engine full-width bars.
- Percentages on small counts ("AVT Productions 75%", "0%" beside "0 of 30").
- Columns with one value on every row (Set, Rank).
- Internal ids on screen: `O01`, `q-01 · number`, `act-14`, run ids in the
  page meta, `set vendor`.
- Raw JSON and snake_case in the trace.
- Unicode glyph nav icons.
- "Hover a sentence for the check." (provenance must be visible without hover).
- Hand-built twins of go-panel components: the trace dot list
  (`components.Timeline`), gap and fix cards (`components.QueueList`),
  status text classes `oxa-wait` / `oxa-ok` / `oxa-err` (badges or
  `NoticeView`), `oxa-big` / `oxa-hero-n` stat blocks outside the Overview.
- Any second primary button in one region; any green or orange button.
