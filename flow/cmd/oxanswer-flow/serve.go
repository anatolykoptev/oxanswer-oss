package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	mcpserver "github.com/anatolykoptev/go-mcpserver"
	workflow "github.com/anatolykoptev/go-workflow"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	guardrail   = " Approval and apply are NOT exposed over MCP: a human approves through the UI or `oxanswer-flow approve`."
	maxToolText = 60000
)

type runArg struct {
	RunID string `json:"run_id" jsonschema:"OxAnswer run id, e.g. 20261204-1249-oxdrum"`
}
type wfArg struct {
	WorkflowID string `json:"workflow_id" jsonschema:"workflow id returned by oxanswer_start_run (oxflow-<run_id>)"`
}
type visibilityArg struct {
	RunID   string `json:"run_id" jsonschema:"OxAnswer run id"`
	Section string `json:"section,omitempty" jsonschema:"optional section: per_query"`
}
type diagnosisArg struct {
	RunID   string `json:"run_id" jsonschema:"OxAnswer run id"`
	Section string `json:"section,omitempty" jsonschema:"optional section: actions, gaps, crawlability, sources, query_summary or crawl_details"`
	ID      string `json:"id,omitempty" jsonschema:"optional action id act-NN or gap id gap-N"`
	Offset  int    `json:"offset,omitempty" jsonschema:"zero-based item offset for array sections"`
	Limit   int    `json:"limit,omitempty" jsonschema:"page size for array sections, default 20, maximum 100"`
}
type draftArg struct {
	RunID    string `json:"run_id" jsonschema:"OxAnswer run id"`
	ActionID string `json:"action_id" jsonschema:"action id, e.g. act-01"`
	Part     string `json:"part,omitempty" jsonschema:"markdown, claims, removed or review; default markdown"`
	Offset   int    `json:"offset,omitempty" jsonschema:"zero-based item or line offset"`
	Limit    int    `json:"limit,omitempty" jsonschema:"page size; array parts default to 20, text parts default to all lines"`
}
type questionsArg struct {
	RunID        string `json:"run_id" jsonschema:"OxAnswer run id"`
	State        string `json:"state,omitempty" jsonschema:"open, answered or all; default open"`
	BlockingOnly bool   `json:"blocking_only,omitempty" jsonschema:"only questions marked blocks_draft"`
}
type competitorsArg struct {
	RunID string `json:"run_id" jsonschema:"OxAnswer run id"`
	Name  string `json:"name,omitempty" jsonschema:"optional exact competitor name, case-insensitive; omit for the summary"`
}
type traceArg struct {
	RunID string `json:"run_id" jsonschema:"OxAnswer run id"`
	Stage string `json:"stage,omitempty" jsonschema:"optional trace stage filter"`
	Tail  int    `json:"tail,omitempty" jsonschema:"number of newest events, default 50, maximum 500"`
}
type noArg struct{}

func textResultWithHint(v any, hint string) (*mcp.CallToolResult, any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, nil, err
	}
	if len(b) > maxToolText {
		out := map[string]any{
			"error": "too_large",
			"bytes": len(b),
		}
		if hint != "" {
			out["hint"] = hint
		}
		b, err = json.Marshal(out)
		if err != nil {
			return nil, nil, err
		}
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}, nil, nil
}

func textResult(v any) (*mcp.CallToolResult, any, error) {
	return textResultWithHint(v, "")
}

