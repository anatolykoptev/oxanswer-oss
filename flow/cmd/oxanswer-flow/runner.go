// Package main: oxanswer-flow drives the OxAnswer Python stages through go-workflow.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	runIDRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	actionIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

const outTail = 2000

// doneFile maps a skippable stage to the artifact that proves it already ran.
var doneFile = map[string]string{"measure": "visibility.json", "diagnose": "diagnosis.json", "fix": "fixes.json"}

// StageRunner implements workflow.ToolRunner over the Python CLIs.
type StageRunner struct {
	Root    string        // repo root (cwd of every subprocess)
	Timeout time.Duration // per-step cap, applied when ctx has no shorter deadline
	// Exec runs argv in dir; replaced in tests.
	Exec func(ctx context.Context, dir string, argv []string) (string, error)
}

func NewStageRunner(root string) *StageRunner {
	return &StageRunner{Root: root, Timeout: 30 * time.Minute, Exec: execArgv}
}

func strArg(args map[string]any, k string) string {
	s, _ := args[k].(string)
	return s
}

// actionIDs normalises the approval payload ([]any, []string or "a,b") to a clean list.
func actionIDs(v any) ([]string, error) {
	var raw []string
	switch t := v.(type) {
	case nil:
	case []string:
		raw = t
	case []any:
		for _, x := range t {
			raw = append(raw, fmt.Sprint(x))
		}
	case string:
		if strings.HasPrefix(t, "$steps.") { // unresolved ref: approval produced no data
			return nil, nil
		}
		raw = strings.Split(t, ",")
	default:
		return nil, fmt.Errorf("actions: unsupported type %T", v)
	}
	var out []string
	for _, a := range raw {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		if !actionIDRe.MatchString(a) {
			return nil, fmt.Errorf("bad action id %q", a)
		}
		out = append(out, a)
	}
	return out, nil
}

// BuildCommands maps a tool name + args to the subprocess argv list(s). Pure; unit-tested.
func BuildCommands(name string, args map[string]any) ([][]string, error) {
	runID := strArg(args, "run_id")
	if !runIDRe.MatchString(runID) {
		return nil, fmt.Errorf("invalid run_id %q", runID)
	}
	py := func(mod string, rest ...string) []string {
		return append([]string{"uv", "run", "python", "-m", "oxanswer." + mod}, rest...)
	}
	switch name {
	case "measure":
		return [][]string{py("measure", "run", runID)}, nil
	case "diagnose":
		return [][]string{py("diagnose", runID)}, nil
	case "fix":
		return [][]string{py("fix", runID)}, nil
	case "apply":
		ids, err := actionIDs(args["actions"])
		if err != nil {
			return nil, err
		}
		var cmds [][]string
		for _, id := range ids {
			cmds = append(cmds, py("fix", "apply", runID, id))
		}
		return cmds, nil
	case "preflight": // read-only checklist of every unpublished CMS draft in the run
		return [][]string{py("fix", "preflight", runID)}, nil
	case "publish_dry": // publishDraft dryRun: diff + digest, read-only (a human click; not a DAG step)
		aid, basis, note := strArg(args, "action"), strArg(args, "basis"), strArg(args, "note")
		if !actionIDRe.MatchString(aid) {
			return nil, fmt.Errorf("bad action id %q", aid)
		}
		return [][]string{py("fix", "publish-dry", runID, aid, "--basis="+basis, "--note="+note)}, nil
	case "publish":
		return publishCommands(runID, args, py)
	}
	return nil, fmt.Errorf("unknown tool %q", name)
}

func (r *StageRunner) Execute(ctx context.Context, name string, args map[string]any) (string, error) {
	start := time.Now()
	runID := strArg(args, "run_id")
	cmds, err := BuildCommands(name, args)
	if err != nil {
		return "", err
	}
	runDir := filepath.Join(r.Root, "runs", runID)
	if skip, _ := args["skip_if_done"].(bool); skip {
		if f := doneFile[name]; f != "" {
			if _, err := os.Stat(filepath.Join(runDir, f)); err == nil {
				msg := fmt.Sprintf("skipped: %s exists", f)
				TraceAppend(runDir, name, "skipped", msg, 0, time.Since(start))
				return msg, nil
			}
		}
	}
	if (name == "apply" || name == "publish") && len(cmds) == 0 {
		msg := "nothing approved: no actions applied"
		if name == "publish" {
			msg = "nothing approved at the publish gate: nothing published"
		}
		TraceAppend(runDir, name, "skipped", msg, 0, time.Since(start))
		return msg, nil
	}
	before := ledgerSize(r.Root)
	ctx, cancel := context.WithTimeout(ctx, r.Timeout)
	defer cancel()
	var out []string
	for _, argv := range cmds {
		o, err := r.Exec(ctx, r.Root, argv)
		out = append(out, tail(o))
		if err != nil {
			TraceAppend(runDir, name, "failed", err.Error()+": "+tail(o), ledgerDelta(r.Root, before), time.Since(start))
			return strings.Join(out, "\n"), fmt.Errorf("%s: %w", name, err)
		}
	}
	TraceAppend(runDir, name, "ok", fmt.Sprintf("%d command(s) ok", len(cmds)), ledgerDelta(r.Root, before), time.Since(start))
	return strings.Join(out, "\n"), nil
}

func tail(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > outTail {
		return "..." + s[len(s)-outTail:]
	}
	return s
}

func execArgv(ctx context.Context, dir string, argv []string) (string, error) {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	cmd.WaitDelay = 5 * time.Second
	err := cmd.Run()
	return buf.String(), err
}

func ledgerSize(root string) int64 {
	st, err := os.Stat(filepath.Join(root, "runs", "spend-ledger.jsonl"))
	if err != nil {
		return 0
	}
	return st.Size()
}

// ledgerDelta sums cost_usd of ledger lines appended since offset.
func ledgerDelta(root string, offset int64) float64 {
	b, err := os.ReadFile(filepath.Join(root, "runs", "spend-ledger.jsonl"))
	if err != nil || int64(len(b)) <= offset {
		return 0
	}
	var sum float64
	for _, ln := range strings.Split(string(b[offset:]), "\n") {
		var e struct {
			Cost float64 `json:"cost_usd"`
		}
		if json.Unmarshal([]byte(ln), &e) == nil {
			sum += e.Cost
		}
	}
	return sum
}

// TraceAppend adds one stage="flow" line to runs/<id>/trace.jsonl (CONTRACT.md schema).
func TraceAppend(runDir, step, decision, reason string, cost float64, d time.Duration) {
	line, _ := json.Marshal(map[string]any{
		"ts": time.Now().UTC().Format("2006-01-02T15:04:05+00:00"), "stage": "flow", "step": step,
		"decision": decision, "reason": reason, "inputs_ref": "flow/store",
		"cost_usd": cost, "duration_ms": d.Milliseconds(),
	})
	caller := "oxanswer-flow"
	if step == "approve" {
		caller = os.Getenv("USER")
	}
	exit := 0
	if decision == "failed" {
		exit = 1
	}
	AuditLog(runDir, caller, "flow:"+step, decision, reason, d.Milliseconds(), exit)
	f, err := os.OpenFile(filepath.Join(runDir, "trace.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(line, '\n'))
}
