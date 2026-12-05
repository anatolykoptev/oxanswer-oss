package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// repoRoot is the OxAnswer repo, two levels above panel/cmd/oxanswer-panel.
func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, flowTemplatePath)); err != nil {
		t.Skip("flow template not found: " + err.Error())
	}
	return root
}

func TestWorkflowNodesComeFromTemplate(t *testing.T) {
	steps, err := loadTemplate(repoRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	lv := levels(steps)
	for i, s := range steps {
		ids = append(ids, s.ID)
		if lv[s.ID] != i { // the template is one chain: depends_on gives each step its column
			t.Errorf("%s in column %d, want %d", s.ID, lv[s.ID], i)
		}
	}
	if got := strings.Join(ids, ","); got != "measure,diagnose,fix,approve,apply,preflight,publish_approve,publish" {
		t.Errorf("steps %s", got)
	}
	if steps[3].Kind != "approval" || steps[0].Retry.Max != 1 || steps[0].Config.TimeoutMS != 1500000 {
		t.Errorf("template facts lost: %+v", steps[0])
	}
}

func TestFlowBudgetFromMain(t *testing.T) {
	v, ok := flowBudget(repoRoot(t))
	if !ok || v <= 0 {
		t.Fatalf("budget %v %v", v, ok)
	}
}

// wfFixture lays out a repo (template + main.go) and one run with the given store rounds,
// trace lines and fixes; it returns the panel view model of the run.
func wfFixture(t *testing.T, stores map[string]string, trace []string, fixes string) VM {
	t.Helper()
	real := repoRoot(t)
	root := t.TempDir()
	for _, f := range []string{flowTemplatePath, flowMainPath} {
		b, err := os.ReadFile(filepath.Join(real, f))
		if err != nil {
			t.Fatal(err)
		}
		_ = os.MkdirAll(filepath.Join(root, filepath.Dir(f)), 0o755)
		_ = os.WriteFile(filepath.Join(root, f), b, 0o644)
	}
	runs := filepath.Join(root, "runs")
	dir := filepath.Join(runs, "run-1")
	_ = os.MkdirAll(filepath.Join(dir, "flow", "store"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "brief.json"), []byte(`{"business":{"name":"X","domain":"x.com"}}`), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "fixes.json"), []byte(fixes), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "trace.jsonl"), []byte(strings.Join(trace, "\n")+"\n"), 0o644)
	for name, body := range stores {
		_ = os.WriteFile(filepath.Join(dir, "flow", "store", name+".json"), []byte(body), 0o644)
	}
	SetAuditSource(root, runs)
	run, err := Store{Root: runs}.Run("run-1")
	if err != nil {
		t.Fatal(err)
	}
	return VM{Run: run, Base: "/admin", CBase: "/admin/tenant/x", Latest: true, Page: "workflow"}
}

// storeJSON is a stored workflow; each step is "state" or "state|result" or "state|result|start|end".
func storeJSON(state string, steps map[string]string, actions string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, `{"id":"oxflow-run-1","state":%q,"created_at_ms":1796418475029,"steps":[`, state)
	for i, id := range []string{"measure", "diagnose", "fix", "approve", "apply"} {
		if i > 0 {
			sb.WriteString(",")
		}
		p := strings.Split(steps[id], "|")
		res := `""`
		if len(p) > 1 && p[1] != "" {
			res = fmt.Sprintf("%q", p[1])
		}
		if id == "approve" && p[0] == "completed" {
			res = `{"actions":[` + actions + `]}`
		}
		fmt.Fprintf(&sb, `{"id":%q,"state":%q,"result":%s,"started_at_ms":1796418475064,"ended_at_ms":1796418475067}`, id, p[0], res)
	}
	sb.WriteString("]}")
	return sb.String()
}

func ev(ts, stage, step, decision, reason string) string {
	b, _ := json.Marshal(map[string]any{"ts": ts, "stage": stage, "step": step, "decision": decision, "reason": reason})
	return string(b)
}

func nodeByID(v WorkflowView, id string) wfNode {
	for _, c := range v.Cols {
		for _, n := range c {
			if n.ID == id {
				return n
			}
		}
	}
	return wfNode{}
}

