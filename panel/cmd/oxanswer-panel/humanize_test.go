package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

func renderToString(t *testing.T, c templ.Component) string {
	t.Helper()
	var b bytes.Buffer
	if err := c.Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func hev(ts, step, decision, reason string) Event {
	return Event{TS: ts, Stage: "fix", Step: step, Decision: decision, Reason: reason, Role: "humanizer", Provider: "local", Model: "local-llm"}
}

// The draft header's humanizer line: counts, rejected rewrites, and a step that did not run says so.
// Falsification: make humanizerLine return "" for status "skipped" -> RED (a missing rules directory would read as a clean page).
func TestHumanizerLine(t *testing.T) {
	for _, c := range []struct {
		h    *Humanize
		want string
	}{
		{nil, ""},
		{&Humanize{Status: "done", Before: 14, After: 3, RejectedRewrites: 2}, "Humanizer: 14 → 3 AI tells, 2 rewrites rejected (would have changed a fact)"},
		{&Humanize{Status: "done", Before: 5, After: 1, RejectedRewrites: 1}, "Humanizer: 5 → 1 AI tells, 1 rewrite rejected (would have changed a fact)"},
		{&Humanize{Status: "done", Before: 4, After: 0}, "Humanizer: 4 → 0 AI tells"},
		{&Humanize{Status: "clean"}, "Humanizer: no AI tells found"},
		{&Humanize{Status: "skipped", Reason: "humanizer rules not found; drafts left as written"}, "Humanizer: did not run. Humanizer rules not found; drafts left as written."},
	} {
		if got := humanizerLine(Draft{Humanize: c.h}); got != c.want {
			t.Errorf("%+v -> %q, want %q", c.h, got, c.want)
		}
	}
	html := renderToString(t, DraftView(Draft{Title: "T", Status: "ready", Humanize: &Humanize{Status: "done", Before: 14, After: 3, RejectedRewrites: 2}}, "text"))
	if !strings.Contains(html, "Humanizer: 14 → 3 AI tells, 2 rewrites rejected (would have changed a fact)") {
		t.Errorf("draft view lacks the humanizer line")
	}
}

// Humanize events are classified, never "unclassified" and never ok when a rewrite was rejected.
func TestHumanizeDecisionsAreClassified(t *testing.T) {
	for _, c := range []struct {
		dec  string
		want decisionClass
	}{{"rewrote", clsOK}, {"rejected", clsFailed}, {"kept", clsSkipped}, {"skipped", clsSkipped}, {"failed", clsFailed}, {"done", clsInfo}} {
		if got, _ := classify(rev("fix", "humanize:act-01", c.dec, "act-01: x")); got != c.want {
			t.Errorf("%s: %s, want %s", c.dec, got, c.want)
		}
	}
}

// The Agents page: a Humanizer row with its model, and one folded drafting line that names the pass.
func TestAgentsPageShowsTheHumanizer(t *testing.T) {
	r := &Run{ID: "r"}
	r.Fixes.Drafts = []Draft{{ActionID: "act-01", Humanize: &Humanize{Status: "done", Before: 9, After: 2, RejectedRewrites: 1}},
		{ActionID: "act-02", Humanize: &Humanize{Status: "done", Before: 5, After: 1, RejectedRewrites: 1}}}
	r.Trace = []Event{
		{TS: "2026-12-04T20:00:00+00:00", Stage: "fix", Step: "writer", Decision: "drafted", Reason: "act-01: 300 words"},
		hev("2026-12-04T20:00:05+00:00", "humanize:act-01", "rewrote", "act-01: paragraph 1: 3 -> 1 AI tells, facts identical"),
		hev("2026-12-04T20:00:06+00:00", "humanize:act-01", "done", "act-01: 9 -> 2 AI tells, 1 rewrites, 1 rejected (would have changed a fact)"),
		{TS: "2026-12-04T20:00:07+00:00", Stage: "fix", Step: "factcheck", Decision: "round0", Reason: "act-01: 12 claims, 0 unverified"},
		hev("2026-12-04T20:00:08+00:00", "humanize:act-02", "done", "act-02: 5 -> 1 AI tells, 1 rewrites, 1 rejected (would have changed a fact)"),
		{TS: "2026-12-04T20:00:09+00:00", Stage: "fix", Step: "gate", Decision: "ready", Reason: "act-01: 12 claims, 0 unverified"},
	}
	var row *AgentRow
	for _, a := range roster(r) {
		if a.Key == "humanizer" {
			a := a
			row = &a
		}
	}
	if row == nil || row.Label != "Humanizer" || row.Tool != "local-llm, local, free" || !strings.Contains(row.Did, "2 drafts: 14 → 3 AI tells, 2 rewrites rejected") {
		t.Fatalf("row %+v", row)
	}
	items := timelineItems(r, "", 20)
	if len(items) != 1 || !strings.Contains(items[0].Body, "humanized them (14 → 3 AI tells)") {
		t.Errorf("the writer, humanize, fact-check and gate events must fold into one line: %d items, %+v", len(items), items)
	}
	if got := eventStepID(r.Trace[1], mustSteps(t)); got != "fix" {
		t.Errorf("a humanize event belongs to the fix node, got %q", got)
	}
}

func mustSteps(t *testing.T) []tplStep {
	steps, err := loadTemplate(repoRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	return steps
}
