# Overview — build spec (2026-12-04, for the 17:00 projector demo)

The Overview is one composed screen, no scroll, read in one glance: **what the
business's AI visibility is, who gets named instead, where the run stands, and
the one thing a human does next.** It replaces the current five equal stat
cards over an empty page.

Example values below are the OxDrum run `20261204-1249-oxdrum` as rendered at
13:32; every number is read from the run files named in each block, never typed
into a template.

## 1. The headline (superseded 12-04: the figure is the headline)

The owner's 12-04 words: people look, they do not read. The sentence above the hero repeated the hero figure,
so it is gone from a measured run. The `<h1>` is the company name in the page head; the hero figure says what it
counts:

- Named 0 times: **0** "of 120 answers name OxDrum"
- Named N > 0 times: **43** "of 120 answers name Acme Garage"

The one fact the sentence added, the question count, moves into the meta line: `acme-garage.test · Springfield · 15 questions`
(engines are listed right below; the date is in the Check select). A run with no measurement keeps a one-line `<h1>`
("No measurement yet for X."); the manual-check page keeps its own headline.

## 2. Layout

12-column grid, gap 24, inside go-panel's content column (max-width 1400,
gutter 32). The grid is viewport-fit: `height: calc(100dvh - 64px)`,
`grid-template-rows: auto minmax(0, 1.5fr) auto minmax(0, 1fr)`,
every block `min-height: 0; overflow: hidden`. Present in browser full screen.

```
┌──────────────────────────────────────────────────────────────────────────────┐
│ A  OxDrum                                                    [OxDrum][Acme]│  56
├───────────────────────────────────────────────┬──────────────────────────────┤
│ B1  HERO (7 cols)                             │ B2  NAMED INSTEAD (5 cols)   │
│                                               │                              │
│  AI assistants answered 15 buyer questions    │  Named instead of OxDrum     │
│  120 times. They never named OxDrum.          │                              │
│                                               │  OxDrum             0 of 120 │
│   0   of 120 answers                          │  ─────────────────────────── │
│  ───                                          │  Entire Productions      15  │
│                                               │  ████████████░░░░░░░░░░░░░░  │
│  ChatGPT   Claude   Gemini   Perplexity       │  ABCey Events            11  │
│  0 of 30   0 of 30  0 of 30  0 of 30          │  █████████░░░░░░░░░░░░░░░░░  │
│                                               │  AVT Productions          9  │
│  oxdrum.com · Springfield · Dec 4, 12:49    │  … 5 rows                    │
│                                               │  Most cited source:          │
│                                               │  stagelightsandsound.com 36  │
├───────────────────────────────────────────────┴──────────────────────────────┤
│ C  LOOP (12 cols)                                                            │
│  ✓ Measure ── ✓ Diagnose ── ● Interview ── ● Fix ── ○ Apply ── ○ Re-measure ↺│
│  0 of 120     6 gaps        0 of 15        6 ready   0 applied  not run yet  │
│                             answered       8 need facts                      │
├──────────────────────────┬───────────────────────────┬───────────────────────┤
│ D1  WHY (4 cols)         │ D2  YOUR MOVE (4 cols)    │ D3  PROOF (4 cols)    │
│ Why assistants pick      │ 6 drafts are ready for    │ 403 claims checked    │
│ someone else             │ your approval             │ against a source      │
│ 1 Corporate event prod…  │ [ Review 6 drafts ]       │ 39 removed as         │
│ 2 Sound and lighting…    │                           │ unsupported           │
│ 3 Production only: out…  │ 15 expert questions       │ 774 agent steps       │
│ All 6 gaps →             │ unblock 8 more drafts     │ $30.41 · full trace → │
│                          │ Answer questions →        │                       │
└──────────────────────────┴───────────────────────────┴───────────────────────┘
```

Exact geometry (CSS px; rows B and D flex with the `fr` rows above, the figures
are the result at each size):

| | 1512 × 945 | 1920 × 1080 |
|---|---|---|
| Content width (as go-panel renders it today) | 1228 | 1336 (centred) |
| Column / gap | 80 / 24 | 89 / 24 |
| B1 hero (7 cols) | 706 wide | 769 wide |
| B2 named instead (5 cols) | 498 wide | 543 wide |
| D1 / D2 / D3 (4 cols each) | 393 each | 429 each |
| Row A header | 56 | 56 |
| Row B hero | 390 | 462 |
| Row C loop | 112 | 120 |
| Row D | 251 | 306 |
| Sum + 3 gaps + 64 page padding | 945 | 1080 |

Surfaces: B1 has **no card** (text on `--bg-base`; the hero is type, not a box).
B2, D1, D2, D3 are `.pm7-card` (one level, never nested). C is not a card: a
1px `--border` rule above and below the row.

