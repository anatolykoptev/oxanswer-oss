package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Argv builders. Each returns the full argument vector (never a shell string);
// callers validate run and action ids against the files on disk first.

func fixArgv(uv string, verb, runID, actionID, by string, acceptGaps bool) []string {
	if verb != "approve" && verb != "reject" {
		return nil // apply goes through the approval gate only (flowApplyArgv)
	}
	argv := []string{uv, "run", "python", "-m", "oxanswer.fix", verb, runID, actionID}
	if verb == "approve" || verb == "reject" {
		argv = append(argv, "--by", by)
		if verb == "approve" && acceptGaps {
			argv = append(argv, "--accept-gaps")
		}
	}
	return argv
}

func redraftArgv(uv, runID string) []string {
	return []string{uv, "run", "python", "-m", "oxanswer.fix", "redraft", runID}
}

// Runner executes a validated argv in the OxAnswer repo with OXANSWER_RUNS set.
type Runner struct {
	Repo, RunsDir string
	Exec          func(ctx context.Context, argv []string, dir string, env []string) (string, error)
}

func osExec(ctx context.Context, argv []string, dir string, env []string) (string, error) {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) // #nosec G204 -- argv built by fixArgv, ids validated on disk
	cmd.Dir, cmd.Env = dir, env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (r Runner) run(argv []string, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	env := append(os.Environ(), "OXANSWER_RUNS="+r.RunsDir)
	ex := r.Exec
	if ex == nil {
		ex = osExec
	}
	return ex(ctx, argv, r.Repo, env)
}

func lastLine(s string) string {
	ls := strings.Split(strings.TrimSpace(s), "\n")
	l := ls[len(ls)-1]
	if len(l) > 300 {
		l = l[:300]
	}
	return l
}

const (
	timeoutDecide = 60 * time.Second
	timeoutApply  = 180 * time.Second
	timeoutRedraf = 15 * time.Minute
)

// Actions is the write side: every human act goes through here.
type Actions struct {
	Store  Store
	Runner Runner
	UV     string
	Now    func() time.Time

	mu      sync.Mutex
	qmu     sync.Mutex // serialises read-modify-write of a company's queries.json
	redraft map[string]*RedraftState
}

type RedraftState struct {
	State    string // running | done | failed
	Tail     string
	Finished time.Time
}

func NewActions(s Store, r Runner, uv string) *Actions {
	SetAuditSource(r.Repo, r.RunsDir)
	return &Actions{Store: s, Runner: r, UV: uv, Now: time.Now, redraft: map[string]*RedraftState{}}
}

// Decide approves or rejects through the fix stage's own CLI. The CLI appends
// the approval event to trace.jsonl (name included), so none is written here.
func (a *Actions) Decide(runID, actionID, verb, by string, acceptGaps bool) error {
	if verb != "approve" && verb != "reject" {
		return errBadID
	}
	d, _, err := a.Store.Draft(runID, actionID)
	if err != nil {
		return err
	}
	name, err := CleanName(by)
	if err != nil {
		return err
	}
	gaps := acceptGaps && d.Status == "needs_facts"
	if out, err := a.Runner.run(fixArgv(a.UV, verb, runID, actionID, name, gaps), timeoutDecide); err != nil {
		return fmt.Errorf("%s failed: %s", verb, lastLine(out))
	}
	return nil
}

// flowArgv builds an oxanswer-flow command (the go-workflow approval gate) for the repo root.
func flowArgv(repo, verb string, args ...string) []string {
	return append([]string{filepath.Join(repo, "flow", "bin", "oxanswer-flow"), "--root", repo, verb}, args...)
}

// flowApplyArgv approves the given drafts at the workflow's gate: it records the
// approval under by, writes the audit chain and resumes the DAG to its apply step.
// This is the only apply path; oxanswer.fix apply is never called directly.
func flowApplyArgv(repo, runID string, ids []string, by string) []string {
	return flowArgv(repo, "approve", flowPrefix+runID, "--actions", strings.Join(ids, ","), "--by", by)
}

const flowPrefix = "oxflow-"

// approvedPending lists the drafts a human approved that have not been applied.
func approvedPending(r *Run) []string {
	var ids []string
	for _, d := range r.Fixes.Drafts {
		if d.Approval.State == "approved" && (d.Apply == nil || d.Apply.Status == "failed" || d.Apply.Status == "credential_missing" || d.Apply.Status == "dry_run") {
			ids = append(ids, d.ActionID)
		}
	}
	return ids
}

