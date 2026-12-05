package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestIDShape(t *testing.T) {
	for id, want := range map[string]bool{
		"20261204-1249-oxdrum": true, "act-01": true, "a.b_c": true,
		"": false, "../etc": false, "a/b": false, "-rf": false, ".hidden": false, "a b": false, "a;b": false,
		strings.Repeat("x", 200): false,
	} {
		if got := idRE.MatchString(id); got != want {
			t.Errorf("idRE(%q)=%v want %v", id, got, want)
		}
	}
}

func fixture(t *testing.T) Store {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "run-1")
	_ = os.MkdirAll(filepath.Join(dir, "drafts"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "brief.json"), []byte(`{"business":{"name":"X","domain":"x.com"}}`), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "fixes.json"), []byte(`{"drafts":[{"action_id":"act-01","status":"ready","approval":{"state":"approved","by":"A"}}]}`), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "interview.json"), []byte(`{"questions":[{"id":"q-01","question":"?"}]}`), 0o644)
	_ = os.WriteFile(filepath.Join(root, "stray.json"), []byte(`{}`), 0o644)
	return Store{Root: root}
}

func TestValidationAgainstDisk(t *testing.T) {
	s := fixture(t)
	if _, err := s.Run("run-1"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"nope", "../run-1", "run-1/..", ""} {
		if _, err := s.Run(id); err == nil {
			t.Errorf("Run(%q) accepted", id)
		}
	}
	if _, _, err := s.Draft("run-1", "act-01"); err != nil {
		t.Error(err)
	}
	for _, id := range []string{"act-99", "../x", "act-01/../act-01"} {
		if _, _, err := s.Draft("run-1", id); err == nil {
			t.Errorf("Draft(%q) accepted", id)
		}
	}
}

func TestArgvBuilder(t *testing.T) {
	got := fixArgv("/bin/uv", "approve", "run-1", "act-01", "Anna Smith", true)
	want := []string{"/bin/uv", "run", "python", "-m", "oxanswer.fix", "approve", "run-1", "act-01", "--by", "Anna Smith", "--accept-gaps"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("approve argv %v", got)
	}
	if g := fixArgv("/bin/uv", "reject", "r", "a", "B", true); strings.Contains(strings.Join(g, " "), "accept-gaps") {
		t.Error("reject must not carry --accept-gaps")
	}
	if g := fixArgv("/bin/uv", "apply", "r", "a", "B", false); g != nil {
		t.Errorf("apply must not have a direct oxanswer.fix argv: %v", g)
	}
	want = []string{"/r/flow/bin/oxanswer-flow", "--root", "/r", "approve", "oxflow-run-1", "--actions", "act-01,act-03", "--by", "Anna Smith"}
	if g := flowApplyArgv("/r", "run-1", []string{"act-01", "act-03"}, "Anna Smith"); !reflect.DeepEqual(g, want) {
		t.Errorf("flow apply argv %v", g)
	}
}

// Apply goes through the workflow's approval gate (oxanswer-flow approve), starting the
// workflow first when it is not parked there, and never calls oxanswer.fix apply.
// Falsification: make Apply run fixArgv/oxanswer.fix apply again -> RED.
func TestApplyUsesApprovalGate(t *testing.T) {
	s := fixture(t)
	dir := filepath.Join(s.Root, "run-1")
	var calls [][]string
	parked := false
	r := Runner{Repo: "/repo", RunsDir: s.Root, Exec: func(_ context.Context, argv []string, _ string, _ []string) (string, error) {
		calls = append(calls, argv)
		switch argv[3] {
		case "status":
			if parked {
				return "state=waiting_approval", nil
			}
			return "", os.ErrNotExist
		case "start":
			parked = true
			return "state=waiting_approval", nil
		case "approve":
			_ = os.WriteFile(filepath.Join(dir, "fixes.json"), []byte(`{"drafts":[{"action_id":"act-01","status":"ready","approval":{"state":"approved","by":"A"},"apply":{"status":"payload_only","at":"2026-12-04T12:00:00+00:00"}}]}`), 0o644)
		}
		return "", nil
	}}
	a := NewActions(s, r, "uv")
	if err := a.Apply("run-1", "act-99", "Anna"); err == nil {
		t.Fatal("applied a draft that is not approved")
	}
	if err := a.Apply("run-1", "act-01", "Anna"); err != nil {
		t.Fatal(err)
	}
	var verbs []string
	for _, c := range calls {
		if strings.Contains(strings.Join(c, " "), "oxanswer.fix") {
			t.Errorf("direct oxanswer.fix call: %v", c)
		}
		verbs = append(verbs, c[3])
	}
	if !reflect.DeepEqual(verbs, []string{"status", "start", "approve"}) {
		t.Errorf("flow sequence %v", verbs)
	}
	last := calls[len(calls)-1]
	if !reflect.DeepEqual(last[4:], []string{"oxflow-run-1", "--actions", "act-01", "--by", "Anna"}) {
		t.Errorf("approve argv %v", last)
	}
}

