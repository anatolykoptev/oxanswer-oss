# oxanswer-flow

OxAnswer's stages (measure, diagnose, fix, apply) run as a [go-workflow](https://github.com/anatolykoptev/go-workflow) DAG (`templates/oxanswer.json`, v0.21.2).
Why go-workflow: a real approval gate (the workflow parks in `waiting_approval`; apply only gets the action ids a human passed), crash recovery (file store under `runs/<id>/flow/store`, `RecoverAll`/`ResumeAll` on start), idempotency (workflow id `oxflow-<run_id>`, one per run), step retries/timeouts, a budget cap hook, and every step written to `runs/<id>/trace.jsonl` as `stage="flow"`.
Stages whose output exists (visibility.json, diagnosis.json, fixes.json) are skipped, so reruns never re-spend on DataForSEO.

    cd flow && go build -o bin/oxanswer-flow ./cmd/oxanswer-flow          # run from the repo root afterwards
    flow/bin/oxanswer-flow start <run_id>                                  # runs to the approval pause
    flow/bin/oxanswer-flow approve oxflow-<run_id> --actions act-05,act-07 # only `ready` drafts; resumes to apply
    flow/bin/oxanswer-flow reject oxflow-<run_id>                          # cancels the workflow
    flow/bin/oxanswer-flow status oxflow-<run_id>
    flow/bin/oxanswer-flow serve [--port 8791]                             # MCP: list_runs, status, visibility, diagnosis (summary, section, id), fixes (summary), draft, questions, competitors (summary, or `name=` for one rival), trace, start_run; every read is whole JSON or a too_large error

MCP guardrail: `serve` deliberately has no approve/apply tool. Agents can read and start a run; approval is human-only (CLI or UI), so the gate sits outside the model.
