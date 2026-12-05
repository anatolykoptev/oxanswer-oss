package main

import (
	"strings"
	"testing"
)

func TestEventToolProviderFields(t *testing.T) {
	cases := []struct {
		e    Event
		want string
	}{
		{Event{Provider: "local", Model: "qwen4"}, "qwen4, local, free"},
		{Event{Provider: "local"}, "local, free"},
		{Event{Provider: "openai", Model: "gpt-x"}, "gpt-x (openai)"},
		{Event{Stage: "measure", Step: "call chatgpt O01 run1", Reason: "model gpt-5.4-mini-2026-03-17; target_named=False"}, ""},
		{Event{Stage: "fix", Step: "writer"}, ""},
	}
	for _, c := range cases {
		if got := eventTool(c.e); got != c.want {
			t.Errorf("eventTool(%+v) = %q, want %q", c.e, got, c.want)
		}
	}
}

func TestRosterDedupesRerunsAndFiltersRole(t *testing.T) {
	r := &Run{Trace: []Event{
		{TS: "2026-12-04T20:00:00+00:00", Stage: "measure", Step: "call chatgpt O01 run1", Decision: "paid call"},
		{TS: "2026-12-04T20:00:01+00:00", Stage: "measure", Step: "call chatgpt O01 run1", Decision: "cache hit"},
		{TS: "2026-12-04T20:00:02+00:00", Stage: "fix", Step: "approval", Decision: "approved", Reason: "act-01 approved by Anna"},
	}}
	rows := roster(r)
	if len(rows) != 2 || rows[0].Key != "measurer" || rows[1].Key != "human" {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[0].Did != "1 answer from 1 assistant, 1 reused from cache" {
		t.Errorf("measurer did = %q", rows[0].Did)
	}
	if n := len(timelineView(r, "human").Human); n != 1 {
		t.Errorf("human filter kept %d items, want 1", n)
	}
}

func TestHumanRowCountsResetAsUndo(t *testing.T) {
	r := &Run{Trace: []Event{
		{TS: "2026-12-04T21:08:00+00:00", Stage: "fix", Step: "approval", Decision: "approved", Reason: "act-07 approved by tester"},
		{TS: "2026-12-04T21:08:01+00:00", Stage: "flow", Step: "approve", Decision: "approved", Reason: "by tester actions=[\"act-07\"]"},
		{TS: "2026-12-04T22:20:00+00:00", Stage: "fix", Step: "approval", Decision: "reset", Reason: "act-07 approval at 21:08 was an automated test run, not a person"},
	}}
	rows := roster(r)
	if len(rows) != 1 || rows[0].Did != "0 decisions; 1 automated test approval reset" {
		t.Fatalf("rows = %+v", rows)
	}
	h := timelineView(r, "human").Human
	if len(h) != 2 || !strings.HasPrefix(h[1].Body, "Approval reset") { // the flow's repeat line is dropped, the reset sits under the approval
		t.Errorf("human timeline = %+v", h)
	}
}

func TestStepKind_EmptyStepDoesNotPanic(t *testing.T) {
	for in, want := range map[string]string{"": "", "  ": "", "call chatgpt q1": "call", "gap:O05": "gap", "llm:writer": "llm"} {
		if got := StepKind(in); got != want {
			t.Errorf("StepKind(%q) = %q, want %q", in, got, want)
		}
	}
	if k := groupKey(Event{Stage: "fix"}); k != "" { // an event with no step must not panic
		t.Errorf("groupKey(empty step) = %q", k)
	}
}