## 3. Blocks: content and data source

**A — Header.** Page title = business name (`brief.business.name`), canon
`.page-header h2`. Right: run switcher as `.filter-chip`s (existing). The Reviewer
field is not on the Overview: nothing here records a name.

**B1 — Hero.** Headline (section 1). Then the hero figure: the number
`overall.named` with the phrase "of 120 answers" set beside it on the baseline.
Then four engine cells in a row: engine display name over `named of total`
(`visibility.json` `per_engine[e].named/.total`). Cells are plain text links to
`/queries/?engine=<e>`. No bars and no CI here: the current bar paints an
accent segment at 0% (it draws the CI upper bound) and reads as "11% named".
The interval lives on Visibility. Meta line last.

**B2 — Named instead.** Title "Named instead of OxDrum" (17 px). First row is
the target itself, accent text, `0 of 120`, above a 1px rule. Then the top 5 of
`visibility.json` `competitors[]`: name, count of answers
(`round(rate × overall.total)`), and a 6 px bar: track `--track`, fill
`--text-secondary`, width = count / top count. Footer line: "Most cited
source: `cited_domains[0].domain` · `count`", linking to Visibility. The whole
card links to `/visibility/`. When the target is named, its row gets a bar in
`--accent` and sorts by count with the rest.

**C — Loop.** Six steps in one row joined by a 1px `--border` line, closing
with `↺` after Re-measure. Each step: glyph, label (17 px, 600), live value
(15 px). Each step is a link to its page.

| Step | Value | Source | Page |
|---|---|---|---|
| Measure | `0 of 120 named` | `visibility.json` `overall` | Queries |
| Diagnose | `6 gaps` | `diagnosis.json` `len(gaps)` | Why |
| Interview | `0 of 15 answered` | `interview.json` `questions[]` with a saved answer | Expert interview |
| Fix | `6 ready · 8 need facts` | `fixes.json` `drafts[].status` (`ready`, `needs_facts`) | Fixes |
| Apply | `0 applied` | approved = `fixes.json` `drafts[].approval.state` (with `.by`, `.at`); applied = `apply/<action_id>.json` exists | Fixes |
| Re-measure | `not run yet` or `0 → 7 of 120` | a second `visibility.json` for the same business | Queries |

States (glyph + word, never colour alone):
- **done** `✓`, text `--text-primary`.
- **waiting on you** `●` in `--warning`, label `--text-primary`. Applies to
  Interview while a question with `blocks_draft` is unanswered, to Fix while
  a ready draft is unapproved, to Apply while an approved draft is not
  applied. The `.badge-warning` "Your move" sits on **one** step only: the
  step the D2 rule picks.
- **running** `◐` in `--accent-text`, value replaced by the agent's current
  action from the last `trace.jsonl` line; the row polls with the existing
  `hx-trigger="every 3s"` fragment.
- **upcoming** `○`, label and value `--text-secondary`.

**D1 — Why.** Title "Why assistants pick someone else". Top 3 of
`diagnosis.json` `gaps[]` (order as stored): the `job` text clamped to one
line, with `len(query_ids)` "queries" at the right. Above the list, one line
only when crawlability has a failure ("GPTBot is blocked in robots.txt" as a
`.notice-danger`); when everything passes the line is absent. Footer link
"All 6 gaps".

