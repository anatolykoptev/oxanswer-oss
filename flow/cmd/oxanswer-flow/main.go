package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	workflow "github.com/anatolykoptev/go-workflow"
	"github.com/anatolykoptev/go-workflow/store"
)

//go:embed templates/oxanswer.json
var templateJSON []byte

const (
	wfPrefix  = "oxflow-"
	budgetUSD = 5.0 // go-workflow only meters llm/image steps; tool spend is traced from the ledger
)

func usage() {
	fmt.Fprintln(os.Stderr, `usage: oxanswer-flow [--root DIR] <command>
  start <run_id> [--by NAME --reason "..."]  run until the approval pause; a new round (the last one
                                       is finished) needs --by and --reason and is recorded in the audit chain
  approve <workflow_id> --actions a,b  approve action ids, resume to completion
  approve <workflow_id> --gate publish --actions act-N --by NAME --digest D --basis B   a person publishes one CMS draft
  recheck <workflow_id> --by NAME            preflight again (read-only)
  publish-dry <workflow_id> --action act-N --basis B --by NAME   publishDraft dry run: diff and digest (read-only)
  reject <workflow_id>                 reject, cancel the workflow
  status <workflow_id>
  verify-audit <run_id>                check the runs/<id>/flow/audit.jsonl hash chain
  serve [--stdio] [--port 8791]        MCP server (read + start only; no approve/apply tool)`)
	os.Exit(2)
}

func findRoot() string {
	if r := os.Getenv("OXANSWER_ROOT"); r != "" {
		return r
	}
	d, _ := os.Getwd()
	for ; d != "/" && d != "."; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "CONTRACT.md")); err == nil {
			return d
		}
	}
	fatal("repo root not found (run inside oxanswer/ or set OXANSWER_ROOT)")
	return ""
}

func fatal(f string, a ...any) {
	fmt.Fprintf(os.Stderr, "oxanswer-flow: "+f+"\n", a...)
	os.Exit(1)
}

type env struct {
	root, runID, runDir string
	eng                 *workflow.Engine
	st                  *workflow.WorkflowStore
	tpl                 *workflow.TemplateStore
}

func open(root, runID string) *env {
	e, err := openE(root, runID)
	if err != nil {
		fatal("%v", err)
	}
	return e
}

func openE(root, runID string) (*env, error) { return openWith(root, runID, NewStageRunner(root)) }

func openWith(root, runID string, sr *StageRunner) (*env, error) {
	if !runIDRe.MatchString(runID) {
		return nil, fmt.Errorf("invalid run_id %q", runID)
	}
	runDir := filepath.Join(root, "runs", runID)
	if _, err := os.Stat(runDir); err != nil {
		return nil, fmt.Errorf("no such run: %s", runID)
	}
	flowDir := filepath.Join(runDir, "flow")
	st, err := store.NewFileStore(filepath.Join(flowDir, "store"))
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	el, err := workflow.NewEventLog(filepath.Join(flowDir, "events"))
	if err != nil {
		return nil, fmt.Errorf("eventlog: %w", err)
	}
	tdir, _ := os.MkdirTemp("", "oxflow-tpl-")
	os.WriteFile(filepath.Join(tdir, "oxanswer.json"), templateJSON, 0o600)
	eng := workflow.NewEngine(st,
		workflow.WithToolRunner(sr),
		workflow.WithEventLog(el),
		workflow.WithBudget(budgetUSD),
		workflow.WithLogger(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))),
	)
	return &env{root, runID, runDir, eng, st, workflow.NewTemplateStore(tdir)}, nil
}

// Approval rounds. A run's first workflow is oxflow-<run_id>; once it is finished (completed,
// failed or cancelled) `start` opens round n+1 as oxflow-<run_id>-r<n+1> in the same store
// (runs/<run>/flow/store), so the earlier round stays on disk and in the audit chain. Stages
// with output are skipped, so a new round costs nothing and parks at the approval gate again.
// status/approve/reject given oxflow-<run_id> act on the latest round; -r<n> names one.
var roundRe = regexp.MustCompile(`^(.+)-r(\d+)$`)

func wfID(runID string, round int) string {
	if round <= 1 {
		return wfPrefix + runID
	}
	return fmt.Sprintf("%s%s-r%d", wfPrefix, runID, round)
}

func storeFile(root, wid string, runID string) string {
	return filepath.Join(root, "runs", runID, "flow", "store", wid+".json")
}

// splitWF resolves a workflow id (or a bare run id) to its run id and explicit round (0 = latest).
func splitWF(root, id string) (runID string, round int) {
	rest := strings.TrimPrefix(id, wfPrefix)
	if _, err := os.Stat(filepath.Join(root, "runs", rest)); err == nil {
		return rest, 0
	}
	if m := roundRe.FindStringSubmatch(rest); m != nil {
		if _, err := os.Stat(filepath.Join(root, "runs", m[1])); err == nil {
			n, _ := strconv.Atoi(m[2])
			return m[1], n
		}
	}
	return rest, 0
}

