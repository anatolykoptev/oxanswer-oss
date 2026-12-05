package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func pubFixture(t *testing.T, rows []PubRow, rec *pubRecord) (Store, *Run, Draft) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "run-1")
	for _, d := range []string{"drafts", "preflight", "publish"} {
		_ = os.MkdirAll(filepath.Join(dir, d), 0o755)
	}
	write := func(name string, v any) {
		b, _ := json.Marshal(v)
		_ = os.WriteFile(filepath.Join(dir, name), b, 0o644)
	}
	write("brief.json", map[string]any{"business": map[string]any{"name": "X", "domain": "x.com"}})
	write("fixes.json", map[string]any{"drafts": []any{map[string]any{"action_id": "act-06", "title": "T", "kind": "extend", "status": "ready",
		"approval": map[string]any{"state": "approved", "by": "Anna"}, "apply": map[string]any{"status": "drafted", "at": "2026-12-04T10:00:00+00:00"}}}})
	_ = os.WriteFile(filepath.Join(dir, "drafts", "act-06.md"), []byte("# T\n"), 0o644)
	write("preflight/act-06.json", map[string]any{"rows": rows, "checked_at": "2026-12-04T10:00:00+00:00", "provenance_summary": "3 verified claims", "suggested_basis": "own-experience"})
	if rec != nil {
		write("publish/act-06.json", rec)
	}
	SetAuditSource(root, root)
	s := Store{Root: root}
	r, err := s.Run("run-1")
	if err != nil {
		t.Fatal(err)
	}
	return s, r, r.Fixes.Drafts[0]
}

var (
	greenRow = PubRow{ID: "title", Label: "Title", Short: "title", OK: true, Word: "OK", Reason: "Present."}
	redRow   = PubRow{ID: "meta_description", Label: "Meta description", Short: "meta description", OK: false, Word: "Missing", Reason: "The meta description is empty."}
	ogRow    = PubRow{ID: "og_image", Label: "OG image", Short: "OG image", OK: false, Word: "Missing", Reason: "none"}
)

func renderPub(t *testing.T, vm VM, d Draft) string {
	t.Helper()
	var b bytes.Buffer
	if err := PublishPanel(vm, d, "row").Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// Falsification: make pubButton return enabled with a red row, or render the button without `disabled` -> RED.
func TestPublishDraftButtonIsDisabledWhileAnyRowIsRed(t *testing.T) {
	if ok, why := pubButton([]PubRow{greenRow, redRow, ogRow}); ok || why != "Fix the red fields first: meta description, OG image" {
		t.Fatalf("enabled=%v why=%q", ok, why)
	}
	if ok, _ := pubButton(nil); ok {
		t.Error("no checklist must not enable publishing")
	}
	if ok, why := pubButton([]PubRow{greenRow}); !ok || why != "" {
		t.Errorf("all green: %v %q", ok, why)
	}
	_, r, d := pubFixture(t, []PubRow{greenRow, redRow, ogRow}, nil)
	html := renderPub(t, VM{Run: r, Token: "t", By: "Anna Reviewer", Base: "/admin"}, d)
	i := strings.Index(html, ">Publish draft</button>")
	if i < 0 {
		t.Fatal("no Publish draft button")
	}
	btn := html[strings.LastIndex(html[:i], "<button"):i]
	if !strings.Contains(btn, "disabled") || !strings.Contains(html, "Fix the red fields first: meta description, OG image") {
		t.Errorf("red preflight must render a disabled button with the reason: %s", btn)
	}
	if strings.Contains(html, "Publish now") || !strings.Contains(html, "Missing") {
		t.Error("no confirm step while red; the row says Missing")
	}
	_, r, d = pubFixture(t, []PubRow{greenRow}, nil)
	html = renderPub(t, VM{Run: r, Token: "t", By: "Anna Reviewer", Base: "/admin"}, d)
	i = strings.Index(html, ">Publish draft</button>")
	if strings.Contains(html[strings.LastIndex(html[:i], "<button"):i], "disabled") {
		t.Error("all green: the button is enabled")
	}
}

func TestConfirmStepNeedsAFreshGreenDryRun(t *testing.T) {
	diff := `{"changes":[{"field":"meta","before":{"description":null},"after":{"description":"d"}}],"digest":"abc"}`
	rec := &pubRecord{Status: "dry_run_ok", Digest: "abcdef123456789", Diff: diff, Basis: "own-experience", DryRunAt: "2026-12-04T10:05:00+00:00"}
	_, r, d := pubFixture(t, []PubRow{greenRow}, rec)
	html := renderPub(t, VM{Run: r, Token: "t", By: "Anna Reviewer", Base: "/admin"}, d)
	for _, want := range []string{"Publish now", "What publishing changes", "Type your name to confirm: Anna Reviewer", "Digest abcdef123456", "Live now", "After publishing"} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q", want)
		}
	}
	// the dry run is older than the last check: stale, so no confirm
	rec.DryRunAt = "2026-12-04T09:00:00+00:00"
	_, r, d = pubFixture(t, []PubRow{greenRow}, rec)
	if strings.Contains(renderPub(t, VM{Run: r, Token: "t", By: "A", Base: "/admin"}, d), "Publish now") {
		t.Error("a stale dry run must not offer Publish now")
	}
	// a red row appeared after the dry run
	rec.DryRunAt = "2026-12-04T10:05:00+00:00"
	_, r, d = pubFixture(t, []PubRow{greenRow, redRow}, rec)
	if strings.Contains(renderPub(t, VM{Run: r, Token: "t", By: "A", Base: "/admin"}, d), "Publish now") {
		t.Error("a red row must remove Publish now")
	}
}