func TestCleanName(t *testing.T) {
	for in, ok := range map[string]bool{"Anna": true, "  Anna  Smith ": true, "": false, "-rf": false, "a\x01b": false} {
		if _, err := CleanName(in); (err == nil) != ok {
			t.Errorf("CleanName(%q) err=%v", in, err)
		}
	}
}

// Decide must never reach the CLI with a bad name, an unknown action or a
// verb outside approve|reject; a good call passes the name as ONE argv element.
func TestDecideRunsArgvOnly(t *testing.T) {
	s := fixture(t)
	var calls [][]string
	r := Runner{Repo: ".", RunsDir: s.Root, Exec: func(_ context.Context, argv []string, _ string, env []string) (string, error) {
		calls = append(calls, argv)
		return "", nil
	}}
	a := NewActions(s, r, "uv")
	for _, c := range []struct{ run, act, verb, by string }{
		{"run-1", "act-01", "approve", ""}, {"run-1", "act-01", "approve", "-x"}, {"run-1", "act-99", "approve", "A"},
		{"nope", "act-01", "approve", "A"}, {"run-1", "act-01", "publish", "A"},
	} {
		if err := a.Decide(c.run, c.act, c.verb, c.by, false); err == nil {
			t.Errorf("Decide(%+v) accepted", c)
		}
	}
	if len(calls) != 0 {
		t.Fatalf("CLI reached on bad input: %v", calls)
	}
	if err := a.Decide("run-1", "act-01", "approve", "Anna; rm -rf /", false); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || calls[0][len(calls[0])-1] != "Anna; rm -rf /" {
		t.Errorf("name must be a single argv element: %v", calls)
	}
}

func TestAnswerWritesTraceWithBy(t *testing.T) {
	s := fixture(t)
	a := NewActions(s, Runner{}, "uv")
	a.Now = func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) }
	if err := a.SaveAnswer("run-1", "q-01", " 15% ", "Anna"); err != nil {
		t.Fatal(err)
	}
	r, _ := s.Run("run-1")
	if len(r.Answers) != 1 || r.Answers[0].Answer != "15%" || r.Answers[0].By != "Anna" {
		t.Errorf("answers %+v", r.Answers)
	}
	if n := len(r.Trace); n != 1 || r.Trace[0].By != "Anna" || r.Trace[0].Stage != "human" {
		t.Errorf("trace %+v", r.Trace)
	}
	if err := a.SaveAnswer("run-1", "q-99", "x", "Anna"); err == nil {
		t.Error("unknown question accepted")
	}
	if err := a.SaveAnswer("run-1", "q-01", "", "Anna"); err != nil {
		t.Fatal(err)
	}
	if r, _ = s.Run("run-1"); len(r.Answers) != 0 {
		t.Error("empty answer must clear")
	}
}

func TestRenderDraftMarksSentences(t *testing.T) {
	i0, i1 := 0, 1
	md := "# Title\n\nWe ship fast. We ship <b>free</b> everywhere.\n\n- Bullet one. **Bold end.**\n"
	got := RenderDraft(md, []Claim{{SentenceIdx: &i0, Verified: true}, {SentenceIdx: &i1, Verified: false}})
	for _, w := range []string{`<mark class="ok" id="s-0">We ship fast.</mark>`, `<del class="bad" id="s-1">`, `href="#c-0"`, `href="#c-1"`, "<h2", "<li>"} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in %s", w, got)
		}
	}
	if strings.Contains(got, "<b>") || strings.Contains(got, "⟦") {
		t.Errorf("raw HTML or a mark token leaked: %s", got)
	}
}