const wfFixesPending = `{"drafts":[{"action_id":"act-07","title":"Fix A","status":"ready","approval":{"state":"pending"}},{"action_id":"act-09","title":"Fix B","status":"ready","approval":{"state":"pending"}}]}`

// A completed workflow whose approval was an automated test, later reset, must not read as a
// human approval. Falsification: drop the reset/standing check in BuildWorkflow -> approve reads
// "done" and Apply reads "done" -> RED.
func TestResetApprovalIsNotShownAsHumanApproval(t *testing.T) {
	steps := map[string]string{"measure": "completed|skipped: visibility.json exists", "diagnose": "completed|skipped: diagnosis.json exists",
		"fix": "completed|skipped: fixes.json exists", "approve": "completed", "apply": "completed|act-07: patch_failed (anchor not found)  [nothing published]"}
	trace := []string{
		ev("2026-12-04T21:08:02+00:00", "fix", "approval", "approved", "act-07 approved by someuser"),
		ev("2026-12-04T22:20:00+00:00", "fix", "approval", "reset", "act-07 approval at 21:08 was an automated test run under the OS account, not a person; reset to pending."),
	}
	vm := wfFixture(t, map[string]string{"oxflow-run-1": storeJSON("completed", steps, `"act-07"`)}, trace, wfFixesPending)
	v := BuildWorkflow(vm, "")
	ap, apply := nodeByID(v, "approve"), nodeByID(v, "apply")
	if ap.State != wsYou || ap.Produced != "Automated test approval, reset; no person has approved yet" {
		t.Errorf("approve node: %q / %q", ap.State, ap.Produced)
	}
	if apply.State != wsWaiting || !strings.Contains(apply.Note, "patch_failed") && !strings.Contains(apply.Note, "patch failed") {
		t.Errorf("apply node: %q note %q", apply.State, apply.Note)
	}
	if !ap.Active || v.Running || v.PollURL != "" {
		t.Errorf("active=%v running=%v poll=%q", ap.Active, v.Running, v.PollURL)
	}
	if !v.Gate.Show || v.Gate.Drafts != 2 {
		t.Errorf("gate %+v", v.Gate)
	}
}

func TestStandingApprovalReadsAsDone(t *testing.T) {
	steps := map[string]string{"measure": "completed", "diagnose": "completed", "fix": "completed", "approve": "completed", "apply": "completed|act-07: drafted"}
	fixes := `{"drafts":[{"action_id":"act-07","title":"Fix A","status":"ready","approval":{"state":"approved","by":"Anna Smith"}}]}`
	vm := wfFixture(t, map[string]string{"oxflow-run-1": storeJSON("completed", steps, `"act-07"`)}, nil, fixes)
	v := BuildWorkflow(vm, "")
	ap := nodeByID(v, "approve")
	if ap.State != wsDone || !strings.Contains(ap.Produced, "Anna Smith") || nodeByID(v, "apply").State != wsDone {
		t.Errorf("approve %q %q", ap.State, ap.Produced)
	}
}

func TestParkedAtGateAndRunningPoll(t *testing.T) {
	steps := map[string]string{"measure": "completed", "diagnose": "completed", "fix": "completed", "approve": "running", "apply": "pending"}
	vm := wfFixture(t, map[string]string{"oxflow-run-1": storeJSON("waiting_approval", steps, "")}, nil, wfFixesPending)
	v := BuildWorkflow(vm, "")
	ap := nodeByID(v, "approve")
	if ap.State != wsYou || !ap.Active || !v.Gate.Show || v.PollURL != "" {
		t.Errorf("parked: %+v gate %+v poll %q", ap.State, v.Gate, v.PollURL)
	}
	if v.Gate.Drafts != 2 { // the count lives in the callout under the chain, not in the node
		t.Errorf("gate drafts %d", v.Gate.Drafts)
	}
	for _, f := range ap.Facts {
		if strings.Contains(f.Text+f.Title, "Waiting for you") {
			t.Errorf("the node repeats the callout: %+v", f)
		}
	}

	steps = map[string]string{"measure": "completed", "diagnose": "running", "fix": "pending", "approve": "pending", "apply": "pending"}
	vm = wfFixture(t, map[string]string{"oxflow-run-1": storeJSON("running", steps, "")}, nil, wfFixesPending)
	v = BuildWorkflow(vm, "")
	if !v.Running || v.PollURL == "" || !nodeByID(v, "diagnose").Active || nodeByID(v, "fix").State != wsWaiting {
		t.Errorf("running: %+v", v)
	}
}