func TestPublishedStateShowsWho(t *testing.T) {
	rec := &pubRecord{Status: "published", Published: true, PublishedBy: "Anna Reviewer", PublishAt: "2026-12-04T10:30:00+00:00", Digest: "abcdef123456789", Basis: "own-experience", LiveURL: "https://x.com/p"}
	_, r, d := pubFixture(t, []PubRow{greenRow}, rec)
	html := renderPub(t, VM{Run: r, Token: "t", Base: "/admin"}, d)
	if !strings.Contains(html, "Published by Anna Reviewer") || strings.Contains(html, "Publish now") || strings.Contains(html, ">Publish draft<") {
		t.Errorf("published block: %s", html)
	}
}

func TestPublishPanelHiddenUntilApplied(t *testing.T) {
	_, r, d := pubFixture(t, []PubRow{greenRow}, nil)
	d.Apply.Status = "payload_only"
	if strings.Contains(renderPub(t, VM{Run: r, Base: "/admin"}, d), "pub-title") {
		t.Error("a hand-off draft has no publish block")
	}
}

func TestParseDiff(t *testing.T) {
	ch, raw := parseDiff(`{"changes":[{"field":"title","before":"a","after":"b"}]}`)
	if len(ch) != 1 || ch[0].Before != "a" || raw != "" {
		t.Errorf("%v %q", ch, raw)
	}
	ch, raw = parseDiff("not json at all")
	if len(ch) != 0 || raw != "not json at all" {
		t.Errorf("%v %q", ch, raw)
	}
}

func TestGateAt(t *testing.T) {
	out := func(state, approve, pub string) string {
		return fmt.Sprintf("workflow_id=x\nstate=%s\n  measure   completed\n  approve   %s\n  apply     pending\n  publish_approve %s\n  publish   pending\n", state, approve, pub)
	}
	for in, want := range map[string]string{
		out("waiting_approval", "pending", "pending"):   "approve",
		out("waiting_approval", "completed", "pending"): "publish_approve",
		out("completed", "completed", "completed"):      "",
		out("running", "pending", "pending"):            "",
	} {
		if got := gateAt(in); got != want {
			t.Errorf("gateAt = %q want %q for %s", got, want, in)
		}
	}
}

// the actions: who clicks and what flow argv is built
type argvLog struct{ calls [][]string }

func pubActions(t *testing.T, s Store, run string, status string, onRun func(argv []string)) (*Actions, *argvLog) {
	l := &argvLog{}
	r := Runner{Repo: "/repo", RunsDir: s.Root, Exec: func(_ context.Context, argv []string, _ string, _ []string) (string, error) {
		l.calls = append(l.calls, argv)
		if onRun != nil {
			onRun(argv)
		}
		if len(argv) > 3 && argv[3] == "status" {
			return status, nil
		}
		return "ok", nil
	}}
	a := NewActions(s, r, "uv")
	a.Now = func() time.Time { return time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC) }
	return a, l
}

const parkedPublish = "state=waiting_approval\n  approve completed\n  publish_approve pending\n"

