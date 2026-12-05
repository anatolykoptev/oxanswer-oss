package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// scratchRun is a run whose three stage outputs exist, so every stage skips: $0, no subprocess.
func scratchRun(t *testing.T, runID string) string {
	t.Helper()
	root := t.TempDir()
	rd := filepath.Join(root, "runs", runID)
	if err := os.MkdirAll(rd, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range doneFile {
		if err := os.WriteFile(filepath.Join(rd, f), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// A finished round is reopened only on the record: who and why land in the audit chain, and a
// bare `start` (or an MCP start) is refused. Reverting the AuditLog call in startAndWait, or the
// validate() gate, turns this red.
func TestNewRoundIsAuditedAndNeedsByAndReason(t *testing.T) {
	const run = "r1"
	root := scratchRun(t, run)
	ctx := context.Background()
	e := open(root, run)
	w, err := e.startAndWait(ctx, run, 20*time.Second, nil)
	if err != nil || w.State != "waiting_approval" {
		t.Fatalf("round 1: %v %v", w, err)
	}
	if err := e.eng.HandleApproval(w.ID, false, "approve"); err != nil { // finish round 1 (cancelled)
		t.Fatal(err)
	}
	before, _ := VerifyAudit(auditPath(e.runDir))

	for _, bad := range []*roundOpen{nil, {By: "Ana"}, {Reason: "why"}, {By: "-x", Reason: "why"}, {By: "Ana", Reason: "  "}} {
		if _, err := e.startAndWait(ctx, run, time.Second, bad); err == nil {
			t.Fatalf("new round opened without by+reason: %+v", bad)
		}
	}
	if n := latestRound(root, run); n != 1 {
		t.Fatalf("a refused start created round %d", n+1)
	}

	w2, err := e.startAndWait(ctx, run, 20*time.Second, &roundOpen{By: "OxAnswer operator", Reason: "round 1 was a test"})
	if err != nil || w2.ID != "oxflow-r1-r2" || w2.State != "waiting_approval" {
		t.Fatalf("round 2: %v %v", w2, err)
	}
	b, _ := os.ReadFile(auditPath(e.runDir))
	var rec string
	for _, ln := range strings.Split(string(b), "\n") {
		if strings.Contains(ln, roundTool) {
			rec = ln
		}
	}
	for _, want := range []string{"OxAnswer operator", "round 1 was a test", "oxflow-r1-r2", "superseding oxflow-r1"} {
		if !strings.Contains(rec, want) {
			t.Errorf("round record lacks %q: %s", want, rec)
		}
	}
	after, err := VerifyAudit(auditPath(e.runDir))
	if err != nil || after <= before {
		t.Fatalf("audit chain: %d -> %d, %v", before, after, err)
	}
}

func TestCacheOnlyEnvClosesPaidProviders(t *testing.T) {
	got := strings.Join(cacheOnlyEnv([]string{
		"PATH=/bin", "OXANSWER_PROVIDER=anthropic", "OXANSWER_PROVIDER_PARSE=anthropic",
		"DATAFORSEO_LOGIN=x", "ANTHROPIC_API_KEY=k", "OXANSWER_CACHE_ONLY=0"}), "\n")
	for _, bad := range []string{"anthropic", "DATAFORSEO", "ANTHROPIC_API_KEY", "CACHE_ONLY=0"} {
		if strings.Contains(got, bad) {
			t.Errorf("env keeps %q:\n%s", bad, got)
		}
	}
	for _, want := range []string{"PATH=/bin", "OXANSWER_CACHE_ONLY=1", "OXANSWER_PROVIDER=local"} {
		if !strings.Contains(got, want) {
			t.Errorf("env lacks %q", want)
		}
	}
}

func TestMCPStartRefusesUncachedMeasurement(t *testing.T) {
	const run = "r2"
	root := scratchRun(t, run)
	rd := filepath.Join(root, "runs", run)
	os.Remove(filepath.Join(rd, doneFile["measure"])) // measure would run
	for _, c := range []struct {
		out, name string
		fail      bool
	}{
		{"12 calls, 3 uncached, ~$0.10 estimated", "uncached", false},
		{"0 calls, 0 uncached", "empty", false},
		{"garbage", "unreadable", false},
		{"12 calls, 0 uncached", "boom", true},
	} {
		sr := NewStageRunner(root)
		sr.Exec = func(_ context.Context, _ string, argv []string) (string, error) {
			if argv[len(argv)-1] != "--dry-run" {
				t.Errorf("coverage probe may only dry-run: %v", argv)
			}
			if c.fail {
				return c.out, os.ErrInvalid
			}
			return c.out, nil
		}
		if err := cacheCoverage(context.Background(), sr, run); err == nil {
			t.Errorf("%s: start was not refused", c.name)
		}
	}
	sr := NewStageRunner(root)
	sr.Exec = func(context.Context, string, []string) (string, error) { return "12 calls, 0 uncached", nil }
	if err := cacheCoverage(context.Background(), sr, run); err != nil {
		t.Errorf("fully cached run refused: %v", err)
	}
	os.WriteFile(filepath.Join(rd, doneFile["measure"]), []byte("{}"), 0o644)
	sr.Exec = func(context.Context, string, []string) (string, error) {
		t.Fatal("probe ran although measure is done")
		return "", nil
	}
	if err := cacheCoverage(context.Background(), sr, run); err != nil {
		t.Errorf("measured run refused: %v", err)
	}
}

// The MCP tool opens runs through openCacheOnly: a run that would measure with nothing cached
// is refused before any stage runs (here no brief exists, so the probe cannot even count calls).
func TestOpenCacheOnlyRefusesUnmeasuredRun(t *testing.T) {
	root := scratchRun(t, "r3")
	os.Remove(filepath.Join(root, "runs", "r3", doneFile["measure"]))
	if _, err := openCacheOnly(context.Background(), root, "r3"); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("want refusal, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "runs", "r3", "flow", "store")); err == nil {
		t.Error("a refused start touched the flow store")
	}
}
