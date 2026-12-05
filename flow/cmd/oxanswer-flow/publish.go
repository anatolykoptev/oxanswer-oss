package main

// The publish half of the DAG: preflight (tool) -> publish_approve (a person) -> publish (tool).
// A CMS draft goes live only through publish_approve: `approve <wf> --gate publish` names the reviewer, the single
// action id, the dry-run digest and what the page is based on; the publish step receives exactly those and nothing
// else (an unresolved reference means nothing was approved, so nothing is sent).

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const publishGate = "publish_approve"

// publishBases is publishDraft's `verification.basis` enum; the Python side validates the same list.
var publishBases = map[string]bool{"own-experience": true, "linked-job": true, "documented-source": true}

// publishCommands builds the publish step's argv from what the gate passed. No commands when the gate passed
// nothing (a reference that never resolved); an error when it passed ids without a named reviewer.
func publishCommands(runID string, args map[string]any, py func(string, ...string) []string) ([][]string, error) {
	ids, err := actionIDs(args["actions"])
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	if len(ids) != 1 {
		return nil, fmt.Errorf("publish takes one action id per approval, got %d", len(ids))
	}
	by, digest, basis, note := strArg(args, "by"), strArg(args, "digest"), strArg(args, "basis"), strArg(args, "note")
	for k, v := range map[string]string{"by": by, "digest": digest, "basis": basis} {
		if strings.TrimSpace(v) == "" || strings.HasPrefix(v, "$steps.") || strings.HasPrefix(strings.TrimSpace(v), "-") {
			return nil, fmt.Errorf("publish: the gate passed no usable %s", k)
		}
	}
	if !publishBases[basis] {
		return nil, fmt.Errorf("publish: basis %q is not one of own-experience, linked-job, documented-source", basis)
	}
	if strings.HasPrefix(note, "$steps.") {
		note = ""
	}
	return [][]string{py("fix", "publish", runID, ids[0], "--by="+by, "--digest="+digest, "--basis="+basis, "--note="+note)}, nil
}

// humanTrace is trace.jsonl + the audit chain for a human act, with the named person as the audit caller.
func humanTrace(runDir, who, step, decision, reason string) {
	line, _ := json.Marshal(map[string]any{
		"ts": time.Now().UTC().Format("2006-01-02T15:04:05+00:00"), "stage": "flow", "step": step, "decision": decision,
		"reason": reason, "inputs_ref": "flow/store", "cost_usd": 0, "duration_ms": 0, "by": who,
	})
	AuditLog(runDir, who, "flow:"+step, decision, reason, 0, 0)
	if f, err := os.OpenFile(filepath.Join(runDir, "trace.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		defer f.Close()
		f.Write(append(line, '\n'))
	}
}

func hasFlag(rest []string, name string) bool {
	for _, a := range rest {
		if a == name || strings.HasPrefix(a, name+"=") {
			return true
		}
	}
	return false
}

// publishRecord is runs/<id>/publish/<action>.json written by `fix publish-dry`.
func publishRecord(runDir, action string) (digest, status string, green bool) {
	var r struct {
		Digest string `json:"digest"`
		Status string `json:"status"`
		Green  bool   `json:"preflight_green"`
	}
	if b, err := os.ReadFile(filepath.Join(runDir, "publish", action+".json")); err == nil {
		_ = json.Unmarshal(b, &r)
	}
	return r.Digest, r.Status, r.Green
}

// cmdPublishGate: `approve|reject <wf> --gate publish ...`.
func cmdPublishGate(ctx context.Context, root, cmd, id string, rest []string) {
	runID, wid := resolveWF(root, id)
	e := open(root, runID)
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	gate := fs.String("gate", "", "the gate: publish")
	actions := fs.String("actions", "", "the one action id to publish")
	by := fs.String("by", "", "the reviewer's name (required; never defaulted)")
	digest := fs.String("digest", "", "the digest of the dry run the reviewer saw")
	basis := fs.String("basis", "", "what the page is based on: own-experience | linked-job | documented-source")
	note := fs.String("note", "", "the source note for documented-source")
	reason := fs.String("reason", "", "why (reject)")
	fs.Parse(rest)
	if *gate != "publish" {
		fatal("--gate must be publish")
	}
	who, err := approverName(*by)
	if err != nil {
		fatal("%s: %v", cmd, err)
	}
	if cmd == "reject" {
		if err := e.eng.HandleApproval(wid, false, publishGate); err != nil {
			fatal("reject: %v", err)
		}
		humanTrace(e.runDir, who, publishGate, "rejected", "publish gate closed by "+who+"; "+*reason)
		w, _ := e.st.Load(wid)
		report(w)
		return
	}
	ids, err := actionIDs(*actions)
	if err != nil || len(ids) != 1 {
		fatal("approve --gate publish needs exactly one --actions act-NN (%v)", err)
	}
	if !publishBases[*basis] {
		fatal("--basis must be one of own-experience, linked-job, documented-source")
	}
	// Cheap guard before the gate opens; the publish tool checks all of it again against the CMS.
	d, st, green := publishRecord(e.runDir, ids[0])
	if d == "" || d != *digest || st != "dry_run_ok" || !green {
		fatal("the digest is not from a green dry run of %s: run the dry run first (digest %q, dry run %q, green %v)", ids[0], *digest, st, green)
	}
	data := map[string]any{"actions": toAny(ids), "by": who, "digest": *digest, "basis": *basis, "note": *note}
	if err := e.eng.HandleApprovalWithData(wid, true, data, publishGate); err != nil {
		fatal("approve: %v", err)
	}
	humanTrace(e.runDir, who, publishGate, "approved", fmt.Sprintf("%s approved publishing %s; digest %.12s; basis %s", who, ids[0], *digest, *basis))
	if err := e.eng.RunToCompletion(ctx, wid); err != nil {
		fmt.Fprintln(os.Stderr, "run:", err)
	}
	w, _ := e.st.Load(wid)
	TraceAppend(e.runDir, "workflow", string(w.State), "after publish approval", 0, 0)
	report(w)
}

// cmdHumanTool: `recheck <wf> --by NAME` (preflight again) and `publish-dry <wf> --action A --basis B --by NAME`.
// Both are read-only on the site; they run through the same runner as the DAG steps, so they land in the trace and
// the audit chain, with the clicking person named.
func cmdHumanTool(ctx context.Context, root, cmd, id string, rest []string) {
	runID, _ := resolveWF(root, id)
	e := open(root, runID)
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	by := fs.String("by", "", "who clicked (required)")
	action := fs.String("action", "", "action id")
	basis := fs.String("basis", "", "what the page is based on")
	note := fs.String("note", "", "source note")
	fs.Parse(rest)
	who, err := approverName(*by)
	if err != nil {
		fatal("%s: %v", cmd, err)
	}
	tool := map[string]string{"recheck": "preflight", "publish-dry": "publish_dry"}[cmd]
	humanTrace(e.runDir, who, cmd, "requested", cmd+" "+*action+" by "+who)
	out, err := NewStageRunner(root).Execute(ctx, tool, map[string]any{"run_id": runID, "action": *action, "basis": *basis, "note": *note})
	fmt.Println(out)
	if err != nil {
		fatal("%v", err)
	}
}