func TestRoundsReadFromStore(t *testing.T) {
	done := map[string]string{"measure": "completed", "diagnose": "completed", "fix": "completed", "approve": "completed", "apply": "completed|x"}
	parked := map[string]string{"measure": "completed", "diagnose": "completed", "fix": "completed", "approve": "running", "apply": "pending"}
	trace := []string{ev("2026-12-04T22:20:00+00:00", "fix", "approval", "reset", "act-07 approval was an automated test, reset")}
	vm := wfFixture(t, map[string]string{
		"oxflow-run-1":    storeJSON("completed", done, `"act-07"`),
		"oxflow-run-1-r2": strings.Replace(storeJSON("waiting_approval", parked, ""), `"created_at_ms":1796418475029`, fmt.Sprintf(`"created_at_ms":%d`, time.Date(2026, 12, 4, 23, 0, 0, 0, time.UTC).UnixMilli()), 1),
	}, trace, wfFixesPending)
	v := BuildWorkflow(vm, "")
	if len(v.Rounds) != 2 || v.Rounds[0].Text != "automated test approval, reset" || v.Rounds[1].Text != "waiting for a person" {
		t.Errorf("rounds %+v", v.Rounds)
	}
	if !strings.Contains(v.Status, "round 2") && !strings.Contains(v.Status, "Approval round 2") {
		t.Errorf("status %q", v.Status)
	}
	if nodeByID(v, "approve").State != wsYou {
		t.Error("latest round parked at the gate must read waiting for you")
	}
}

func TestNoWorkflowStored(t *testing.T) {
	vm := wfFixture(t, nil, nil, wfFixesPending)
	v := BuildWorkflow(vm, "")
	if v.Started || nodeByID(v, "measure").State != wsWaiting || !strings.Contains(v.Status, "No workflow") {
		t.Errorf("%+v", v.Status)
	}
}

// A stage's events are those of that stage only, and an approval reset belongs to the gate.
func TestStageEventsAreScoped(t *testing.T) {
	steps, _ := loadTemplate(repoRoot(t))
	for _, c := range []struct {
		e    Event
		want string
	}{
		{Event{Stage: "measure", Step: "call chatgpt B01 run1"}, "measure"},
		{Event{Stage: "flow", Step: "diagnose"}, "diagnose"},
		{Event{Stage: "fix", Step: "writer act-01"}, "fix"},
		{Event{Stage: "fix", Step: "approval", Decision: "reset"}, "approve"},
		{Event{Stage: "fix", Step: "apply"}, "apply"},
		{Event{Stage: "flow", Step: "workflow", Decision: "waiting_approval"}, ""},
		{Event{Stage: "flow", Step: "workflow", Decision: "started"}, "measure"},
		{Event{Stage: "human", Step: "apply"}, "apply"},
		{Event{Stage: "human", Step: "answer"}, ""},
	} {
		if got := eventStepID(c.e, steps); got != c.want {
			t.Errorf("%+v -> %q want %q", c.e, got, c.want)
		}
	}
}

// A gate's events default to the current round: the earlier round is one line, not its events.
func TestGateEventsAreTaggedByRound(t *testing.T) {
	done := map[string]string{"measure": "completed", "diagnose": "completed", "fix": "completed", "approve": "completed", "apply": "completed|x"}
	parked := map[string]string{"measure": "completed", "diagnose": "completed", "fix": "completed", "approve": "running", "apply": "pending"}
	trace := []string{
		ev("2026-12-04T22:10:00+00:00", "human", "approve", "Approved by someone", "act-07"),
		ev("2026-12-04T22:20:00+00:00", "fix", "approval", "reset", "act-07 approval was an automated test, reset"),
	}
	vm := wfFixture(t, map[string]string{
		"oxflow-run-1":    storeJSON("completed", done, `"act-07"`),
		"oxflow-run-1-r2": strings.Replace(storeJSON("waiting_approval", parked, ""), `"created_at_ms":1796418475029`, fmt.Sprintf(`"created_at_ms":%d`, time.Date(2026, 12, 4, 23, 0, 0, 0, time.UTC).UnixMilli()), 1),
	}, trace, wfFixesPending)
	v := BuildWorkflow(vm, "approve")
	if len(v.Events) == 0 || !strings.Contains(v.Events[0].Body, "Round 1: automated test approval, reset") {
		t.Fatalf("events %+v", v.Events)
	}
	for _, e := range v.Events[1:] {
		if strings.Contains(e.Body+e.Label, "Approved") {
			t.Errorf("an event of round 1 leaked into round 2: %+v", e)
		}
	}
}

