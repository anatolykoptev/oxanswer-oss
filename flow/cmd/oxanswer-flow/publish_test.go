package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	workflow "github.com/anatolykoptev/go-workflow"
	"github.com/anatolykoptev/go-workflow/store"
)

func pyArgv(mod string, rest ...string) []string {
	return append([]string{"uv", "run", "python", "-m", "oxanswer." + mod}, rest...)
}

func TestPublishCommands(t *testing.T) {
	good := map[string]any{"run_id": "r1", "actions": []any{"act-06"}, "by": "Anna Reviewer", "digest": "abc123", "basis": "own-experience", "note": ""}
	cmds, err := BuildCommands("publish", good)
	want := [][]string{pyArgv("fix", "publish", "r1", "act-06", "--by=Anna Reviewer", "--digest=abc123", "--basis=own-experience", "--note=")}
	if err != nil || !reflect.DeepEqual(cmds, want) {
		t.Fatalf("got %v %v", cmds, err)
	}
	with := func(k string, v any) map[string]any {
		m := map[string]any{}
		for a, b := range good {
			m[a] = b
		}
		m[k] = v
		return m
	}
	// the gate passed nothing (reference never resolved): nothing runs, no error
	if c, err := BuildCommands("publish", with("actions", "$steps.publish_approve.actions")); err != nil || len(c) != 0 {
		t.Errorf("unresolved gate must run nothing: %v %v", c, err)
	}
	for name, args := range map[string]map[string]any{
		"no name":        with("by", ""),
		"unresolved by":  with("by", "$steps.publish_approve.by"),
		"flag-like name": with("by", "--x"),
		"no digest":      with("digest", ""),
		"bad basis":      with("basis", "trust-me"),
		"two ids":        with("actions", []any{"act-01", "act-02"}),
		"bad id":         with("actions", []any{"a; rm -rf /"}),
	} {
		if c, err := BuildCommands("publish", args); err == nil {
			t.Errorf("%s: want an error, got %v", name, c)
		}
	}
}

type tpl struct {
	Steps []struct {
		ID        string         `json:"id"`
		Kind      string         `json:"kind"`
		DependsOn []string       `json:"depends_on"`
		Config    map[string]any `json:"config"`
	} `json:"steps"`
}

// The DAG shape is the guarantee: publish runs only behind publish_approve, which only runs after a green-able preflight.
// Falsification: drop publish's depends_on or point its actions at another step -> RED.
func TestTemplatePublishIsGated(t *testing.T) {
	var d tpl
	if err := json.Unmarshal(templateJSON, &d); err != nil {
		t.Fatal(err)
	}
	by := map[string]int{}
	for i, s := range d.Steps {
		by[s.ID] = i
	}
	get := func(id string) int {
		i, ok := by[id]
		if !ok {
			t.Fatalf("no step %s", id)
		}
		return i
	}
	pub, gate, pre := d.Steps[get("publish")], d.Steps[get("publish_approve")], d.Steps[get("preflight")]
	if gate.Kind != "approval" || !reflect.DeepEqual(gate.DependsOn, []string{"preflight"}) {
		t.Errorf("publish_approve must be a human approval after preflight: %+v", gate)
	}
	if !reflect.DeepEqual(pub.DependsOn, []string{"publish_approve"}) {
		t.Errorf("publish must depend only on publish_approve: %v", pub.DependsOn)
	}
	if !reflect.DeepEqual(pre.DependsOn, []string{"apply"}) {
		t.Errorf("preflight runs after apply: %v", pre.DependsOn)
	}
	args, _ := pub.Config["args"].(map[string]any)
	for k, v := range map[string]string{"actions": "actions", "by": "by", "digest": "digest", "basis": "basis"} {
		if args[k] != "$steps.publish_approve."+v {
			t.Errorf("publish arg %s = %v, want the gate's %s", k, args[k], v)
		}
	}
	for _, s := range d.Steps {
		if s.Config["tool"] == "publish" && s.ID != "publish" {
			t.Errorf("a second step calls publish: %s", s.ID)
		}
	}
}

type fakeTools struct {
	mu    sync.Mutex
	calls []string
	args  map[string]map[string]any
}

func (f *fakeTools) Execute(_ context.Context, name string, args map[string]any) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, name)
	f.args[name] = args
	return "ok", nil
}