func TestPublishNowIsRefusedWithoutTheReviewersOwnName(t *testing.T) {
	rec := &pubRecord{Status: "dry_run_ok", Digest: "dig", Basis: "own-experience"}
	s, _, _ := pubFixture(t, []PubRow{greenRow}, rec)
	a, l := pubActions(t, s, "run-1", parkedPublish, nil)
	for name, args := range map[string][]string{
		"no session name": {"", "Anna Reviewer", "dig", "own-experience"},
		"typed nothing":   {"Anna Reviewer", "", "dig", "own-experience"},
		"typed another":   {"Anna Reviewer", "Bob", "dig", "own-experience"},
		"stale digest":    {"Anna Reviewer", "Anna Reviewer", "other", "own-experience"},
		"no basis":        {"Anna Reviewer", "Anna Reviewer", "dig", ""},
		"basis changed":   {"Anna Reviewer", "Anna Reviewer", "dig", "linked-job"},
		"flag-like name":  {"-x", "-x", "dig", "own-experience"},
	} {
		if err := a.PublishNow("run-1", "act-06", args[0], args[1], args[2], args[3], ""); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for _, c := range l.calls {
		if len(c) > 3 && c[3] == "approve" {
			t.Fatalf("the publish gate was approved after a refusal: %v", c)
		}
	}
}

func TestPublishNowApprovesTheGateWithTheNamedReviewer(t *testing.T) {
	rec := &pubRecord{Status: "dry_run_ok", Digest: "dig", Basis: "own-experience"}
	s, _, _ := pubFixture(t, []PubRow{greenRow}, rec)
	a, l := pubActions(t, s, "run-1", parkedPublish, nil)
	// flow reports no published record, so the call returns an error, but the argv is what matters
	_ = a.PublishNow("run-1", "act-06", "Anna Reviewer", "anna reviewer", "dig", "own-experience", " n ")
	var got []string
	for _, c := range l.calls {
		if len(c) > 3 && c[3] == "approve" {
			got = c
		}
	}
	want := "/repo/flow/bin/oxanswer-flow --root /repo approve oxflow-run-1 --gate publish --actions act-06 --by Anna Reviewer --digest dig --basis own-experience --note n"
	if strings.Join(got, " ") != want {
		t.Errorf("argv\n got %s\nwant %s", strings.Join(got, " "), want)
	}
}

func TestPublishDryRefusesRedAndOpensTheGate(t *testing.T) {
	rec := &pubRecord{Status: "dry_run_refused", Reason: "Fix the red fields first: meta description"}
	s, _, _ := pubFixture(t, []PubRow{redRow}, rec)
	a, l := pubActions(t, s, "run-1", parkedPublish, nil)
	err := a.PublishDry("run-1", "act-06", "Anna Reviewer", "own-experience", "")
	if err == nil || err.Error() != "Fix the red fields first: meta description" {
		t.Errorf("err %v", err)
	}
	if err := a.PublishDry("run-1", "act-06", "", "own-experience", ""); err == nil {
		t.Error("a dry run needs a named person")
	}
	if err := a.PublishDry("run-1", "act-06", "Anna", "trust-me", ""); err == nil {
		t.Error("an unknown basis is refused")
	}
	var dry bool
	for _, c := range l.calls {
		dry = dry || (len(c) > 3 && c[3] == "publish-dry")
	}
	if !dry {
		t.Error("the dry run goes through oxanswer-flow publish-dry")
	}
}

func TestApplyClosesAnOpenPublishGateOnTheRecord(t *testing.T) {
	s, _, _ := pubFixture(t, []PubRow{greenRow}, nil)
	// a second approved, not yet applied draft
	dir := filepath.Join(s.Root, "run-1")
	b, _ := os.ReadFile(filepath.Join(dir, "fixes.json"))
	var fx map[string]any
	_ = json.Unmarshal(b, &fx)
	fx["drafts"] = append(fx["drafts"].([]any), map[string]any{"action_id": "act-07", "title": "U", "kind": "extend", "status": "ready", "approval": map[string]any{"state": "approved", "by": "A"}})
	nb, _ := json.Marshal(fx)
	_ = os.WriteFile(filepath.Join(dir, "fixes.json"), nb, 0o644)
	statusCalls := 0
	a, l := pubActions(t, s, "run-1", "", nil)
	a.Runner.Exec = func(_ context.Context, argv []string, _ string, _ []string) (string, error) {
		l.calls = append(l.calls, argv)
		switch argv[3] {
		case "status":
			statusCalls++
			if statusCalls == 1 {
				return parkedPublish, nil
			}
			return "state=waiting_approval\n  approve pending\n  publish_approve pending\n", nil
		case "start":
			return "state=waiting_approval\n  approve pending\n", nil
		}
		return "ok", nil
	}
	_ = a.Apply("run-1", "act-07", "Anna Reviewer")
	var verbs []string
	for _, c := range l.calls {
		if len(c) > 3 {
			verbs = append(verbs, c[3])
		}
	}
	if got := strings.Join(verbs, ","); !strings.HasPrefix(got, "status,reject,start,approve") {
		t.Errorf("flow verbs %s", got)
	}
}

// TestCMSWritesStateMatchesTheSharedCases reads tests/fixtures/cms_writes_cases.json, the same file the Python test of
// oxanswer.fix.apply.cms_writes_allowed reads, so the two copies of the rule cannot drift apart.
func TestCMSWritesStateMatchesTheSharedCases(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "tests", "fixtures", "cms_writes_cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		URL      string `json:"url"`
		Env      string `json:"env"`
		Expected bool   `json:"expected"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("bad cases file: %v", err)
	}
	root := t.TempDir()
	SetAuditSource(root, root)
	_ = os.MkdirAll(filepath.Join(root, "run-1"), 0o755)
	for _, c := range cases {
		b, _ := json.Marshal(map[string]any{"base_url": c.URL})
		_ = os.WriteFile(filepath.Join(root, "run-1", "facts.json"), b, 0o644)
		t.Setenv("OXANSWER_CMS_WRITES", c.Env)
		if on, text := cmsWritesState("run-1"); on != c.Expected {
			t.Errorf("url=%q env=%q: panel says %v (%q), shared case says %v", c.URL, c.Env, on, text, c.Expected)
		}
	}
}