func renderStr(t *testing.T, c interface {
	Render(context.Context, io.Writer) error
}) string {
	t.Helper()
	var b strings.Builder
	if err := c.Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// Bug: the gate's Events list showed "● ▭ → ▭" and nothing else. The earlier-round lines were Status
// items, which go-panel draws as From/To chips and never prints Body; and with no event in the current
// round the stage had no empty-state line.
// Mutation: set the earlier-round item Kind back to TimelineStatus in BuildWorkflow, or drop the
// NEvents==0 branch in WorkflowAside -> RED.
func TestGateTimelineShowsEarlierRoundAndEmptyState(t *testing.T) {
	done := map[string]string{"measure": "completed", "diagnose": "completed", "fix": "completed", "approve": "completed", "apply": "completed|x"}
	parked := map[string]string{"measure": "completed", "diagnose": "completed", "fix": "completed", "approve": "running", "apply": "pending"}
	trace := []string{ev("2026-12-04T22:20:00+00:00", "fix", "approval", "reset", "act-07 approval was an automated test, reset")}
	vm := wfFixture(t, map[string]string{
		"oxflow-run-1":    storeJSON("completed", done, `"act-07"`),
		"oxflow-run-1-r2": strings.Replace(storeJSON("waiting_approval", parked, ""), `"created_at_ms":1796418475029`, fmt.Sprintf(`"created_at_ms":%d`, time.Date(2026, 12, 4, 23, 0, 0, 0, time.UTC).UnixMilli()), 1),
	}, trace, wfFixesPending)
	v := BuildWorkflow(vm, "approve")
	html := renderStr(t, WorkflowAside(vm, v, false))
	_, events, ok := strings.Cut(html, "Events: ")
	if !ok {
		t.Fatalf("no events section: %s", html)
	}
	if strings.Contains(events, "timeline-status") {
		t.Errorf("an earlier-round line renders as an empty status chip row: %s", events)
	}
	if !strings.Contains(events, "Round 1: automated test approval, reset") {
		t.Errorf("earlier round not printed: %s", events)
	}
	if !strings.Contains(events, "Nothing was recorded for this round yet.") {
		t.Errorf("a stage with no event of its own has no empty-state line: %s", events)
	}
}

// Bug: at 390px the 8 chain columns were squeezed into one row, a letter per line. The column count is a
// CSS variable so the narrow rule can make it one column; an inline grid-template-columns would beat it.
// Mutation: put grid-template-columns back into wfCols (inline) or drop the 767px rule -> RED.
func TestWorkflowChainIsOneColumnOnNarrowScreens(t *testing.T) {
	vm := wfFixture(t, nil, nil, wfFixesPending)
	v := BuildWorkflow(vm, "")
	html := renderStr(t, WorkflowChain(vm, v))
	if strings.Contains(html, "grid-template-columns") {
		t.Errorf("the chain sets its columns inline, the narrow rule cannot override it: %s", html)
	}
	if !strings.Contains(html, "--wf-cols:8") {
		t.Errorf("column count variable missing")
	}
	css := renderStr(t, wfStyles())
	_, narrow, ok := strings.Cut(css, "@media (max-width:767px){")
	if !ok || !strings.Contains(narrow, ".wf-chain{grid-template-columns:minmax(0,1fr)}") || !strings.Contains(narrow, ".wf-caret-row{display:none}") {
		t.Errorf("no single-column rule at <=767px: %s", css)
	}
}