func readRunJSON(root, runID, file string) (map[string]any, error) {
	if !runIDRe.MatchString(runID) {
		return nil, fmt.Errorf("invalid run_id %q", runID)
	}
	b, err := os.ReadFile(filepath.Join(root, "runs", runID, file))
	if err != nil {
		return nil, fmt.Errorf("%s not available for run %s (stage not run yet?)", file, runID)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func pick(m map[string]any, keys ...string) map[string]any {
	o := map[string]any{}
	for _, k := range keys {
		if v, ok := m[k]; ok {
			o[k] = v
		}
	}
	return o
}

func wfSummary(w *workflow.Workflow) map[string]any {
	steps := map[string]string{}
	for _, s := range w.Steps {
		steps[s.ID] = string(s.State)
	}
	o := map[string]any{"workflow_id": w.ID, "state": string(w.State), "steps": steps}
	if w.Error != "" {
		o["error"] = w.Error
	}
	if w.State == workflow.StateWaitingApproval {
		o["next"] = "waiting for a human: oxanswer-flow approve " + w.ID + " --actions ... (or the UI)"
	}
	return o
}

func listRuns(root string) ([]map[string]any, error) {
	ents, err := os.ReadDir(filepath.Join(root, "runs"))
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for _, d := range ents {
		if !d.IsDir() {
			continue
		}
		runDir := filepath.Join(root, "runs", d.Name())
		if _, err := os.Stat(filepath.Join(runDir, "brief.json")); err != nil {
			continue
		}
		r := map[string]any{"run_id": d.Name()}
		for k, f := range map[string]string{"measured": "visibility.json", "diagnosed": "diagnosis.json", "fixed": "fixes.json"} {
			_, err := os.Stat(filepath.Join(runDir, f))
			r[k] = err == nil
		}
		if b, err := os.ReadFile(storeFile(root, wfID(d.Name(), max(latestRound(root, d.Name()), 1)), d.Name())); err == nil {
			var w struct {
				State string `json:"state"`
			}
			if json.Unmarshal(b, &w) == nil {
				r["workflow_state"] = w.State
			}
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["run_id"].(string) < out[j]["run_id"].(string) })
	return out, nil
}

func serve(root string, args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	port := fs.String("port", "8791", "HTTP port (bound to 127.0.0.1)")
	fs.Bool("stdio", false, "serve over stdio (detected by go-mcpserver)")
	fs.Parse(args)
	cfg := mcpserver.Config{Name: "oxanswer", Version: "0.1.0", Port: *port, Host: "127.0.0.1"}
	srv := mcpserver.NewServer(&mcp.Implementation{Name: "oxanswer", Version: cfg.Version}, cfg)

	mcp.AddTool(srv, &mcp.Tool{Name: "oxanswer_visibility",
		Description: "Read-only. Per-engine and per-query AI-answer visibility rates with confidence intervals, overall rate and competitors for a run."},
		func(_ context.Context, _ *mcp.CallToolRequest, in visibilityArg) (*mcp.CallToolResult, any, error) {
			m, err := readRunJSON(root, in.RunID, "visibility.json")
			if err != nil {
				return nil, nil, err
			}
			out, err := visibilityResult(m, in.Section)
			if err != nil {
				return nil, nil, err
			}
			return textResult(out)
		})
	mcp.AddTool(srv, &mcp.Tool{Name: "oxanswer_diagnosis",
		Description: "Read-only. Diagnosis summary by default; section=actions|gaps|crawlability|sources|query_summary|crawl_details with paging, or id=act-NN|gap-N for one item."},
		func(_ context.Context, _ *mcp.CallToolRequest, in diagnosisArg) (*mcp.CallToolResult, any, error) {
			m, err := readRunJSON(root, in.RunID, "diagnosis.json")
			if err != nil {
				return nil, nil, err
			}
			if in.ID != "" {
				out, err := diagnosisByID(m, in.ID)
				if err != nil {
					return nil, nil, err
				}
				return textResultWithHint(out, "call with section=... or id=... and use offset/limit paging")
			}
			if in.Section != "" {
				out, err := diagnosisSection(m, in.Section, in.Offset, in.Limit)
				if err != nil {
					return nil, nil, err
				}
				return textResultWithHint(out, "call with section=... or id=... and use offset/limit paging")
			}
			return textResultWithHint(diagnosisSummary(root, in.RunID, m), "call with section=... or id=... and use offset/limit paging")
		})
	mcp.AddTool(srv, &mcp.Tool{Name: "oxanswer_fixes",
		Description: "Read-only. Summary of drafted fixes with fact-check counts, status and approval state. Use oxanswer_draft for one draft's markdown, claims or review." + guardrail},
		func(_ context.Context, _ *mcp.CallToolRequest, in runArg) (*mcp.CallToolResult, any, error) {
			m, err := readRunJSON(root, in.RunID, "fixes.json")
			if err != nil {
				return nil, nil, err
			}
			return textResultWithHint(fixesSummary(in.RunID, m), "use the fixes summary or oxanswer_draft with action_id=... for one draft")
		})
	mcp.AddTool(srv, &mcp.Tool{Name: "oxanswer_draft",
		Description: "Read-only. One drafted action by id: part=markdown, claims (with verdicts and provenance), removed or review; array parts are paged."},
		func(_ context.Context, _ *mcp.CallToolRequest, in draftArg) (*mcp.CallToolResult, any, error) {
			out, err := draftPart(root, in.RunID, in.ActionID, in.Part, in.Offset, in.Limit)
			if err != nil {
				return nil, nil, err
			}
			return textResultWithHint(out, "use part=... with offset/limit paging")
		})
	mcp.AddTool(srv, &mcp.Tool{Name: "oxanswer_questions",
		Description: "Read-only. Interview questions for a run (open by default), each with the draft actions it unblocks, remaining open questions and answer provenance when answered."},
		func(_ context.Context, _ *mcp.CallToolRequest, in questionsArg) (*mcp.CallToolResult, any, error) {
			out, err := questionsRead(root, in.RunID, in.State, in.BlockingOnly)
			if err != nil {
				return nil, nil, err
			}
			return textResult(out)
		})
	mcp.AddTool(srv, &mcp.Tool{Name: "oxanswer_competitors",
		Description: "Read-only. Competitor summary for a run, or with name one rival in detail: winning queries, gap evidence quotes/URLs, our target page and the linked action instructions."},
		func(_ context.Context, _ *mcp.CallToolRequest, in competitorsArg) (*mcp.CallToolResult, any, error) {
			out, err := competitorsRead(root, in.RunID, in.Name)
			if err != nil {
				return nil, nil, err
			}
			return textResult(out)
		})
	mcp.AddTool(srv, &mcp.Tool{Name: "oxanswer_trace",
		Description: "Read-only. Newest trace events for a run, optionally filtered by stage; use tail to choose how many."},
		func(_ context.Context, _ *mcp.CallToolRequest, in traceArg) (*mcp.CallToolResult, any, error) {
			out, err := traceRead(root, in.RunID, in.Stage, in.Tail)
			if err != nil {
				return nil, nil, err
			}
			return textResult(out)
		})
	mcp.AddTool(srv, &mcp.Tool{Name: "oxanswer_start_run",
		Description: "Start (or resume) the go-workflow run for a run id: measure -> diagnose -> fix, then it PAUSES at the human approval gate and returns. CACHE-ONLY and unauthenticated: refused unless every measurement is already in the run's raw cache; no paid DataForSEO or Anthropic call is ever made (stages run with a local LLM). It never opens a new approval round." + guardrail},
		func(ctx context.Context, _ *mcp.CallToolRequest, in runArg) (*mcp.CallToolResult, any, error) {
			e, err := openCacheOnly(ctx, root, in.RunID)
			if err != nil {
				return nil, nil, err
			}
			w, err := e.startAndWait(context.Background(), in.RunID, 90*time.Second, nil)
			if err != nil {
				return nil, nil, err
			}
			return textResult(wfSummary(w))
		})
	mcp.AddTool(srv, &mcp.Tool{Name: "oxanswer_status",
		Description: "Read-only. State of a workflow and each step (pending/running/completed/failed; waiting_approval means a human must decide)."},
		func(_ context.Context, _ *mcp.CallToolRequest, in wfArg) (*mcp.CallToolResult, any, error) {
			if !strings.HasPrefix(in.WorkflowID, wfPrefix) {
				return nil, nil, fmt.Errorf("workflow_id must look like %s<run_id>", wfPrefix)
			}
			runID, wid := resolveWF(root, in.WorkflowID)
			e, err := openE(root, runID)
			if err != nil {
				return nil, nil, err
			}
			w, ok := e.st.Load(wid)
			if !ok {
				return nil, nil, fmt.Errorf("workflow %s not found", wid)
			}
			return textResult(wfSummary(w))
		})
	mcp.AddTool(srv, &mcp.Tool{Name: "oxanswer_list_runs",
		Description: "Read-only. List run ids with which stage artifacts exist and the workflow state if one was started."},
		func(_ context.Context, _ *mcp.CallToolRequest, _ noArg) (*mcp.CallToolResult, any, error) {
			out, err := listRuns(root)
			if err != nil {
				return nil, nil, err
			}
			return textResult(out)
		})

	if err := mcpserver.Run(srv, cfg); err != nil {
		fatal("serve: %v", err)
	}
}
