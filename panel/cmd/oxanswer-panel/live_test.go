package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func liveRun() *Run {
	r := &Run{}
	r.Brief.Business.Name = "OxDrum"
	r.Brief.Queries = []BriefQuery{{ID: "O01", Text: "Who produces corporate events in the Bay Area?"}}
	r.Brief.Engines = []string{"chatgpt", "claude"}
	r.Diag.Actions = []Action{{ID: "act-02", Title: "Extend /events/corporate"}}
	return r
}

func TestLiveSentenceNarratesInPlainWords(t *testing.T) {
	r := liveRun()
	cases := []struct {
		e    Event
		want string
	}{
		{Event{Stage: "measure", Step: "call chatgpt O01 run1", Decision: "cache hit"}, "Asking ChatGPT: Who produces corporate events in the Bay Area?"},
		{Event{Stage: "diagnose", Step: "source:partyslate.com", Decision: "directory worth_it=high"}, "Reading partyslate.com…"},
		{Event{Stage: "fix", Step: "writer", Decision: "drafted", Reason: "act-02: 431 words"}, `Writing a draft: "Extend /events/corporate"`},
		{Event{Stage: "fix", Step: "gate", Decision: "ready", Reason: "act-02: 31 claims"}, `"Extend /events/corporate" passed the check and is ready for approval.`},
		{Event{Stage: "flow", Step: "workflow", Decision: "waiting_approval"}, "Waiting for your approval."},
		{Event{Stage: "measure", Step: "llm:parse", Decision: "local:local-llm"}, ""},
	}
	for _, c := range cases {
		if got := liveSentence(r, c.e); got != c.want {
			t.Errorf("liveSentence(%s %s) = %q, want %q", c.e.Stage, c.e.Step, got, c.want)
		}
	}
	for _, e := range []Event{{Stage: "diagnose", Step: "gap:O01", Decision: "coverage=PARTIAL job='x'"}, {Stage: "fix", Step: "factcheck", Reason: "act-02: round0"}} {
		if s := liveSentence(r, e); strings.Contains(s, "_") || strings.Contains(s, "{") {
			t.Errorf("raw text leaked: %q", s)
		}
	}
}

func TestLiveLinesAfterSendsOnlyNewAndCaps(t *testing.T) {
	r := liveRun()
	for i := 0; i < 6; i++ {
		r.Trace = append(r.Trace, Event{Stage: "diagnose", Step: "source:a.com"})
	}
	lines, n := liveLinesAfter(r, 0)
	if len(lines) != liveMaxLines || n != 6 {
		t.Fatalf("got %d lines, cursor %d", len(lines), n)
	}
	if lines, n = liveLinesAfter(r, 6); len(lines) != 0 || n != 6 {
		t.Fatalf("nothing new: got %d lines", len(lines))
	}
}

func TestLiveStageFollowsFlowEvents(t *testing.T) {
	r := liveRun()
	r.Trace = []Event{{Stage: "measure", Step: "call chatgpt O01 run1"}}
	if i, _, _ := liveStage(r); i != 0 {
		t.Errorf("measuring: stage %d", i)
	}
	r.Trace = append(r.Trace, Event{Stage: "flow", Step: "measure", Decision: "ok"}, Event{Stage: "diagnose", Step: "plan"})
	if i, _, _ := liveStage(r); i != 1 {
		t.Errorf("diagnosing: stage %d", i)
	}
	r.Trace = append(r.Trace, Event{Stage: "flow", Step: "fix", Decision: "ok"}, Event{Stage: "flow", Step: "workflow", Decision: "waiting_approval"})
	if i, f, w := liveStage(r); i != 3 || f || !w {
		t.Errorf("at the gate: %d %v %v", i, f, w)
	}
	r.Trace = append(r.Trace, Event{Stage: "flow", Step: "diagnose", Decision: "failed"})
	if _, f, _ := liveStage(r); !f {
		t.Error("a failed flow step must read as stopped")
	}
}

