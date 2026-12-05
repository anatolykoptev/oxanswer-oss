package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const fixtureRun = "20261204-1249-oxdrum"

// Mutation: remove the brief.json stat check in listRuns and this test is RED.
func TestListRunsOnlyRuns(t *testing.T) {
	got, err := listRuns("testdata")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0]["run_id"] != fixtureRun {
		t.Fatalf("listRuns() = %#v, want only the run with brief.json", got)
	}
}

func resultText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if res == nil || len(res.Content) != 1 {
		t.Fatalf("result content = %#v, want one text item", res)
	}
	text, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("result content type %T, want text", res.Content[0])
	}
	return text.Text
}

// Mutation: restore the byte slice plus "...truncated" branch in textResult and this test is RED.
func TestToolResultsAreWholeJSON(t *testing.T) {
	info, err := os.Stat(filepath.Join("testdata", "runs", fixtureRun, "diagnosis.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() <= maxToolText {
		t.Fatalf("diagnosis fixture is %d bytes, want an oversized fixture", info.Size())
	}
	m, err := readRunJSON("testdata", fixtureRun, "diagnosis.json")
	if err != nil {
		t.Fatal(err)
	}
	res, _, err := textResult(m)
	if err != nil {
		t.Fatal(err)
	}
	text := resultText(t, res)
	if !json.Valid([]byte(text)) {
		t.Fatalf("oversized result is not whole JSON: prefix %.80q suffix %q", text, text[len(text)-20:])
	}
	if strings.HasSuffix(text, "...truncated") {
		t.Fatal("oversized result was cut instead of returning too_large")
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(text), &body); err != nil {
		t.Fatal(err)
	}
	if body["error"] != "too_large" || body["bytes"].(float64) <= maxToolText {
		t.Fatalf("oversized result = %#v, want too_large with the original size", body)
	}

	multibyte := map[string]any{"text": strings.Repeat("\u044f", maxToolText)}
	res, _, err = textResult(multibyte)
	if err != nil {
		t.Fatal(err)
	}
	text = resultText(t, res)
	if !json.Valid([]byte(text)) || strings.Contains(text, "\ufffd") {
		t.Fatalf("multi-byte oversized result is invalid or replacement-corrupted: %q", text[len(text)-30:])
	}
	body = nil
	if err := json.Unmarshal([]byte(text), &body); err != nil {
		t.Fatal(err)
	}
	if body["error"] != "too_large" {
		t.Fatalf("multi-byte oversized result = %#v, want too_large", body)
	}
}

// Mutation: remove the absolute-path or parent-prefix refusal in safeRunPath and this test is RED.
func TestSafeRunPathRefusesEscapes(t *testing.T) {
	for _, rel := range []string{"../../x", "/etc/passwd", "drafts/../../x"} {
		if path, err := safeRunPath("testdata", fixtureRun, rel); err == nil {
			t.Fatalf("safeRunPath(%q) = %q, want refusal", rel, path)
		}
	}
	path, err := safeRunPath("testdata", fixtureRun, "drafts/act-01.md")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join("testdata", "runs", fixtureRun, "drafts", "act-01.md")
	if path != want {
		t.Fatalf("safeRunPath accepted path = %q, want %q", path, want)
	}
}

// Mutation: remove run_id validation from the shared run readers or traceRead and this test is RED.
func TestReadToolsRefuseUnsafeRunIDs(t *testing.T) {
	root := t.TempDir()
	for _, runID := range []string{"../x", ".hidden", "a/b"} {
		dir := filepath.Join(root, "runs", runID)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		for _, file := range []string{"diagnosis.json", "interview.json", "expert-answers.json"} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(`{}`), 0644); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, "trace.jsonl"), nil, 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := readRunJSON(root, runID, "diagnosis.json"); err == nil {
			t.Fatalf("readRunJSON accepted run_id %q", runID)
		}
		if _, err := readRunJSONOptional(root, runID, "interview.json"); err == nil {
			t.Fatalf("readRunJSONOptional accepted run_id %q", runID)
		}
		if _, err := readRunJSONValueOptional(root, runID, "expert-answers.json"); err == nil {
			t.Fatalf("readRunJSONValueOptional accepted run_id %q", runID)
		}
		if _, err := traceRead(root, runID, "", 10); err == nil {
			t.Fatalf("traceRead accepted run_id %q", runID)
		}
	}
}

