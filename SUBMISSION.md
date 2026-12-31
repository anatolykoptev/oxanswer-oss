# OxAnswer: super{set} "Making Agents Reliable in the Enterprise", Track 1: GTM & Marketing

![OxAnswer](docs/img/oxanswer-cover.png)

_Submission text from December 4, 2026. More drafts were added to the demo run after it was written, so the [README](README.md) has the later counts._

## Inspiration

Buyers increasingly ask AI assistants instead of search engines: "who can code a BMW control unit in the Bay Area". The assistant names a short list of businesses, the new first page of search results, and small businesses cannot tell whether they are on it, why not, or what to do about it. Existing AI-visibility tooling produces dashboards and content at volume. We wanted an agent a business can trust: every number measured, every sentence checked against a source.

## What it does

OxAnswer runs a loop: measure, diagnose, expert interview, fact-checked fixes, human approval by name, apply as CMS drafts, re-measure.

Each query runs against ChatGPT, Gemini, Claude and Perplexity through APIs, several times each, with location set. Output: a naming rate per engine with a 95% confidence interval, competitors named, URLs cited. Diagnosis checks whether AI bots can read the site, then shows which competitor wins each query and the cited page that proves it. The agent interviews the owner for facts only an owner can know, writes draft pages and schema per gap, fact-checks every sentence against the live site or an interview answer, and removes what it cannot source. A named human approves; the agent applies approved drafts as CMS drafts, never published. Every decision, reason and cost lands in a trace log and a tamper-evident audit chain.

Measured results. Ki-Sol Performance (BMW/MINI electrical and programming, SF Bay Area), 15 queries, 120 answers, cost $3.44: named in 35.8% of answers overall (95% CI 27.8-44.7); ChatGPT 56.7%, Perplexity 73.3%, Claude 6.7%, Gemini 6.7%. OxDrum (event production, Bay Area), same protocol, cost $3.12: 0 of 120 answers across all four engines, a clean zero baseline for future movement. Separately, a manual check on 2026-11-24, one person pasting questions into the ChatGPT app, had ChatGPT naming Ki-Sol in 15 of 15 questions; that is a different protocol and we never present it as one series with the API rates. For OxDrum the fix stage produced 8 drafts from 684 verified facts: two fact-independent drafts (schema, llms.txt) ready, six content drafts correctly needs_facts, waiting on owner answers rather than invented text.

## How we built it

Python stages communicate only through JSON files under a run directory, so any stage can be rerun, inspected or replaced. A Go driver runs the stages as a go-workflow DAG with crash recovery, idempotency, retries and a budget cap, and exposes a read-only MCP server. The approval gate is deliberately outside the model: the MCP server has no approve or apply tool, so an agent cannot approve its own work. Approvals go into an audit chain. A stdlib-only demo UI renders the run live, down to per-claim verdicts.

## Challenges

The hard part was not generation but restraint. Models happily invent prices, guarantees and partner names. We built the fact-check as a hard gate: provenance quotes must appear verbatim in the fetched source, and owner rules flag known invention patterns deterministically. Statistics mattered too: answers vary run to run, so screenshots prove nothing and honest intervals do.

## What we're proud of

The discipline is visible in the product: drafts show struck-through sentences where claims could not be sourced; the agent asks the owner instead of guessing. And the loop is cheap: a four-engine, 15-query measurement costs about three dollars.

## What's next

Closing the loop: owner answers in the interview panel, re-drafting, applying approved drafts to the client CMS, publishing with the owner, and re-measuring to show movement. Then per-engine gap analysis, since Claude and Gemini behave differently from ChatGPT and Perplexity.