func TestFlashOnlyAfterAChange(t *testing.T) {
	if flashClass("r1", "k", "1 of 5") != "" {
		t.Error("first sight must not flash")
	}
	if flashClass("r1", "k", "2 of 5") != "live-flash" {
		t.Error("a changed value must flash")
	}
	flashes.Lock()
	e := flashes.m["r1/k"]
	e.at = time.Now().Add(-2 * time.Second)
	flashes.m["r1/k"] = e
	flashes.Unlock()
	if flashClass("r1", "k", "2 of 5") != "" {
		t.Error("the flash must end")
	}
}

func TestLiveEnvStripsPaidCredentialsAndForcesLocal(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "secret")
	t.Setenv("OXANSWER_PROVIDER", "anthropic")
	t.Setenv("DATAFORSEO_LOGIN", "x")
	env := strings.Join(liveEnv("/r", "/r/runs"), "\n")
	for _, bad := range []string{"ANTHROPIC_API_KEY", "DATAFORSEO_LOGIN", "OXANSWER_PROVIDER=anthropic"} {
		if strings.Contains(env, bad) {
			t.Errorf("live env still has %s", bad)
		}
	}
	for _, want := range []string{"OXANSWER_PROVIDER=local", "OXANSWER_CACHE_ONLY=1", "OXANSWER_DAILY_CAP=0"} {
		if !strings.Contains(env, want) {
			t.Errorf("live env lacks %s", want)
		}
	}
}

func TestLiveEnvKeepsTheOxBrowserSettings(t *testing.T) {
	t.Setenv("OXANSWER_WOWA_URL", "https://browser.example/mcp")
	t.Setenv("OXANSWER_WOWA_AUTH_HELPER", "/opt/helper")
	env := strings.Join(liveEnv("/r", "/r/runs"), "\n")
	for _, want := range []string{"OXANSWER_WOWA_URL=https://browser.example/mcp", "OXANSWER_WOWA_AUTH_HELPER=/opt/helper"} {
		if !strings.Contains(env, want) {
			t.Errorf("live env lacks %s", want)
		}
	}
}

func TestErrTail_KeepsOnlyTheExceptionLine(t *testing.T) {
	tb := "exit status 1: Traceback (most recent call last):\n  File \"x.py\", line 1, in f\n    boom()\nValueError: no JSON in model output"
	if got := errTail(tb); got != "ValueError: no JSON in model output" {
		t.Errorf("errTail = %q", got)
	}
	if got := errTail(strings.Repeat("word ", 80)); len(got) > 165 {
		t.Errorf("long error not clamped: %d", len(got))
	}
}

func TestRunButtonHiddenWhenLiveRunsOff(t *testing.T) {
	render := func() string {
		var buf strings.Builder
		vm := VM{Run: &Run{}, Role: "approver", Base: "/admin"}
		if err := RunButton(vm).Render(context.Background(), &buf); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	t.Setenv("OXANSWER_LIVE_RUNS", "")
	if out := render(); !strings.Contains(out, "Run check now") {
		t.Fatalf("button missing by default: %s", out)
	}
	t.Setenv("OXANSWER_LIVE_RUNS", "off")
	out := render()
	if strings.Contains(out, "Run check now") || strings.Contains(out, "/do/run") {
		t.Fatalf("button offered with live runs off: %s", out)
	}
	if !strings.Contains(out, "Live runs happen on the operator&#39;s workstation, where the local model runs") &&
		!strings.Contains(out, "Live runs happen on the operator's workstation, where the local model runs") {
		t.Fatalf("reason missing: %s", out)
	}
}

func TestStartLiveRefusedWhenLiveRunsOff(t *testing.T) {
	t.Setenv("OXANSWER_LIVE_RUNS", "off")
	s := &server{}
	if _, err := s.startLive("whatever"); err == nil || !strings.Contains(err.Error(), "operator's workstation") {
		t.Fatalf("startLive must refuse with the reason, got %v", err)
	}
}