func TestDiagnosisReadModes(t *testing.T) {
	m, err := readRunJSON("testdata", fixtureRun, "diagnosis.json")
	if err != nil {
		t.Fatal(err)
	}
	summary := diagnosisSummary("testdata", fixtureRun, m)
	if summary["action_count"] != 14 || summary["gap_count"] != 6 {
		t.Fatalf("summary counts = %v/%v", summary["action_count"], summary["gap_count"])
	}
	actions := asList(summary["actions"])
	first := asMap(actions[0])
	for _, key := range []string{"id", "job", "kind", "priority", "facts_needed_count", "questions_total", "questions_open", "status"} {
		if _, ok := first[key]; !ok {
			t.Errorf("summary action lacks %s: %#v", key, first)
		}
	}
	if len(asList(summary["sections"])) != 6 || asMap(summary["crawlability"]) == nil {
		t.Fatalf("summary lacks sections or crawlability: %#v", summary)
	}
	res, _, err := textResult(summary)
	if err != nil {
		t.Fatal(err)
	}
	if text := resultText(t, res); !json.Valid([]byte(text)) || strings.Contains(text, "too_large") {
		t.Fatalf("diagnosis summary must fit as whole JSON: %.120q", text)
	}

	page, err := diagnosisSection(m, "actions", 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if page["count"] != 2 || page["next_offset"] != 3 || page["total"] != 14 {
		t.Fatalf("actions page = %#v", page)
	}
	one, err := diagnosisByID(m, "act-01")
	if err != nil {
		t.Fatal(err)
	}
	if asMap(one["action"])["id"] != "act-01" || len(one["diagnosis_sha256"].(string)) != 64 {
		t.Fatalf("action id result = %#v", one)
	}
	gap, err := diagnosisByID(m, "gap-1")
	if err != nil {
		t.Fatal(err)
	}
	if gap["gap_index"] != 1 || asMap(gap["gap"])["coverage"] == nil {
		t.Fatalf("gap id result = %#v", gap)
	}
}

func TestFixesSummaryAndDraftRead(t *testing.T) {
	m, err := readRunJSON("testdata", fixtureRun, "fixes.json")
	if err != nil {
		t.Fatal(err)
	}
	summary := fixesSummary(fixtureRun, m)
	drafts := asList(summary["drafts"])
	if len(drafts) != 14 {
		t.Fatalf("fixes summary drafts = %d", len(drafts))
	}
	first := asMap(drafts[0])
	if first["action_id"] != "act-01" || first["claims"] != 60 || first["status"] == nil || asMap(first["approval"]) == nil {
		t.Fatalf("first draft summary = %#v", first)
	}
	res, _, err := textResult(summary)
	if err != nil {
		t.Fatal(err)
	}
	if text := resultText(t, res); !json.Valid([]byte(text)) || strings.Contains(text, "too_large") {
		t.Fatalf("fixes summary must fit as whole JSON: %.120q", text)
	}

	claims, err := draftPart("testdata", fixtureRun, "act-01", "claims", 0, 3)
	if err != nil {
		t.Fatal(err)
	}
	if claims["count"] != 3 || claims["total"] != 60 || claims["next_offset"] != 3 {
		t.Fatalf("claims page = %#v", claims)
	}
	claim := asMap(asList(claims["items"])[0])
	for _, key := range []string{"text", "verified", "verdict", "check_note", "provenance"} {
		if _, ok := claim[key]; !ok {
			t.Errorf("claim lacks %s: %#v", key, claim)
		}
	}
	markdown, err := draftPart("testdata", fixtureRun, "act-01", "markdown", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(markdown["content"].(string), "OxDrum") {
		t.Fatalf("markdown content too short or wrong: %.100q", markdown["content"])
	}
}

func TestVisibilityIncludesPerQuery(t *testing.T) {
	m, err := readRunJSON("testdata", fixtureRun, "visibility.json")
	if err != nil {
		t.Fatal(err)
	}
	out, err := visibilityResult(m, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(asList(out["per_query"])) != 15 {
		t.Fatalf("default visibility per_query length = %d", len(asList(out["per_query"])))
	}
	section, err := visibilityResult(m, "per_query")
	if err != nil {
		t.Fatal(err)
	}
	if len(asList(section["items"])) != 15 {
		t.Fatalf("per_query section length = %d", len(asList(section["items"])))
	}
}

func findQuestion(t *testing.T, out map[string]any, id string) map[string]any {
	t.Helper()
	for _, qv := range asList(out["questions"]) {
		q := asMap(qv)
		if q["id"] == id {
			return q
		}
	}
	t.Fatalf("question %s not found in %#v", id, out)
	return nil
}

func TestQuestionsReadOpenAnsweredAndUnblocks(t *testing.T) {
	open, err := questionsRead("testdata", fixtureRun, "open", false)
	if err != nil {
		t.Fatal(err)
	}
	if open["total"] != 15 || open["open"] != 11 || open["count"] != 11 {
		t.Fatalf("open question counts = %#v", open)
	}
	q8 := findQuestion(t, open, "q-08")
	var act02 map[string]any
	for _, uv := range asList(q8["unblocks"]) {
		u := asMap(uv)
		if u["action_id"] == "act-02" {
			act02 = u
		}
	}
	if act02 == nil {
		t.Fatalf("q-08 lacks act-02 unblock: %#v", q8)
	}
	remaining, ok := act02["remaining_open"].([]string)
	if !ok {
		t.Fatalf("remaining_open type %T", act02["remaining_open"])
	}
	if len(remaining) != 1 || remaining[0] != "q-08" || act02["becomes_ready_if_answered"] != true {
		t.Fatalf("act-02 unblock = %#v", act02)
	}
	if act02["title"] == "" || act02["status"] == "" {
		t.Fatalf("unblock lacks title or status: %#v", act02)
	}

	answered, err := questionsRead("testdata", fixtureRun, "answered", false)
	if err != nil {
		t.Fatal(err)
	}
	if answered["count"] != 4 {
		t.Fatalf("answered count = %v", answered["count"])
	}
	q1 := findQuestion(t, answered, "q-01")
	answer := asMap(q1["answer"])
	if answer["by"] != "owner" || answer["source_kind"] != "owner_statement" || answer["relayed_by"] != "agent:oxanswer-mcp" {
		t.Fatalf("answer provenance = %#v", answer)
	}
	all, err := questionsRead("testdata", fixtureRun, "all", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, qv := range asList(all["questions"]) {
		if blocks, _ := asMap(qv)["blocks_draft"].(bool); !blocks {
			t.Fatalf("blocking_only returned a non-blocking question: %#v", qv)
		}
	}
}

// Mutation: remove the non-blank answer check in expertAnswered and this test is RED.
// Mutation: read only interview["questions"] or only q["id"] in questionsRead/interviewFacts and this test is RED.
func TestExpertAnswerParityWithPython(t *testing.T) {
	root := t.TempDir()
	runID := "20261204-9997-interview"
	writeCompetitorFixtureFile(t, root, runID, "interview.json", []any{
		map[string]any{"id": "q-blank", "question": "blank?", "action_ids": []any{"act-01"}},
		map[string]any{"question_id": "q-key", "question": "keyed?", "action_ids": []any{"act-01"}},
	})
	writeCompetitorFixtureFile(t, root, runID, "expert-answers.json", []any{
		map[string]any{"question_id": "q-blank", "answer": "  \t", "by": "owner"},
		map[string]any{"question_id": "q-key", "answer": "the real answer", "by": "owner"},
	})

	open, err := questionsRead(root, runID, "open", false)
	if err != nil {
		t.Fatal(err)
	}
	if open["total"] != 2 || open["open"] != 1 || open["count"] != 1 {
		t.Fatalf("blank answer or list-shaped interview miscounted: %#v", open)
	}
	if findQuestion(t, open, "q-blank")["id"] != "q-blank" {
		t.Fatal("blank answer did not stay open")
	}
	answered, err := questionsRead(root, runID, "answered", false)
	if err != nil {
		t.Fatal(err)
	}
	if answered["count"] != 1 || findQuestion(t, answered, "q-key")["answer"] == nil {
		t.Fatalf("question_id-keyed answer not counted: %#v", answered)
	}
	total, openByAction := interviewFacts(root, runID)
	if total["act-01"] != 2 || openByAction["act-01"] != 1 {
		t.Fatalf("interview facts = total %v open %v", total, openByAction)
	}

	writeCompetitorFixtureFile(t, root, runID, "expert-answers.json", map[string]any{
		"answers": []any{map[string]any{"question_id": "q-key", "answer": "the real answer"}},
	})
	answered, err = questionsRead(root, runID, "answered", false)
	if err != nil {
		t.Fatal(err)
	}
	if answered["count"] != 0 {
		t.Fatalf("object-shaped expert-answers.json was accepted: %#v", answered)
	}
}

// Mutation: remove the blocked-status check in becomesReady and this test is RED.
func TestBlockedDraftNeverBecomesReadyFromInterviewAnswer(t *testing.T) {
	root := t.TempDir()
	runID := "20261204-9996-blocked"
	writeCompetitorFixtureFile(t, root, runID, "interview.json", map[string]any{
		"questions": []any{
			map[string]any{"id": "q-blocked", "question": "fact?", "action_ids": []any{"act-01"}},
		},
	})
	writeCompetitorFixtureFile(t, root, runID, "fixes.json", map[string]any{
		"drafts": []any{
			map[string]any{"action_id": "act-01", "status": "blocked"},
		},
	})

	out, err := questionsRead(root, runID, "open", false)
	if err != nil {
		t.Fatal(err)
	}
	q := findQuestion(t, out, "q-blocked")
	unblocks := asList(q["unblocks"])
	if len(unblocks) != 1 || asMap(unblocks[0])["becomes_ready_if_answered"] != false {
		t.Fatalf("blocked draft can become ready: %#v", q)
	}
}

func TestQuestionsAndTraceTolerateMissingFiles(t *testing.T) {
	questions, err := questionsRead("testdata", "20261204-9999-missing", "open", false)
	if err != nil {
		t.Fatal(err)
	}
	if questions["count"] != 0 || len(asList(questions["questions"])) != 0 {
		t.Fatalf("missing interview questions = %#v", questions)
	}
	trace, err := traceRead("testdata", "20261204-9999-missing", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if trace["count"] != 0 || len(asList(trace["events"])) != 0 {
		t.Fatalf("missing trace = %#v", trace)
	}
}

func TestTraceReadStageAndTail(t *testing.T) {
	out, err := traceRead("testdata", fixtureRun, "", 2)
	if err != nil {
		t.Fatal(err)
	}
	events := asList(out["events"])
	if out["count"] != 2 || len(events) != 2 {
		t.Fatalf("tail trace = %#v", out)
	}
	if asMap(events[0])["stage"] != "diagnose" || asMap(events[1])["stage"] != "fix" {
		t.Fatalf("tail did not keep the newest events in order: %#v", events)
	}
	diagnose, err := traceRead("testdata", fixtureRun, "diagnose", 10)
	if err != nil {
		t.Fatal(err)
	}
	if diagnose["count"] != 2 {
		t.Fatalf("stage trace = %#v", diagnose)
	}
	for _, ev := range asList(diagnose["events"]) {
		if asMap(ev)["stage"] != "diagnose" {
			t.Fatalf("stage filter returned %#v", ev)
		}
	}
}

func writeCompetitorFixtureFile(t *testing.T, root, runID, file string, v any) {
	t.Helper()
	dir := filepath.Join(root, "runs", runID)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, file), b, 0644); err != nil {
		t.Fatal(err)
	}
}

func competitorsFixtureRoot(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	runID := "20261204-9998-competitors"
	writeCompetitorFixtureFile(t, root, runID, "brief.json", map[string]any{
		"queries": []any{
			map[string]any{"id": "Q01", "text": "corporate AV production"},
			map[string]any{"id": "Q02", "text": "festival sound rental"},
			map[string]any{"id": "Q03", "text": "unrelated launch query"},
		},
	})
	writeCompetitorFixtureFile(t, root, runID, "visibility.json", map[string]any{
		"competitors": []any{
			map[string]any{"name": "Zeta Events", "key": "zetaevents", "rate": 0.4, "engines": []any{"chatgpt", "claude"}},
			map[string]any{"name": "Alpha AV", "key": "alphaav", "rate": 0.7, "engines": []any{"chatgpt"}},
		},
		"per_query": []any{
			map[string]any{"query_id": "Q01", "top_competitors": []any{
				map[string]any{"name": "Alpha AV", "rate": 0.8},
				map[string]any{"name": "Zeta Events", "rate": 0.5},
			}},
			map[string]any{"query_id": "Q02", "top_competitors": []any{
				map[string]any{"name": "Zeta Events", "rate": 0.6},
			}},
		},
	})
	writeCompetitorFixtureFile(t, root, runID, "diagnosis.json", map[string]any{
		"gaps": []any{
			map[string]any{
				"query_ids":       []any{"Q01", "Q03"},
				"coverage":        "PARTIAL",
				"target_page_url": "https://ours.test/corporate",
				"missing_on_target": []any{
					"exact corporate scope",
				},
				"provenance": []any{
					map[string]any{"source_kind": "cited_source", "url": "https://alphaav.test/corporate", "quote": "Alpha AV names corporate AV production in the first paragraph"},
					map[string]any{"source_kind": "cited_source", "url": "https://zetaevents.test/corporate", "quote": "Zeta Events names corporate event production"},
					map[string]any{"source_kind": "live_page", "url": "https://ours.test/corporate", "quote": "Our vague headline"},
				},
			},
			map[string]any{
				"query_ids":       []any{"Q02"},
				"coverage":        "MISSING",
				"target_page_url": "https://ours.test/festivals",
				"missing_on_target": []any{
					"festival sound scope",
				},
				"provenance": []any{
					map[string]any{"source_kind": "cited_source", "url": "https://zetaevents.test/festival-sound", "quote": "Zeta Events lists festival sound, power and crew"},
				},
			},
		},
		"actions": []any{
			map[string]any{
				"id":           "act-01",
				"kind":         "extend",
				"title":        "Rewrite the corporate page around the exact job",
				"query_ids":    []any{"Q01"},
				"target_url":   "https://ours.test/corporate",
				"outline":      []any{"H1 names corporate AV production", "First paragraph states scope and area"},
				"facts_needed": []any{"lead time", "service area"},
			},
			map[string]any{
				"id":           "act-03",
				"kind":         "extend",
				"title":        "Unrelated launch instruction",
				"query_ids":    []any{"Q03"},
				"target_url":   "https://ours.test/launch",
				"outline":      []any{"Not part of the rival drill-down"},
				"facts_needed": []any{"unrelated fact"},
			},
			map[string]any{
				"id":           "act-02",
				"kind":         "extend",
				"title":        "Add festival sound scope",
				"query_ids":    []any{"Q02"},
				"target_url":   "https://ours.test/festivals",
				"outline":      []any{"Sound, power and crew section"},
				"facts_needed": []any{"crew size"},
			},
		},
	})
	return root, runID
}

func TestCompetitorsSummarySortsAndMentionsBothRivals(t *testing.T) {
	root, runID := competitorsFixtureRoot(t)
	out, err := competitorsRead(root, runID, "")
	if err != nil {
		t.Fatal(err)
	}
	rivals := asList(out["competitors"])
	if len(rivals) != 2 {
		t.Fatalf("competitor count = %d, want 2: %#v", len(rivals), out)
	}
	alpha, zeta := asMap(rivals[0]), asMap(rivals[1])
	if alpha["name"] != "Alpha AV" || zeta["name"] != "Zeta Events" {
		t.Fatalf("rivals not sorted by rate desc: %#v", rivals)
	}
	if got := fmt.Sprint(alpha["queries_won"]); got != "[Q01]" {
		t.Fatalf("Alpha queries_won = %s", got)
	}
	if got := fmt.Sprint(zeta["queries_won"]); got != "[Q01 Q02]" {
		t.Fatalf("Zeta queries_won = %s", got)
	}
	if got := fmt.Sprint(zeta["gaps"]); got != "[gap-1 gap-2]" {
		t.Fatalf("Zeta gaps = %s", got)
	}
	if got := fmt.Sprint(zeta["actions"]); got != "[act-01 act-02]" {
		t.Fatalf("Zeta actions = %s", got)
	}
}

// Mutation: drop the gap-query/action-query intersection that links a gap to its actions in competitorsRead and this test is RED.
func TestCompetitorsNamedDrillDownReturnsInstructionBlock(t *testing.T) {
	root, runID := competitorsFixtureRoot(t)
	out, err := competitorsRead(root, runID, "alpha av")
	if err != nil {
		t.Fatal(err)
	}
	if out["name"] != "Alpha AV" {
		t.Fatalf("case-insensitive exact match returned %#v", out["name"])
	}
	queries := asList(out["queries"])
	if len(queries) != 1 {
		t.Fatalf("drill-down query count = %d, want 1: %#v", len(queries), out)
	}
	q := asMap(queries[0])
	if q["query_id"] != "Q01" || q["query"] != "corporate AV production" {
		t.Fatalf("query mention = %#v", q)
	}
	gaps := asList(q["gaps"])
	if len(gaps) != 1 {
		t.Fatalf("query gap count = %d: %#v", len(gaps), q)
	}
	gap := asMap(gaps[0])
	if gap["gap"] != "gap-1" || gap["target_page_url"] != "https://ours.test/corporate" {
		t.Fatalf("gap drill-down = %#v", gap)
	}
	evidence := asList(gap["evidence"])
	if len(evidence) != 1 {
		t.Fatalf("evidence count = %d, want only the matched rival evidence: %#v", len(evidence), gap)
	}
	ev := asMap(evidence[0])
	if ev["url"] != "https://alphaav.test/corporate" || !strings.Contains(ev["quote"].(string), "corporate AV production") {
		t.Fatalf("evidence = %#v", ev)
	}
	actions := asList(gap["actions"])
	if len(actions) != 1 {
		t.Fatalf("linked action count = %d, want 1: %#v", len(actions), gap)
	}
	action := asMap(actions[0])
	if action["id"] != "act-01" || action["title"] == "" || len(asList(action["outline"])) != 2 || len(asList(action["facts_needed"])) != 2 {
		t.Fatalf("instruction block = %#v", action)
	}
}

func TestCompetitorsUnknownNameReturnsJSONErrorWithKnownNames(t *testing.T) {
	root, runID := competitorsFixtureRoot(t)
	out, err := competitorsRead(root, runID, "nobody")
	if err != nil {
		t.Fatal(err)
	}
	if out["error"] != "unknown_competitor" {
		t.Fatalf("unknown competitor result = %#v", out)
	}
	known := fmt.Sprint(out["known_names"])
	if !strings.Contains(known, "Alpha AV") || !strings.Contains(known, "Zeta Events") {
		t.Fatalf("known_names = %s", known)
	}
}

func TestListRunsEmptyIsJSONArray(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "runs"), 0755); err != nil {
		t.Fatal(err)
	}
	got, err := listRuns(root)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("empty listRuns = %#v, want a non-nil empty slice", got)
	}
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "[]" {
		t.Fatalf("empty listRuns marshals as %s, want []", b)
	}
}