func TestVerifyMarkNeverInventsATime(t *testing.T) {
	page := Claim{Verified: true, Provenance: &Provenance{SourceKind: "live_page", URL: "https://oxdrum.com/areas"}}
	lead, text := verifyMark(page)
	if lead != "Checked" || !strings.Contains(text, "time not recorded") || !strings.Contains(text, "oxdrum.com") || strings.Contains(text, "20") {
		t.Errorf("old claim: %q %q", lead, text)
	}
	page.CheckedAt = "2026-12-04T21:21:57+00:00"
	page.Checker = &struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
	}{"local", "qwen4"}
	if _, text = verifyMark(page); !strings.Contains(text, "Fact-checker (qwen4)") || strings.Contains(text, "not recorded") {
		t.Errorf("stamped claim: %q", text)
	}
	exp := Claim{Verified: true, Provenance: &Provenance{SourceKind: "expert_interview", QuestionID: "q-04", By: "Anna", AnsweredAt: "2026-12-04T22:00:00+00:00"}}
	if lead, text = verifyMark(exp); lead != "Expert answer" || !strings.Contains(text, "q-04") || !strings.Contains(text, "not verified against a page") {
		t.Errorf("expert: %q %q", lead, text)
	}
	if lead, _ = verifyMark(Claim{Verified: true, Provenance: &Provenance{SourceKind: "forum", URL: "https://reddit.com/r/x"}}); lead != "Community report" {
		t.Errorf("forum lead %q", lead)
	}
	if lead, _ = verifyMark(Claim{CheckNote: "no evidence"}); lead != "Removed" {
		t.Errorf("removed lead %q", lead)
	}
}

func TestOwnerDocsNeverShowLocalPaths(t *testing.T) {
	p := "~/src/oxdrum-site/docs/plans/2026-12-01-oxdrum-v1.md section 1"
	if got := ownerDocLabel(p); got != "Owner's site plan (2026-12-01)" {
		t.Errorf("label %q", got)
	}
	c := Claim{Verified: true, CheckNote: "Owner states it in " + p + ".", Provenance: &Provenance{SourceKind: "owner_docs", URL: p}}
	lead, text := verifyMark(c)
	if strings.Contains(lead+text, "/src/") || strings.Contains(lead+text, "~/") || !strings.Contains(text, "site plan") {
		t.Errorf("path leaked: %q %q", lead, text)
	}
	if got := scrubPaths(c.CheckNote); strings.Contains(got, "/src/") {
		t.Errorf("scrubPaths left a path: %q", got)
	}
}

func TestFixesCountsHeaderAndRoles(t *testing.T) {
	ok := func(kind string) Claim { return Claim{Verified: true, Provenance: &Provenance{SourceKind: kind}} }
	d := Draft{ActionID: "act-01", Status: "needs_facts", Questions: []string{"q-01", "q-02", "q-03"},
		Claims:  []Claim{ok("live_page"), ok("live_page"), ok("owner_docs"), ok("expert_interview"), {Verified: false}},
		Removed: []Removed{{}}}
	if got, want := draftHeader(d), "2 checked against the site, 1 stated by the owner, 1 from the expert, 2 removed"; !strings.HasPrefix(got, want) {
		t.Errorf("header %q lacks %q", got, want)
	}
	if v, r, _ := d.Counts(); checkedLine(d) != fmt.Sprintf("%d verified, %d removed", v, r) || v+r != len(d.Claims)+len(d.Removed) {
		t.Errorf("row %q does not add up", checkedLine(d))
	}
	run := &Run{ID: "r"}
	run.Fixes.Drafts = []Draft{d}
	if c := countsOf(run); c.Claims != 4 || c.Removed != 2 {
		t.Errorf("overview %d verified, %d removed", c.Claims, c.Removed)
	}
	labels := func(vm VM, st string) (out []string) {
		for _, a := range draftBar(vm, d, st).Actions {
			out = append(out, a.Label)
		}
		return
	}
	appr := VM{Run: run, Role: roleApprover}
	if got := strings.Join(labels(appr, fixNeeds), ","); got != "Back to fixes,Reject" {
		t.Errorf("needs-facts draft actions: %s", got)
	}
	if got := draftBar(appr, d, fixNeeds).Secondary; got != "Needs 3 answers from the expert first" {
		t.Errorf("reason %q", got)
	}
	if got := strings.Join(labels(appr, fixReady), ","); !strings.Contains(got, "Approve") {
		t.Errorf("ready draft lost Approve: %s", got)
	}
	viewer := VM{Run: run, Role: roleViewer}
	for _, st := range []string{fixReady, fixNeeds} {
		if got := strings.Join(labels(viewer, st), ","); got != "Back to fixes" {
			t.Errorf("viewer sees actions on %s: %s", st, got)
		}
	}
	if n := len(quoteLines("Delivery and setup\nA technician on site\nTeardown after the event")); n != 3 {
		t.Errorf("list quote split into %d", n)
	}
}