// End to end through the real go-workflow engine and the real template: nothing is published until a person passes
// the publish gate, and then only the ids, name and digest they passed.
func TestPublishOnlyAfterTheGate(t *testing.T) {
	dir := t.TempDir()
	st, err := store.NewFileStore(filepath.Join(dir, "store"))
	if err != nil {
		t.Fatal(err)
	}
	ft := &fakeTools{args: map[string]map[string]any{}}
	eng := workflow.NewEngine(st, workflow.WithToolRunner(ft))
	tdir := t.TempDir()
	_ = os.WriteFile(filepath.Join(tdir, "oxanswer.json"), templateJSON, 0o600)
	w, err := workflow.NewTemplateStore(tdir).Instantiate("oxanswer", "oxflow-r1", "test", map[string]any{"run_id": "r1"})
	if err != nil {
		t.Fatal(err)
	}
	w.IdempotencyKey = w.ID
	_ = st.Save(w)
	ctx := context.Background()
	if err := eng.StartAsync(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	waitState := func(want workflow.WorkflowState) *workflow.Workflow {
		for i := 0; i < 200; i++ {
			if x, ok := st.Load(w.ID); ok && x.State == want {
				return x
			}
			time.Sleep(25 * time.Millisecond)
		}
		x, _ := st.Load(w.ID)
		t.Fatalf("workflow stuck in %s, want %s; calls %v", x.State, want, ft.calls)
		return nil
	}
	waitState(workflow.StateWaitingApproval)
	if err := eng.HandleApprovalWithData(w.ID, true, map[string]any{"actions": []any{"act-06"}}, "approve"); err != nil {
		t.Fatal(err)
	}
	_ = eng.RunToCompletion(ctx, w.ID)
	x := waitState(workflow.StateWaitingApproval)
	if x.GetStep("approve").State != workflow.StepCompleted || x.GetStep(publishGate).State != workflow.StepPending {
		t.Fatalf("must park at the publish gate after apply and preflight: %v", x.Steps)
	}
	if !reflect.DeepEqual(ft.calls, []string{"measure", "diagnose", "fix", "apply", "preflight"}) {
		t.Fatalf("before the publish gate only these may run: %v", ft.calls)
	}
	// the approve gate cannot be used to reach publish, and publish cannot be skipped to
	if err := eng.HandleApprovalWithData(w.ID, true, map[string]any{"actions": []any{"act-06"}}, "approve"); err == nil {
		t.Error("the finished approve gate must not accept a second approval")
	}
	data := map[string]any{"actions": []any{"act-06"}, "by": "Anna Reviewer", "digest": "d1g3st", "basis": "own-experience", "note": "n"}
	if err := eng.HandleApprovalWithData(w.ID, true, data, publishGate); err != nil {
		t.Fatal(err)
	}
	_ = eng.RunToCompletion(ctx, w.ID)
	waitState(workflow.StateCompleted)
	if ft.calls[len(ft.calls)-1] != "publish" {
		t.Fatalf("publish must run after the gate: %v", ft.calls)
	}
	a := ft.args["publish"]
	if a["by"] != "Anna Reviewer" || a["digest"] != "d1g3st" || !strings.Contains(toStr(a["actions"]), "act-06") {
		t.Errorf("publish got %v", a)
	}
}

func toStr(v any) string { b, _ := json.Marshal(v); return string(b) }

// A publish gate rejected by a person cancels the workflow: the publish step never runs.
func TestRejectedPublishGateNeverPublishes(t *testing.T) {
	dir := t.TempDir()
	st, _ := store.NewFileStore(filepath.Join(dir, "store"))
	ft := &fakeTools{args: map[string]map[string]any{}}
	eng := workflow.NewEngine(st, workflow.WithToolRunner(ft))
	tdir := t.TempDir()
	_ = os.WriteFile(filepath.Join(tdir, "oxanswer.json"), templateJSON, 0o600)
	w, _ := workflow.NewTemplateStore(tdir).Instantiate("oxanswer", "oxflow-r2", "test", map[string]any{"run_id": "r2"})
	w.IdempotencyKey = w.ID
	_ = st.Save(w)
	ctx := context.Background()
	_ = eng.StartAsync(ctx, w.ID)
	wait := func() {
		for i := 0; i < 200; i++ {
			if x, _ := st.Load(w.ID); x.State == workflow.StateWaitingApproval {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatal("stuck")
	}
	wait()
	_ = eng.HandleApprovalWithData(w.ID, true, map[string]any{"actions": []any{"act-06"}}, "approve")
	_ = eng.RunToCompletion(ctx, w.ID)
	wait()
	if err := eng.HandleApproval(w.ID, false, publishGate); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	for _, c := range ft.calls {
		if c == "publish" {
			t.Fatalf("publish ran after a rejected gate: %v", ft.calls)
		}
	}
}