func TestTooLargeHintIsOptionalAndSpecific(t *testing.T) {
	oversized := map[string]any{"text": strings.Repeat("x", maxToolText)}
	res, _, err := textResultWithHint(oversized, "use part=... with offset/limit paging")
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(resultText(t, res)), &body); err != nil {
		t.Fatal(err)
	}
	if body["hint"] != "use part=... with offset/limit paging" {
		t.Fatalf("specific hint = %#v", body)
	}

	res, _, err = textResult(oversized)
	if err != nil {
		t.Fatal(err)
	}
	body = nil
	if err := json.Unmarshal([]byte(resultText(t, res)), &body); err != nil {
		t.Fatal(err)
	}
	if _, ok := body["hint"]; ok {
		t.Fatalf("generic oversized result has a hint: %#v", body)
	}
}

func TestGapIDRejectsTrailingJunk(t *testing.T) {
	m, err := readRunJSON("testdata", fixtureRun, "diagnosis.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := diagnosisByID(m, "gap-1abc"); err == nil {
		t.Fatal("gap-1abc was accepted")
	}
}

func TestCompetitorsMissingBriefFallsBackToEmptyQueryText(t *testing.T) {
	root, runID := competitorsFixtureRoot(t)
	if err := os.Remove(filepath.Join(root, "runs", runID, "brief.json")); err != nil {
		t.Fatal(err)
	}
	out, err := competitorsRead(root, runID, "Alpha AV")
	if err != nil {
		t.Fatal(err)
	}
	q := asMap(asList(out["queries"])[0])
	if q["query"] != "" {
		t.Fatalf("query text without brief = %#v, want empty fallback", q)
	}
}

func TestCompetitorsQueriesWonEmptyIsJSONArray(t *testing.T) {
	root := t.TempDir()
	runID := "20261204-9995-emptywins"
	writeCompetitorFixtureFile(t, root, runID, "visibility.json", map[string]any{
		"competitors": []any{map[string]any{"name": "No Wins", "rate": 0.1}},
		"per_query":   []any{},
	})
	writeCompetitorFixtureFile(t, root, runID, "diagnosis.json", map[string]any{"gaps": []any{}, "actions": []any{}})
	out, err := competitorsRead(root, runID, "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"queries_won":[]`) {
		t.Fatalf("queries_won is not an empty JSON array: %s", b)
	}
}