// latestRound is the highest round with a stored workflow (0 = none yet).
func latestRound(root, runID string) int {
	n := 0
	for {
		if _, err := os.Stat(storeFile(root, wfID(runID, n+1), runID)); err != nil {
			return n
		}
		n++
	}
}

// resolveWF is the workflow id a command acts on: the named round, else the latest (round 1 if none).
func resolveWF(root, id string) (runID, wid string) {
	runID, round := splitWF(root, id)
	if round == 0 {
		round = latestRound(root, runID)
	}
	return runID, wfID(runID, round)
}

func (e *env) waitFor(id string, maxWait time.Duration) *workflow.Workflow {
	deadline := time.Now().Add(maxWait)
	for {
		w, ok := e.st.Load(id)
		if ok {
			switch w.State {
			case workflow.StateWaitingApproval, workflow.StateCompleted, workflow.StateFailed, workflow.StateCancelled:
				return w
			}
		}
		if maxWait > 0 && time.Now().After(deadline) {
			return w
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func report(w *workflow.Workflow) {
	fmt.Printf("workflow_id=%s\nstate=%s\n", w.ID, w.State)
	for _, s := range w.Steps {
		r := ""
		if s.Error != "" {
			r = " error=" + s.Error
		}
		fmt.Printf("  %-9s %s%s\n", s.ID, s.State, r)
	}
	if w.Error != "" {
		fmt.Println("error=" + w.Error)
	}
	if w.State == workflow.StateWaitingApproval {
		fmt.Printf("next: oxanswer-flow approve %s --actions act-01,...   |   oxanswer-flow reject %s\n", w.ID, w.ID)
	}
}

func main() {
	args := os.Args[1:]
	root := ""
	if len(args) >= 2 && args[0] == "--root" {
		root, args = args[1], args[2:]
	}
	if root == "" {
		root = findRoot()
	}
	if len(args) >= 1 && args[0] == "serve" {
		serve(root, args[1:])
		return
	}
	if len(args) < 2 {
		usage()
	}
	cmd, id, rest := args[0], args[1], args[2:]
	ctx := context.Background()
	switch cmd {
	case "start":
		fs := flag.NewFlagSet("start", flag.ExitOnError)
		by := fs.String("by", "", "who opens the new round (required when a finished round is superseded)")
		reason := fs.String("reason", "", "why the new round is opened (required with a new round)")
		fs.Parse(rest)
		e := open(root, id)
		var ro *roundOpen
		if *by != "" || *reason != "" {
			ro = &roundOpen{By: *by, Reason: *reason}
		}
		w, err := e.startAndWait(ctx, id, 0, ro)
		if err != nil {
			fatal("%v", err)
		}
		report(w)
	case "approve", "reject":
		if hasFlag(rest, "--gate") {
			cmdPublishGate(ctx, root, cmd, id, rest)
		} else {
			cmdApprove(ctx, root, cmd, id, rest)
		}
	case "recheck", "publish-dry":
		cmdHumanTool(ctx, root, cmd, id, rest)
	case "verify-audit":
		n, err := VerifyAudit(auditPath(filepath.Join(root, "runs", id)))
		if err != nil {
			fmt.Printf("AUDIT BROKEN after %d record(s): %v\n", n, err)
			os.Exit(1)
		}
		fmt.Printf("audit chain intact: %d records\n", n)
	case "status":
		runID, wid := resolveWF(root, id)
		e := open(root, runID)
		w, ok := e.st.Load(wid)
		if !ok {
			fatal("workflow %s not found", wid)
		}
		report(w)
	default:
		usage()
	}
}

// startAndWait instantiates (or resumes) the run's workflow and waits until it pauses at
// approval or finishes; maxWait 0 = unbounded.
func (e *env) startAndWait(ctx context.Context, runID string, maxWait time.Duration, ro *roundOpen) (*workflow.Workflow, error) {
	n := latestRound(e.root, runID)
	wid := wfID(runID, max(n, 1))
	cur, ok := e.st.Load(wid)
	if !ok || cur.IsTerminal() {
		if ok { // the last round is finished: reopen the gate as a new round, on the record
			who, reason, err := ro.validate()
			if err != nil {
				return nil, fmt.Errorf("%s is %s: a new round needs --by NAME and --reason \"...\": %w", wid, cur.State, err)
			}
			prev := wid
			n++
			wid = wfID(runID, n)
			AuditLog(e.runDir, who, roundTool, "round opened",
				fmt.Sprintf("%s opened, superseding %s (%s); by %s; reason: %s", wid, prev, cur.State, who, reason), 0, 0)
			TraceAppend(e.runDir, "workflow", "round opened", fmt.Sprintf("%s supersedes %s; by %s; %s", wid, prev, who, reason), 0, 0)
		}
		w, err := e.tpl.Instantiate("oxanswer", wid, "oxanswer-flow", map[string]any{"run_id": runID})
		if err != nil {
			return nil, fmt.Errorf("instantiate: %w", err)
		}
		w.IdempotencyKey = wid
		if err := e.st.Save(w); err != nil {
			return nil, fmt.Errorf("save: %w", err)
		}
		TraceAppend(e.runDir, "workflow", "started", wid, 0, 0)
		if err := e.eng.StartAsync(ctx, wid); err != nil {
			return nil, fmt.Errorf("start: %w", err)
		}
	} else {
		// existing workflow: a killed process left it running/paused -> resume
		rec := e.eng.RecoverAll(ctx)
		res := e.eng.ResumeAll(ctx)
		fmt.Fprintf(os.Stderr, "existing workflow; recovered=%v resumed=%v\n", rec, res)
		TraceAppend(e.runDir, "workflow", "resumed", fmt.Sprintf("recovered=%v resumed=%v", rec, res), 0, 0)
	}
	w := e.waitFor(wid, maxWait)
	TraceAppend(e.runDir, "workflow", string(w.State), "paused/finished after start", 0, 0)
	return w, nil
}

// approverName is the human behind a decision. It is never defaulted ($USER put a fake
// "approved by <os account>" into a trace): an empty name is refused.
func approverName(by string) (string, error) {
	who := strings.TrimSpace(by)
	if who == "" || strings.HasPrefix(who, "-") {
		return "", fmt.Errorf("--by NAME is required: who is approving?")
	}
	return who, nil
}

func cmdApprove(ctx context.Context, root, cmd, id string, rest []string) {
	runID, wid := resolveWF(root, id)
	e := open(root, runID)
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	actions := fs.String("actions", "", "comma-separated approved action ids")
	by := fs.String("by", "", "the approver's name (required; never defaulted)")
	fs.Parse(rest)
	who, err := approverName(*by)
	if err != nil {
		fatal("%s: %v", cmd, err)
	}
	if cmd == "reject" {
		if err := e.eng.HandleApproval(wid, false, "approve"); err != nil {
			fatal("reject: %v", err)
		}
		TraceAppend(e.runDir, "approve", "rejected", "by "+who, 0, 0)
		w, _ := e.st.Load(wid)
		report(w)
		return
	}
	ids, err := actionIDs(*actions)
	if err != nil || len(ids) == 0 {
		fatal("approve needs --actions act-01,act-03 (%v)", err)
	}
	if err := checkApprovable(e.runDir, ids, approvedIDs(e.runDir)); err != nil {
		fatal("%v", err)
	}
	// apply.py refuses unless fixes.json records the approval: write it with the human's identity first,
	// except for drafts already approved (the panel approves per draft): that decision stands, and
	// recording it again would double the approval in fixes.json and the trace.
	sr := NewStageRunner(root)
	approved := approvedIDs(e.runDir)
	for _, aid := range ids {
		if approved[aid] {
			continue
		}
		out, err := sr.Exec(ctx, root, []string{"uv", "run", "python", "-m", "oxanswer.fix", "approve", e.runID, aid, "--by", who})
		if err != nil {
			fatal("recording approval of %s failed: %v: %s", aid, err, tail(out))
		}
	}
	if err := e.eng.HandleApprovalWithData(wid, true, map[string]any{"actions": toAny(ids)}, "approve"); err != nil {
		fatal("approve: %v", err)
	}
	b, _ := json.Marshal(ids)
	TraceAppend(e.runDir, "approve", "approved", "by "+who+" actions="+string(b), 0, 0)
	if err := e.eng.RunToCompletion(ctx, wid); err != nil {
		fmt.Fprintln(os.Stderr, "run:", err)
	}
	w, _ := e.st.Load(wid)
	TraceAppend(e.runDir, "workflow", string(w.State), "after approval", 0, 0)
	report(w)
}

func toAny(s []string) []any {
	o := make([]any, len(s))
	for i, v := range s {
		o[i] = v
	}
	return o
}

// approvedIDs are the actions whose approval state in fixes.json is already "approved".
func approvedIDs(runDir string) map[string]bool {
	out := map[string]bool{}
	b, err := os.ReadFile(filepath.Join(runDir, "fixes.json"))
	if err != nil {
		return out
	}
	var f struct {
		Drafts []struct {
			ActionID string `json:"action_id"`
			Approval struct {
				State string `json:"state"`
			} `json:"approval"`
		} `json:"drafts"`
	}
	if json.Unmarshal(b, &f) == nil {
		for _, d := range f.Drafts {
			if d.Approval.State == "approved" {
				out[d.ActionID] = true
			}
		}
	}
	return out
}

// checkApprovable refuses ids that are not drafts in fixes.json, and drafts that are
// neither already approved nor status "ready".
func checkApprovable(runDir string, ids []string, approved map[string]bool) error {
	b, err := os.ReadFile(filepath.Join(runDir, "fixes.json"))
	if err != nil {
		return fmt.Errorf("fixes.json unreadable: %w", err)
	}
	var f struct {
		Drafts []struct {
			ActionID string `json:"action_id"`
			Status   string `json:"status"`
		} `json:"drafts"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return err
	}
	status := map[string]string{}
	for _, d := range f.Drafts {
		status[d.ActionID] = d.Status
	}
	for _, id := range ids {
		if s, ok := status[id]; !ok {
			return fmt.Errorf("action %s has no draft in fixes.json", id)
		} else if s != "ready" && !approved[id] {
			return fmt.Errorf("action %s is %q, only ready drafts can be approved", id, s)
		}
	}
	return nil
}