// An old run has no per-claim stamp, but its trace has the factcheck event per draft: the claim
// shows that time marked "from the run log"; a draft with no event stays "not recorded".
// Reverting fillCheckStamps (the call in Store.Run) turns this red.
func TestCheckStampsComeFromTheRunLog(t *testing.T) {
	r := &Run{Trace: []Event{
		{TS: "2026-12-04T20:45:45+00:00", Stage: "fix", Step: "factcheck", Reason: "act-02: 33 claims, 3 unverified"},
		{TS: "2026-12-04T20:46:06+00:00", Stage: "fix", Step: "factcheck", Reason: "act-02: 2 still unverified after rewrite"},
		{TS: "2026-12-04T20:50:00+00:00", Stage: "fix", Step: "writer", Reason: "act-09: drafted"},
	}}
	r.Fixes.Drafts = []Draft{
		{ActionID: "act-02", Claims: []Claim{{Verified: true}, {Verified: true, CheckedAt: "2026-12-04T22:00:00+00:00"}}},
		{ActionID: "act-09", Claims: []Claim{{Verified: true}}},
	}
	fillCheckStamps(r)
	c := r.Fixes.Drafts[0].Claims
	if c[0].CheckedAt != "2026-12-04T20:46:06+00:00" || !c[0].CheckedFromLog {
		t.Errorf("no stamp from the log: %+v", c[0])
	}
	if c[1].CheckedAt != "2026-12-04T22:00:00+00:00" || c[1].CheckedFromLog {
		t.Errorf("a claim's own stamp was overwritten: %+v", c[1])
	}
	if got := r.Fixes.Drafts[1].Claims[0]; got.CheckedAt != "" {
		t.Errorf("no event, yet a time was invented: %+v", got)
	}
	if _, txt := verifyMark(c[0]); !strings.Contains(txt, "(from the run log)") || strings.Contains(txt, "time not recorded") {
		t.Errorf("mark %q", txt)
	}
	if _, txt := verifyMark(r.Fixes.Drafts[1].Claims[0]); !strings.Contains(txt, "not recorded") {
		t.Errorf("mark %q", txt)
	}
}

// Overview and Workflow read one apply answer: an apply file from an earlier round does not
// count once the draft's approval was reset, and a payload-only apply never reads as applied.
func TestApplyNowCountsCurrentApprovalsAndSaysPayload(t *testing.T) {
	r := &Run{AppliedAt: map[string]string{"act-08": "t", "act-05": "t"}, ApplyStatus: map[string]string{"act-08": "payload_only", "act-05": "drafted"}}
	r.Fixes.Drafts = []Draft{{ActionID: "act-08"}, {ActionID: "act-05"}}
	r.Fixes.Drafts[0].Approval.State, r.Fixes.Drafts[1].Approval.State = "pending", "approved"
	if w, p := r.applyNow(); w != 1 || p != 0 {
		t.Errorf("reset draft counted: written %d prepared %d", w, p)
	}
	r.Fixes.Drafts[0].Approval.State = "approved"
	w, p := r.applyNow()
	if got := applyLabel(w, p); !strings.Contains(got, "1 payload prepared, not written") || strings.Contains(got, "applied") {
		t.Errorf("label %q", got)
	}
	if applyLabel(0, 0) != notStarted {
		t.Error("empty label")
	}
}
