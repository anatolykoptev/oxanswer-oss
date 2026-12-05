package main

import (
	"time"

	"bytes"
	"context"
	"encoding/json"
	"github.com/anatolykoptev/go-panel/auth"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func rev(stage, step, decision, reason string) Event {
	return Event{TS: "2026-12-04T20:00:00+00:00", Stage: stage, Step: step, Decision: decision, Reason: reason}
}

// Every decision shape seen in the real traces maps to the class the table states.
func TestClassifyDecisions(t *testing.T) {
	cases := []struct {
		e    Event
		want decisionClass
	}{
		{rev("measure", "call chatgpt O02 run1", "paid call", "model gpt-5.4-mini"), clsOK},
		{rev("measure", "call chatgpt O02 run1", "cache hit", ""), clsInfo},
		{rev("measure", "call claude G08 run2", "skip", "error AttributeError: 'ThinkingBlock' object has no attribute 'text'"), clsFailed},
		{rev("measure", "call claude G08 run2", "skip", "budget cap"), clsSkipped},
		{rev("diagnose", "fetch", "ok https://a.example/x", "served by wowa:fetch"), clsOK},
		{rev("diagnose", "fetch", "FAILED https://a.example/x", "HTTP 403"), clsFailed},
		{rev("diagnose", "gap:A01", "coverage=PARTIAL job='x'", "why"), clsOK},
		{rev("diagnose", "provenance:A09", "1 quote(s) rejected", "not found verbatim"), clsFailed},
		{rev("diagnose", "sources", "failed", "RuntimeError"), clsFailed},
		{rev("diagnose", "fetch_evidence", "25/42 cited/competitor pages fetched", ""), clsInfo},
		{rev("fix", "factcheck", "round0", "act-02: 33 claims, 3 unverified"), clsOK},
		{rev("fix", "factcheck", "round2", "act-02: 4 still unverified after rewrite"), clsOK},
		{rev("fix", "factcheck", "drop", "act-02: removed 3 sentence(s)"), clsFailed},
		{rev("fix", "gate", "needs_facts", "act-01"), clsHuman},
		{rev("fix", "gate", "blocked", "act-01"), clsFailed},
		{rev("fix", "apply", "patch_failed", "anchor not found"), clsFailed},
		{rev("fix", "apply", "payload_only", ""), clsSkipped},
		{rev("flow", "workflow", "waiting_approval", ""), clsHuman},
		{rev("flow", "workflow", "round opened", "r2 supersedes r1"), clsHuman},
		{rev("flow", "diagnose", "skipped", "skipped: diagnosis.json exists"), clsSkipped},
		{rev("flow", "apply", "failed", "exit status 2"), clsFailed},
		{rev("orchestrator", "stage_failed", "stop before diagnose", "budget"), clsFailed},
		{rev("orchestrator", "stage_done", "fix done", ""), clsOK},
		{rev("orchestrator", "stage_stale", "rerun fix", ""), clsInfo},
	}
	for _, c := range cases {
		if got, _ := classify(c.e); got != c.want {
			t.Errorf("%s/%s %q: class %s, want %s", c.e.Stage, c.e.Step, c.e.Decision, got, c.want)
		}
	}
}

// A decision the table does not know is unclassified, never ok: an unknown value in a known step,
// a known value in the wrong stage, and a known value of another step kind.
// Falsification: make classify's no-match default clsOK -> RED.
func TestUnknownDecisionIsUnclassified(t *testing.T) {
	for _, e := range []Event{
		rev("diagnose", "fetch", "exploded https://a.example/x", ""),
		rev("measure", "call chatgpt O02 run1", "retrying", ""),
		rev("fix", "factcheck", "paid call", ""),
		rev("brand-new-stage", "step", "ok", ""),
		rev("", "", "", ""),
		rev("fix", "gate", "ready but not really", ""),
	} {
		if got, ri := classify(e); got != clsUnclassified || ri != -1 {
			t.Errorf("%s/%s %q: class %s rule %d, want unclassified", e.Stage, e.Step, e.Decision, got, ri)
		}
	}
}

// The inventory lists every rule with its plain step kind.
func TestInventoryNamesEveryRule(t *testing.T) {
	rep := buildReliability(nil, 0, t.TempDir(), t.TempDir(), nil)
	if len(rep.Inventory) != len(decisionRules) || rep.Inventory[0].Kind != "start" || strings.ContainsAny(rep.Inventory[0].Kind, "(?:^$") {
		t.Errorf("inventory %+v", rep.Inventory[0])
	}
}

func TestStepKind(t *testing.T) {
	for in, want := range map[string]string{"gap:A01": "gap", "call chatgpt O01 run1": "call", "source:yelp.com": "source", "workflow": "workflow", "": ""} {
		if got := StepKind(in); got != want {
			t.Errorf("StepKind(%q) = %q, want %q", in, got, want)
		}
	}
}

// The cause list is ordered: the first rule that matches wins, and a failure no rule matches is other.
func TestCauseRules(t *testing.T) {
	cases := []struct {
		e    Event
		want string
	}{
		{rev("diagnose", "fetch", "FAILED https://a.example/x", "fetchers tried: ['httpx']; served by -; HTTP 403"), "Page fetch blocked"},
		{rev("diagnose", "fetch", "FAILED https://a.example/x", "served by -; disallowed by robots.txt"), "Page fetch blocked"},
		{rev("diagnose", "fetch", "FAILED https://a.example/x", "served by -; HTTP 404"), "Page unavailable"},
		{rev("diagnose", "provenance:A09", "1 quote(s) rejected", "not found verbatim in the fetched page text"), "Quote not found on the page"},
		{rev("fix", "apply", "patch_failed", "act-07: organizationLd has changed; patch anchor not found"), "Patch anchor not found"},
		{rev("flow", "apply", "failed", "exit status 2: usage: oxanswer fix [-h]\nerror: unrecognized arguments: run act-05"), "CLI usage error"},
		{rev("fix", "apply", "credential_missing", "no token"), "Credential missing"},
		{rev("flow", "apply", "failed", "request timed out after 30 s"), "Timeout"},
		{rev("orchestrator", "stage_failed", "diagnose failed", "exit 1: RuntimeError: plan: output cut at max_tokens=12000"), "Model output invalid"},
		{rev("measure", "call claude G08 run2", "skip", "error AttributeError: 'ThinkingBlock' object has no attribute 'text'"), "Model output invalid"},
		{rev("fix", "factcheck", "drop", "act-02: removed 3 sentence(s) that stayed unverified; 0 unverified remain"), "Claim not supported by the facts, removed"},
		// the word "blocked" in a gate decision is not a blocked page
		{rev("fix", "gate", "blocked", "act-01: claims still unverified after repair"), "Claim not supported by the facts, removed"},
		{rev("orchestrator", "stage_failed", "stop before diagnose", "budget $6.00 reached (spent $9.74)"), "Budget cap reached"},
		{rev("orchestrator", "stage_failed", "fix failed", "exit 1: RuntimeError: generator raised StopIteration"), "Exception in agent code"},
		{rev("flow", "workflow", "failed", "after approval"), "Stopped by an earlier failure"},
		{rev("fix", "apply", "failed", "something nobody wrote a rule for"), causeOther},
	}
	for _, c := range cases {
		if got := causeOf(c.e); got != c.want {
			t.Errorf("%s %q / %q: cause %q, want %q", c.e.Step, c.e.Decision, c.e.Reason, got, c.want)
		}
	}
}

func TestFmtPct(t *testing.T) {
	for in, want := range map[float64]string{431.0 / 433: "99.5%", 0: "0%", 1: "100%", 0.9996: "99.9%", 0.8: "80%", 0.075: "7.5%", 0.9458: "94.6%", 1e-12: "0%"} {
		if got := fmtPct(in); got != want {
			t.Errorf("fmtPct(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestWilson(t *testing.T) {
	near := func(a, b float64) bool { return math.Abs(a-b) < 0.001 }
	// reference values of the 95% Wilson score interval
	for _, c := range []struct {
		k, n   int
		lo, hi float64
	}{{5, 10, 0.2366, 0.7634}, {10, 10, 0.7225, 1}, {0, 10, 0, 0.2775}, {0, 0, 0, 1}, {67, 67, 0.9458, 1}, {7, 40, 0.0869, 0.3194}} {
		lo, hi := wilsonCI(c.k, c.n)
		if !near(lo, c.lo) || !near(hi, c.hi) {
			t.Errorf("wilson(%d,%d) = %.4f..%.4f, want %.4f..%.4f", c.k, c.n, lo, hi, c.lo, c.hi)
		}
	}
	if q := quantile([]float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, 0.9); q != 9 {
		t.Errorf("p90 of 1..10 = %v, want 9", q)
	}
	if q := quantile([]float64{1, 2, 3}, 0.5); q != 2 {
		t.Errorf("median of 1..3 = %v, want 2", q)
	}
}

// acmeCos is the company list of the fixture run, as the page gets it from the signed-in operator.
var acmeCos = []Company{{Name: "Acme Co", Domain: "acme.example", RunID: "run-1"}}

// fixtureRuns writes a runs dir with one run whose trace holds the given events.
func fixtureRuns(t *testing.T, events []Event, fixes string) (runs string) {
	t.Helper()
	runs = filepath.Join(t.TempDir(), "runs")
	dir := filepath.Join(runs, "run-1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "brief.json"), []byte(`{"business":{"name":"Acme Co","domain":"acme.example"}}`), 0o644)
	var sb strings.Builder
	for _, e := range events {
		b, _ := json.Marshal(e)
		sb.Write(b)
		sb.WriteByte('\n')
	}
	_ = os.WriteFile(filepath.Join(dir, "trace.jsonl"), []byte(sb.String()), 0o644)
	if fixes != "" {
		_ = os.WriteFile(filepath.Join(dir, "fixes.json"), []byte(fixes), 0o644)
	}
	// a fixture run is not counted
	fx := filepath.Join(runs, "fixture-x")
	_ = os.MkdirAll(fx, 0o755)
	_ = os.WriteFile(filepath.Join(fx, "brief.json"), []byte(`{"business":{"name":"F","domain":"f.example"}}`), 0o644)
	_ = os.WriteFile(filepath.Join(fx, "trace.jsonl"), []byte(`{"stage":"measure","step":"call a b c","decision":"paid call"}`+"\n"), 0o644)
	return runs
}

func TestRetriesAndBuckets(t *testing.T) {
	u1, u2 := "https://a.example/1", "https://a.example/2"
	events := []Event{
		{Stage: "diagnose", Step: "fetch", Decision: "FAILED " + u1, Reason: "HTTP 403", DurationMS: 10, CostUSD: 0},
		{Stage: "diagnose", Step: "fetch", Decision: "ok " + u2, Reason: "served by httpx"},
		{Stage: "diagnose", Step: "fetch", Decision: "ok " + u1, Reason: "served by wowa:fetch"}, // retry of u1 after its failure
		{Stage: "diagnose", Step: "fetch", Decision: "ok " + u1, Reason: "again"},                // the failure was cleared by the ok
		{Stage: "fix", Step: "factcheck", Decision: "round0", Reason: "act-01: 3 claims, 1 unverified", CostUSD: 0.10},
		{Stage: "fix", Step: "factcheck", Decision: "round1", Reason: "act-01: 1 still unverified", CostUSD: 0.10}, // a rewrite round
		{Stage: "fix", Step: "factcheck", Decision: "drop", Reason: "act-01: removed 1 sentence(s) that stayed unverified", CostUSD: 0.10},
		{Stage: "orchestrator", Step: "stage_failed", Decision: "diagnose failed", Reason: "exit 1: RuntimeError: plan: output cut at max_tokens=12000"},
		{Stage: "orchestrator", Step: "stage_done", Decision: "diagnose done", Reason: "wrote diagnosis.json"},                              // retry of the stage
		{Stage: "diagnose", Step: "provenance:A01", Decision: "1 quote(s) rejected", Reason: "not found verbatim in the fetched page text"}, // no pass is ever logged for a quote check
		{Stage: "flow", Step: "workflow", Decision: "waiting_approval"},
		{Stage: "flow", Step: "workflow", Decision: "mystery"},
		{Stage: "fix", Step: "factcheck", Decision: "drop", Reason: "act-02: removed 2 sentence(s) that stayed unverified"},
		{Stage: "fix", Step: "factcheck", Decision: "drop", Reason: "act-03: removed 1 sentence(s) that stayed unverified"},
	}
	runs := fixtureRuns(t, events, "")
	evs, n := loadEvents(runs, acmeCos)
	if n != 1 || len(evs) != len(events) {
		t.Fatalf("runs %d events %d, want 1 run (fixtures excluded) and %d events", n, len(evs), len(events))
	}
	rep := buildReliability(evs, n, runs, t.TempDir(), acmeCos)
	if rep.Attempts != 11 || rep.Failed != 5 || rep.FirstTry != 3 || rep.RetriedOK != 3 || rep.Unpaired != 1 || rep.FailedAll() != 6 {
		t.Errorf("attempts %d failed %d first try %d retried ok %d, want 11, 5, 3, 3 and one unpaired failure", rep.Attempts, rep.Failed, rep.FirstTry, rep.RetriedOK)
	}
	if rep.FirstTry+rep.RetriedOK+rep.Failed != rep.Attempts {
		t.Error("first try, retried and failed must add up to the attempts")
	}
	if rep.ByClass[clsHuman] != 1 || rep.ByClass[clsUnclassified] != 1 || rep.ByClass[clsOK]+rep.ByClass[clsFailed] != rep.Attempts+rep.Unpaired {
		t.Errorf("by class %v", rep.ByClass)
	}
	for _, r := range rep.Rows {
		if r.Stage == "diagnose" && r.Kind == "fetch" && (r.Attempts != 4 || r.OK != 3 || r.Failed != 1 || r.Retries != 1 || r.Timed != 1) {
			t.Errorf("fetch row %+v", r)
		}
		if r.Stage == "diagnose" && r.Kind == "provenance" && (!r.PassesNotLogged || r.RateText() != "passes not logged" || r.IntervalText() != "") {
			t.Errorf("provenance row %+v: no pass is logged, so it has no rate", r)
		}
		// stage_done and stage_failed are one step with two outcomes: one row, and the later outcome retries the earlier
		if r.Stage == "orchestrator" && r.Kind == "stage run" && (r.Attempts != 2 || r.OK != 1 || r.Failed != 1 || r.Retries != 1) {
			t.Errorf("stage run row %+v", r)
		}
		if r.Stage == "fix" && r.Kind == "factcheck" && (r.Attempts != 5 || r.Retries != 1 || math.Abs(r.CostPerSuccess-0.15) > 1e-9) {
			t.Errorf("factcheck row %+v", r) // cost of all attempts over the two successes
		}
	}
	if len(rep.Unclassified) != 1 || rep.Unclassified[0].Decision != "mystery" {
		t.Errorf("unclassified %+v", rep.Unclassified)
	}
	h := rep.Headline()
	for _, want := range []string{"Across 1 run:", "of 11 agent steps succeeded first try (95% CI", "needed a retry", "failed; most common failure: claim not supported by the facts, removed (3 of 6)"} {
		if !strings.Contains(h, want) {
			t.Errorf("headline %q lacks %q", h, want)
		}
	}
	// every failure carries a link to the Agents page of its run, filtered to the agent
	var linked bool
	for _, c := range rep.Causes {
		if c.Label == "Page fetch blocked" && strings.HasPrefix(c.Examples[0].Href, "/admin/tenant/acme/trace/?run=run-1&role=site") {
			linked = true
		}
	}
	if !linked {
		t.Errorf("causes %+v", rep.Causes)
	}
}

func writeEvalFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

const seedJSON = `{"generated_at":"2026-12-04T21:57:44+00:00","models":{"extractor":"local:x","verifier":"anthropic:y"},
 "overall":{"n_sentences":136,"n_planted_false":67,"n_true":69,"caught":67,"false_rejections":1,
  "by_difficulty":{"hard":{"planted":16,"caught":16,"true":10,"false_rejections":0}},
  "caught_by_layer":{"deterministic":36,"verifier":31},"missed_items":[],
  "false_rejection_items":[{"text":"Rated 5 of 5 from 9 reviews.","notes":["count not found"]}]},
 "businesses":{"acme":{"n_planted_false":39,"n_true":47,"caught":39,"false_rejections":1}},
 "by_category":{"wrong_price":{"caught":6,"total":6},"near_miss_scope":{"caught":2,"total":3}}}`

const holdJSON = `{"generated_at":"2026-12-04T22:14:00+00:00","models":{"extractor":"local:x","verifier":"anthropic:y"},
 "overall":{"n_sentences":80,"n_planted_false":40,"n_true":40,"caught":40,"false_rejections":7,
  "caught_by_layer":{"deterministic":15,"verifier":25},"missed_items":[],"false_rejection_items":[]},
 "businesses":{"acme":{"n_planted_false":20,"n_true":20,"caught":20,"false_rejections":6}}}`

func TestEvalAndProductionBlocks(t *testing.T) {
	fixes := `{"drafts":[
	 {"claims":[{"provenance":{"source_kind":"owner_docs","reread":"not_applicable"}},{"provenance":{"source_kind":"owner_docs","reread":"not_applicable"}},
	            {"provenance":{"source_kind":"live_page","reread":"quote_found"}},{"provenance":{"source_kind":"live_page","reread":"not_applicable"}},
	            {"provenance":{"source_kind":"live_page"}},{}],
	  "removed_claims":[{"text":"x"},{"text":"y"}]},
	 {"claims":[{"provenance":{"source_kind":"live_page","reread":"quote_found"}}],"removed_claims":[]}]}`
	runs := fixtureRuns(t, nil, fixes)
	evalDir := filepath.Join(t.TempDir(), "eval")
	writeEvalFile(t, evalDir, "factcheck_results.json", seedJSON)

	rep := buildReliability(nil, 1, runs, evalDir, acmeCos)
	if rep.Seed == nil || rep.Holdout != nil {
		t.Fatalf("seed %v holdout %v: the hold-out must be absent until its file exists", rep.Seed, rep.Holdout)
	}
	if rows := evalRows(rep.Seed, rep.Holdout); rows[2].Hold != "Not run yet" || !strings.HasPrefix(rows[2].Seed, "67 of 67, 95% interval 94.6% to 100%") {
		t.Errorf("rows %+v", rows[2])
	}
	if len(rep.Seed.WeakCategories) != 1 || rep.Seed.WeakCategories[0] != "near miss scope: caught 2 of 3" {
		t.Errorf("weak categories %v", rep.Seed.WeakCategories)
	}

	writeEvalFile(t, evalDir, "holdout_independent_results.json", holdJSON)
	rep = buildReliability(nil, 1, runs, evalDir, acmeCos)
	if rep.Holdout == nil || rep.Holdout.Overall.FalseRej != 7 {
		t.Fatalf("hold-out %+v", rep.Holdout)
	}
	rows := evalRows(rep.Seed, rep.Holdout)
	if !strings.HasPrefix(rows[3].Hold, "7 of 40, 95% interval 8.7% to 32%") || rows[4].Hold != "Not graded by difficulty" {
		t.Errorf("hold-out rows %+v %+v", rows[3], rows[4])
	}
	if rep.Seed.Written != "written by the builders" || rep.Holdout.Written != "written without seeing the checker's rules" {
		t.Error("the two sets must say who wrote them")
	}

	p := rep.ProdTotal
	if p.Checked != 9 || p.Removed != 2 || p.Kept != 7 || p.Reread != 2 || p.NotOwner != 2 || p.NotLive != 1 || p.NotOther != 2 || p.NotReread != 5 {
		t.Errorf("production %+v", p)
	}
	if got := p.notRereadText(); got != "2 owner-document and 1 live-page claims not re-read, out of 7 kept" {
		t.Errorf("text %q", got)
	}
}

// The page renders the headline, the unclassified decision, the not-re-read count and both eval sets.
func TestReliabilityPageRenders(t *testing.T) {
	events := []Event{
		{Stage: "measure", Step: "call a b c", Decision: "paid call", DurationMS: 8000, CostUSD: 0.02},
		{Stage: "measure", Step: "call a b d", Decision: "weird new decision"},
		{Stage: "diagnose", Step: "fetch", Decision: "FAILED https://a.example/1", Reason: "HTTP 403"},
	}
	fixes := `{"drafts":[{"claims":[{"provenance":{"source_kind":"owner_docs","reread":"not_applicable"}}],"removed_claims":[]}]}`
	runs := fixtureRuns(t, events, fixes)
	root := filepath.Dir(runs)
	writeEvalFile(t, filepath.Join(root, "eval"), "factcheck_results.json", seedJSON)
	writeEvalFile(t, filepath.Join(root, "eval"), "holdout_independent_results.json", holdJSON)
	SetAuditSource(root, runs)

	var buf bytes.Buffer
	if err := ReliabilityPage(VM{Companies: acmeCos}).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	html := buf.String()
	for _, want := range []string{"First try", "1 run", "95% CI", "How it is counted", "weird new decision", "Decisions the mapping table does not know", "1 owner-document and 0 live-page claims not re-read",
		"written by the builders", "written without seeing the checker&#39;s rules", "Page fetch blocked", "/admin/tenant/acme/trace/?run=run-1"} {
		if !strings.Contains(html, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	for _, bad := range []string{"badge-green", "text-transform:uppercase"} {
		if strings.Contains(html, bad) {
			t.Errorf("page carries %q", bad)
		}
	}
}

// An operator limited to one company gets only that company's runs in every number on the page:
// the headline, the stage table and the draft counts. An approver with every company sees all.
// Falsification: remove the allowedRun call in loadEvents or loadProduction -> RED.
func TestRunsAreScopedToTheOperatorsCompanies(t *testing.T) {
	root := t.TempDir()
	runs := filepath.Join(root, "runs")
	write := func(id, name, domain string, calls int, kept int) {
		dir := filepath.Join(runs, id)
		_ = os.MkdirAll(dir, 0o755)
		_ = os.WriteFile(filepath.Join(dir, "brief.json"), []byte(`{"business":{"name":"`+name+`","domain":"`+domain+`"}}`), 0o644)
		var sb strings.Builder
		for i := 0; i < calls; i++ {
			sb.WriteString(`{"stage":"measure","step":"call a b c","decision":"paid call"}` + "\n")
		}
		_ = os.WriteFile(filepath.Join(dir, "trace.jsonl"), []byte(sb.String()), 0o644)
		claims := strings.Repeat(`{"provenance":{"source_kind":"live_page","reread":"quote_found"}},`, kept)
		_ = os.WriteFile(filepath.Join(dir, "fixes.json"), []byte(`{"drafts":[{"claims":[`+strings.TrimSuffix(claims, ",")+`]}]}`), 0o644)
	}
	write("run-x", "Xco", "x.com", 3, 5)
	write("run-y", "Yco", "y.com", 1, 2)
	both := []Company{{Name: "Xco", Domain: "x.com", RunID: "run-x"}, {Name: "Yco", Domain: "y.com", RunID: "run-y"}}
	onlyY := both[1:]

	for _, c := range []struct {
		name         string
		cos          []Company
		runs, steps  int
		prodKept     int
		wantHeadline string
	}{
		{"every company", both, 2, 4, 7, "Across 2 runs:"},
		{"one company", onlyY, 1, 1, 2, "Across 1 run:"},
		{"no company", nil, 0, 0, 0, "Across 0 runs:"},
	} {
		evs, n := loadEvents(runs, c.cos)
		rep := buildReliability(evs, n, runs, t.TempDir(), c.cos)
		if rep.Runs != c.runs || rep.Attempts != c.steps || rep.ProdTotal.Kept != c.prodKept || !strings.HasPrefix(rep.Headline(), c.wantHeadline) {
			t.Errorf("%s: runs %d steps %d kept %d headline %q", c.name, rep.Runs, rep.Attempts, rep.ProdTotal.Kept, rep.Headline())
		}
		for _, e := range evs {
			if len(c.cos) == 1 && e.RunID != "run-y" {
				t.Errorf("%s: an event of %s leaked", c.name, e.RunID)
			}
		}
	}
}

// Through the real server: the page uses the companies of the signed-in operator.
func TestReliabilityPageIsScopedPerOperator(t *testing.T) {
	e := newAuthEnv(t, auth.RateRule{Limit: 100, Window: time.Minute})
	for id, calls := range map[string]int{"run-1": 3, "run-2": 1} {
		var sb strings.Builder
		for i := 0; i < calls; i++ {
			sb.WriteString(`{"stage":"measure","step":"call a b c","decision":"paid call"}` + "\n")
		}
		_ = os.WriteFile(filepath.Join(e.store.Root, id, "trace.jsonl"), []byte(sb.String()), 0o644)
	}
	get := func(name, company string) string {
		cookie, _ := e.login(name, testPassword)
		if cookie == "" {
			t.Fatalf("sign-in as %q refused", name)
		}
		resp := e.do("GET", adminBase+"/tenant/"+company+"/reliability/", cookie, nil, nil)
		body := readBody(resp)
		if resp.StatusCode != 200 {
			t.Fatalf("%s %s: status %d", name, company, resp.StatusCode)
		}
		return body
	}
	if b := get("Ada Approver", "xco"); !strings.Contains(b, "2 runs") || !strings.Contains(b, "100%") || !strings.Contains(b, ">4<") {
		t.Errorf("an approver with every company must see both runs")
	}
	if b := get("Rae Restricted", "yco"); !strings.Contains(b, "1 run") || strings.Contains(b, "2 runs") || !strings.Contains(b, "100%") || !strings.Contains(b, ">1<") {
		t.Errorf("an operator limited to Yco must see only Yco's run")
	}
}

// A value the trace never recorded reads as a dash with the reason in its title; a real value stays text.
// Mutation: make relMissing return false and the dash assertion fails.
func TestRelCellDashesUnrecordedValues(t *testing.T) {
	render := func(v string) string {
		var b bytes.Buffer
		if err := relCell(v).Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	if got := render("not timed"); !strings.Contains(got, `title="not timed"`) || !strings.Contains(got, "—") {
		t.Errorf("not timed: %q", got)
	}
	if got := render("120 ms"); strings.Contains(got, "—") || !strings.Contains(got, "120 ms") {
		t.Errorf("real value: %q", got)
	}
}
