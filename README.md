# OxAnswer

**Measure whether ChatGPT, Gemini, Claude and Perplexity name a local business, find out why a rival is named instead, and fix it with claims a person has approved.**

![Python](https://img.shields.io/badge/Python-3.12%2B-3776AB?logo=python&logoColor=white)
![Go](https://img.shields.io/badge/Go-workflow%2C%20MCP%20and%20panel-00ADD8?logo=go&logoColor=white)
![License](https://img.shields.io/badge/license-Apache--2.0-blue)

Built by Anatoly Koptev for the super{set} "Making Agents Reliable in the Enterprise" hackathon ([submission](SUBMISSION.md)). Python pipeline, Go workflow with an MCP server, Go operator panel. The repo ships one complete, real run (OxDrum, an event-production company) so every screen and number below can be opened and checked.

![Overview: the first measurement for OxDrum, named in 0 of 120 AI answers, with the rivals that are named instead](docs/img/oxdrum-overview.png)

## What it does

1. **Measures.** Asks four AI engines the questions a company's buyers ask, several times each, and counts how often the company is named. Every rate carries a 95% Wilson interval; a re-measure gets a verdict (`outside_noise_up`, `outside_noise_down`, `within_noise`, `too_few_runs`) from a question-level bootstrap.
2. **Diagnoses.** Checks what AI bots can read (robots rules, `llms.txt`, sitemap, schema), shows per question which rival is named and the page that earns it, and turns the third-party sources the engines cite into off-site actions per channel (directory, marketplace, media, community, video).
3. **Fixes.** A writer drafts pages and edits from sourced facts only. Every claim is checked against its source: numbers, prices, phones, hours and links by deterministic code, meaning by a separate verifier model. A claim with no support is removed, not softened.
4. **Asks the experts.** What public pages cannot answer becomes interview questions for the company's own people; their answers become the strongest facts in the drafts.
5. **Stops for a person.** Two human gates, a named operator approving drafts and a named person confirming the publish after a green preflight and a dry-run diff. Both go into an audit chain. The model cannot approve: no approve tool exists in the MCP server.

## Result on the demo company

First API check of OxDrum: 4 engines, 15 questions, 2 runs each, 120 answers. OxDrum is a new site and is named in 0 of 120 (95% interval 0% to 3.1%, `runs/20261204-1249-oxdrum/visibility.json`). The pipeline then produced 6 gaps, 14 planned fixes and 14 drafts, 6 ready for approval and 8 waiting on facts only the owner knows, with 403 claims verified against their sources (`diagnosis.json`, `fixes.json`). The run stopped at the approval gate, as designed.

## A live client run

The same panel on a real client run: Ki-Sol Performance, a San Francisco shop for electrical diagnostics and module programming, measured over 20 buyer questions asked twice to 4 assistants, 160 answers. The assistants name Ki-Sol Performance in 21 of them and name the rivals that win the rest; the panel lists those rivals, the pages and sources behind each one, and the 11 gaps where a rival's page says something the client's does not.

![Overview: Ki-Sol Performance named in 21 of 160 AI answers, 11 gaps found and the next step waiting on the client's answers](docs/img/kisol-overview.png)

![Competitors and sources: the businesses the assistants name, how often, and on which engines](docs/img/kisol-competitors.png)

![Gaps: for each buyer question, who the assistants name instead, what that page says and what the client's page does not yet cover](docs/img/kisol-gaps.png)

![Sources the assistants cite, with the community and media sites and the route to get listed on each](docs/img/kisol-sources.png)

**Workflow.** Every step of a run and the point where it waits for a person.

![Workflow: the run stopped at the human approval gate](docs/img/oxdrum-workflow.png)

**Fixes.** Each draft with its verified claims, removed claims and open questions. Nothing is posted for the company; the text is approved first.

![Fixes: drafts waiting for approval](docs/img/oxdrum-fixes.png)

## Architecture

```mermaid
flowchart LR
    A[Measure] --> B[Diagnose] --> C[Interview] --> D[Fix] --> E[Humanize] --> F[Fact-check]
    F --> G{{"Human gate 1<br/>approve drafts"}}
    G --> H[Preflight] --> I{{"Human gate 2<br/>approve publish"}}
    I --> J[Publish] --> K[Re-measure]
    K -. next round .-> A
    classDef gate fill:#fff3cd,stroke:#b8860b,stroke-width:2px,color:#000;
    class G,I gate;
```

- **Python pipeline** (`oxanswer/`): `measure` -> `diagnose` -> `fix`. Stages never call each other. Each reads and writes JSON under `runs/<run_id>/` (formats in `CONTRACT.md`) and appends every step to `trace.jsonl`. Raw engine responses are cached, so a re-run costs nothing.
- **Go workflow and MCP server** (`flow/`): a [go-workflow](https://github.com/anatolykoptev/go-workflow) DAG chains the stages, parks at `waiting_approval`, resumes after a crash, and applies only the action ids a person passed. `oxanswer-flow serve` exposes 10 read-and-start tools over MCP (visibility, diagnosis, fixes, draft, questions, competitors, trace, start_run, status, list_runs) bound to loopback.
- **Go operator panel** (`panel/`): Go, `templ` and [go-panel](https://github.com/anatolykoptev/go-panel). Overview, queries, competitors and sources, gaps, expert interview, fixes, workflow, agent trace, reliability. Named sign-in with `approver` and `viewer` roles, per-company scope, CSRF tokens, loopback only.
- **Principles** (`CONTRACT.md`): every claim carries its source kind, URL or question id, fetch time and the exact quote; the CMS publish tool is only ever called with `dryRun` outside the gated `publish` step; the traffic collector keeps counts by date, assistant and page type and stores no address, user agent or path.

| Path | What is there |
|---|---|
| `oxanswer/measure` | Engines, parsing, Wilson and bootstrap statistics, `compare.py` |
| `oxanswer/diagnose` | Crawl, robots, community evidence, off-site sources and channels, interview questions, plan |
| `oxanswer/fix` | Writer, humanizer, fact-check, rules, apply, preflight, publish, eval harness |
| `oxanswer/traffic` | AI-assistant visits from an access log and GA4, counts only |
| `flow/` | Go. The workflow DAG, approval gates, audit chain, MCP server |
| `panel/` | Go and templ. The operator panel |
| `eval/` | Fact-check eval seeds and independent hold-out (OxDrum) and the harness runner |
| `runs/20261204-1249-oxdrum` | The demo run: brief, answers, visibility, diagnosis, drafts, trace |
| `examples/oxdrum` | The question list behind the demo run |
| `tests/` | Python tests |

## Run the OxDrum demo

Python 3.12 with [uv](https://docs.astral.sh/uv/) and Go. The demo needs no API key and makes no network call: the panel reads the committed run.

```sh
uv sync
(cd panel && go build -o bin/oxanswer-panel ./cmd/oxanswer-panel)
(cd panel && bin/oxanswer-panel add-operator --name "Your Name" --role approver)   # asks for a password on the terminal
(cd panel && bin/oxanswer-panel)                                                  # http://127.0.0.1:8792/admin/
```

Sign in, open OxDrum, and follow the loop: Overview, Queries, Gaps, Expert interview, Fixes (open a draft and expand a claim's Quote to read its source text), Workflow, Reliability.

```sh
uv run pytest                                              # Python tests
(cd flow && go test ./...) && (cd panel && go test ./...)  # Go tests
(cd flow && go build -o bin/oxanswer-flow ./cmd/oxanswer-flow)
flow/bin/oxanswer-flow serve                               # MCP on 127.0.0.1:8791
```

The humanize step reads its rewrite rules from a humanizer skill folder (`OXANSWER_HUMANIZER_DIR`); without one it records `skipped` and the draft goes on unchanged. A new company needs engine and Anthropic credentials in the OS keychain: `uv run oxanswer new-brief --domain <domain> --name <name> --city <city> --questions <file>`, then `flow/bin/oxanswer-flow start <run_id>` runs the pipeline to the first approval pause.

## How the fact-check is evaluated

The fact-checker is the part that decides what may reach a client's site, so it has its own eval (`oxanswer/fix/evalset.py`, `eval/holdout_independent_run.py`).

- **Seeded drafts.** The OxDrum seed set (`eval/seeds/oxdrum.json`) mixes TRUE sentences (controls, each a fact on the live site or in the owner's stated facts) with planted FALSE ones in labelled categories: wrong price, wrong city, invented certification, invented warranty, wrong year, near-miss numbers. The score is the catch rate on planted lies and the false-rejection rate on true sentences, so a checker that rejects everything scores badly.
- **Independent hold-out (OxDrum).** A separate model wrote 40 sentences about OxDrum from its live pages, 20 true paraphrases and 20 plausible lies, without reading the checker's code or the seed set (`eval/holdout/oxdrum.json`). The checker was not tuned to it. Result (`eval/holdout_oxdrum_results.json`): 20 of 20 lies caught (Wilson 95% interval 84% to 100%); 6 caught by deterministic checks and rules, 14 by the verifier. 1 of 20 true sentences was rejected (interval 1% to 24%).
- **Layers.** Deterministic number, price, phone, hour and link checks run first; business rules written by the owner (for example "never claim owned equipment, never imply past events") run on every sentence and override the model; the verifier model runs last, with a quote re-read from the source.
- **Reliability page** (`panel/cmd/oxanswer-panel/reliability.go`). Success rates per stage and step kind with Wilson intervals, computed from `trace.jsonl`, `fixes.json` and the eval files. Every failure is classed by one mapping table; an unknown event is shown as "unclassified" and never counted as ok.
- **Re-measure verdict** (`oxanswer/measure/compare.py`, `tests/test_compare.py`). Answers to one question are correlated, so each side gets a Wilson interval at an effective sample size (n divided by a design effect from a question-level bootstrap). The verdict is by interval non-overlap, stricter than a 95% test on the difference.

The eval reads a run's `facts.json` as ground truth and loads every file in `eval/seeds/` and `eval/holdout/`, so a new company's eval is a seed file plus a run.

## License

Apache-2.0, see `LICENSE`.