**D2 — Your move.** The only primary button on the screen. One rule picks it,
first match wins:
1. approved drafts not applied → "Apply N approved drafts" → Fixes
2. ready drafts not approved → "Review N drafts" → Fixes (filter ready)
3. blocking questions unanswered → "Answer N questions" → Expert interview
4. otherwise → no primary; the sentence states what is next ("Everything
   approved is applied. Re-measure to see the change.") with a secondary
   "Open queries". A Re-measure button is later work: the panel has no
   measure action today and a measurement spends API money.

The same precedence orders the Fixes page sections and the Queries "Next
step" column; one function computes it.

Above the button, one sentence stating it ("6 drafts are ready for your
approval", 22 px, 650). Under it, the next item in the list as a text link
with its consequence: "15 expert questions unblock 8 more drafts". Sources:
`fixes.json` `drafts[].status` and `.approval`, `interview.json`
`questions[].blocks_draft` (10 of the 15 block a draft in this run).

**D3 — Proof.** Four figure lines, figure in 22 px 650 tabular, label 15 px:
`403` claims checked against a source · `39` removed as unsupported
(`fixes.json` `len(drafts[].claims)` and `len(drafts[].removed_claims)`, the
same totals the trace's fix summary prints) · `774` agent steps (`trace.jsonl` line count) · `$30.41` run cost
(sum of `cost_usd` in `trace.jsonl`). Footer link "Full trace". When a human
has decided anything, the last decision replaces the cost line:
"Approved by Anna · 14:02" (`fixes.json` `drafts[].approval.by` / `.at`).

## 4. Type (projector)

Sizes are set with `clamp()` between the two reference widths; nothing on this
page is under 13 px, and the 11 px mono-caps micro label is not used here.

| Element | 1512 | 1920 | Weight | Token |
|---|---|---|---|---|
| Hero number | 120 px / 1.0 | 152 px | 650, tabular, −.03em | `--text-primary` |
| "of 120 answers" beside it | 28 px | 34 px | 500 | `--text-secondary` |
| Headline `<h1>` | 30 px / 1.2, max 22ch per line ≈ 2 lines | 38 px | 650, −.012em | `--text-primary` |
| D2 sentence, D3 figures | 22 px | 26 px | 650 | `--text-primary` |
| Engine names, loop labels, card titles | 17 px | 20 px | 600 | `--text-primary` |
| Values, list rows, counts | 15 px | 18 px | 400 | `--text-primary` |
| Meta, footers | 13 px | 15 px | 400 | `--text-secondary` |

Font: `--font-sans` for everything, hero number included. `--font-mono` does
not appear on the Overview (the current mono stat values are the "generated
dashboard" tell).

## 5. Colour (go-panel tokens only)

- Grounds `--bg-base` page, `--bg-raised` cards, `--border` 1px. No shadows, no gradients.
- **Zero is not an error.** The hero number is `--text-primary`. No red, no orange on "0".
- `--accent` appears three times at most: the primary button, the target's row
  in B2 (`--accent-text`), the running step glyph. Links are `--accent-text`.
- Competitor bars are neutral (`--text-secondary` on `--track`): competitors
  never get the accent or a status colour.
- `--warning` / `.badge-warning` only on "Your move" loop steps. `--negative`
  only on a blocked crawler notice. `--positive` only on an "Applied" /
  "Approved by" line. With nothing in those states the screen is graphite plus
  one blue button.

## 6. States

- **No run yet:** hero reads "No measurement yet for OxDrum." and the CLI
  command that starts one, as text (no button today); B2/D1/D3 are absent (the hero spans 12 cols); the loop shows
  all steps upcoming.
- **Measured, not diagnosed:** D1 shows "Diagnosis has not run yet"; D2 has no primary.
- **No ready drafts** (the Acme run: 8 drafts, all need facts): D2 rule 3
  applies, "Answer N questions"; the Fix step reads `8 need facts`.
- **No questions:** the Interview step is done with the value `nothing to ask`.
- **Fewer than 5 competitors:** B2 lists what exists; the footer line moves up.
- **Agent running:** loop step in `running`; D2 sentence becomes "The agent is
  drafting fixes" with no primary button; values refresh every 3 s.
- **Named > 0** (Acme, 43 of 120): headline variant 2; the hero number is
  43; engine cells show their counts; the target row in B2 sorts in place
  with an accent bar.
- **Second measurement exists:** hero figure gains a delta line under it
  ("was 0 of 120 on Dec 4"), Re-measure step is done with `0 → 7 of 120`.
- **Narrow (< 1100 px):** the grid stacks B1, B2, C (steps wrap 3 × 2), D2, D1, D3 and scrolls; viewport-fit is dropped.

## 7. Not on the Overview

- The five numbered stat cards ("1 · MEASURE" …) and the sentence under them.
- Per-engine bars, confidence intervals, model ids (`gpt-5.4-mini`), run id.
- Any list of queries, answer text, draft text, interview questions, trace rows.
- The crawler/schema checklist when it passes.
- Mono type, uppercase eyebrows, step numbers, icons in cards, sparklines, percent signs on n ≤ 30.
- A second primary button; green or orange buttons; coloured card borders.

## 8. Build notes

- Reuse: `.page-header`, `.filter-chip`, `.pm7-card`, `.btn .btn-primary`,
  `.badge-warning`, `components.NoticeView`, tokens.
- App-built today, **upstream candidates** for go-panel: the viewport-fit
  overview grid (`.oxa-ov`), the hero figure, the loop row with a value line
  per step (go-panel's `StepperView` has no value line and no link target),
  the ranked bar list in B2 (go-panel's `FunnelView` is the nearest shape).
- One view-model function computes the loop states and the D2 rule; the loop
  and D2 must read the same function so they cannot disagree.
- Acceptance: at 1512 × 945 and 1920 × 1080 `document.documentElement.scrollHeight
  == innerHeight`; the headline, the hero number and the primary button are
  readable in a screenshot scaled to 25%.