// Apply sends every approved, not yet applied draft through the workflow's
// approval gate in one step (the workflow's approval is one decision for the
// run, so the apply is a batch). actionID must be one of them. If the run's
// workflow does not exist or is not parked at the gate, it is started first
// (stages with output are skipped, so that costs nothing). The click-by name is
// traced as a human event.
func (a *Actions) Apply(runID, actionID, by string) error {
	r, err := a.Store.Run(runID)
	if err != nil {
		return err
	}
	ids := approvedPending(r)
	found := false
	for _, id := range ids {
		found = found || id == actionID
	}
	if !found {
		return fmt.Errorf("only an approved draft can be applied")
	}
	name, err := CleanName(by)
	if err != nil {
		return err
	}
	dir, _ := a.Store.RunDir(runID)
	repo := a.Runner.Repo
	if err := a.openApproveGate(runID, name); err != nil {
		return fmt.Errorf("apply failed: %v", err)
	}
	out, err := a.Runner.run(flowApplyArgv(repo, runID, ids, name), timeoutApply)
	verdict := "Applied as draft"
	if err == nil {
		// flow approve exits 0 even when the apply step errors; the fix stage records each result in fixes.json.
		if r2, e := a.Store.Run(runID); e == nil {
			for _, d := range r2.Fixes.Drafts {
				for _, id := range ids {
					if d.ActionID == id && d.Apply == nil {
						err = fmt.Errorf("no apply result recorded for %s", id)
					}
				}
			}
		}
	}
	if err != nil {
		verdict = "Apply failed"
	}
	_ = AppendHumanEvent(dir, "apply", verdict+" by "+name, strings.Join(ids, ",")+": "+lastLine(out), name, a.Now())
	if err != nil {
		return fmt.Errorf("apply failed: %s", lastLine(out+" "+err.Error()))
	}
	return nil
}

// SaveAnswer upserts one expert answer in expert-answers.json (empty clears it).
func (a *Actions) SaveAnswer(runID, qid, answer, by string) error {
	r, err := a.Store.Run(runID)
	if err != nil {
		return err
	}
	known := false
	for _, q := range r.Questions {
		known = known || q.ID == qid
	}
	if !known {
		return errNoQ
	}
	name, err := CleanName(by)
	if err != nil {
		return err
	}
	answer = strings.TrimSpace(answer)
	if len([]rune(answer)) > answerMax {
		return fmt.Errorf("answer too long")
	}
	dir, _ := a.Store.RunDir(runID)
	cur := []Answer{}
	for _, x := range r.Answers {
		if x.QuestionID != qid {
			cur = append(cur, x)
		}
	}
	if answer != "" {
		cur = append(cur, Answer{QuestionID: qid, Answer: answer, By: name, At: a.Now().UTC().Format("2006-01-02T15:04:05+00:00")})
	}
	b, err := json.MarshalIndent(cur, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "expert-answers.json.tmp")
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, "expert-answers.json")); err != nil {
		return err
	}
	verb := "saved"
	if answer == "" {
		verb = "cleared"
	}
	short := answer
	if len([]rune(short)) > 140 {
		short = string([]rune(short)[:140])
	}
	return AppendHumanEvent(dir, "answer", "Answer "+verb+" by "+name, qid+": "+short, name, a.Now())
}

// StartRedraft launches `fix redraft` in the background; progress is read via
// Redraft(runID) and the trace.
func (a *Actions) StartRedraft(runID, by string) error {
	r, err := a.Store.Run(runID)
	if err != nil {
		return err
	}
	name, err := CleanName(by)
	if err != nil {
		return err
	}
	if len(r.Answers) == 0 {
		return fmt.Errorf("answer one question first")
	}
	a.mu.Lock()
	if s := a.redraft[runID]; s != nil && s.State == stateRunning {
		a.mu.Unlock()
		return fmt.Errorf("a re-draft is already running")
	}
	st := &RedraftState{State: stateRunning}
	a.redraft[runID] = st
	a.mu.Unlock()
	dir, _ := a.Store.RunDir(runID)
	_ = AppendHumanEvent(dir, "redraft", "Re-draft started by "+name, runID, name, a.Now())
	go func() {
		out, err := a.Runner.run(redraftArgv(a.UV, runID), timeoutRedraf)
		a.mu.Lock()
		defer a.mu.Unlock()
		st.State, st.Tail, st.Finished = stateDone, lastLine(out), a.Now()
		if err != nil {
			st.State = stateFailed
		}
	}()
	return nil
}

func (a *Actions) Redraft(runID string) RedraftState {
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.redraft[runID]; s != nil {
		return *s
	}
	return RedraftState{}
}
