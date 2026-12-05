package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/anatolykoptev/go-panel/components"
)

// Agents page: every agent step and every human decision as sentences. Runs of
// the same kind of step (hundreds of per-answer calls, one gate row per draft)
// collapse into one entry; no raw JSON or snake_case reaches the screen.

const traceMaxItems = 80

var (
	reMeasureStart = regexp.MustCompile(`(\d+) calls: (\d+) queries x (\d+) engines x (\d+) runs`)
	reAggregate    = regexp.MustCompile(`(\d+)/(\d+) answers; overall (\d+)/(\d+) named`)
	reCrawlFlags   = regexp.MustCompile(`llms\.txt=(\w+) sitemap=(\w+).*schema_types=(\d+)`)
	reLeadInt      = regexp.MustCompile(`^(\d+)`)
	reNeeds        = regexp.MustCompile(`(\d+) questions from (\d+) open items across (\d+)`)
	reFetched      = regexp.MustCompile(`(\d+)/(\d+) cited`)
	reSelected     = regexp.MustCompile(`(\d+) of (\d+) queries analysed`)
	rePlan         = regexp.MustCompile(`(\d+) jobs, (\d+) actions`)
	reActID        = regexp.MustCompile(`act-\d+`)
	reBy           = regexp.MustCompile(`^(.*?)\s+by\s+\S+`)
	reFixPlan      = regexp.MustCompile(`^(\d+) action`)
	reBlock        = regexp.MustCompile(`^(\d+) block`)
	reExit         = regexp.MustCompile(`^exit \d+: `)
)

var stageNames = map[string]string{"measure": "Measure", "diagnose": "Diagnose", "fix": "Fix", "orchestrator": "Pipeline", "flow": "Pipeline", "human": "Person"}

func stageLabel(s string) string {
	if n, ok := stageNames[s]; ok {
		return n
	}
	return strings.ToUpper(s[:min(1, len(s))]) + s[min(1, len(s)):]
}

// groupKey says which consecutive events fold into one entry; "" = never fold.
// StepKind is the first word of a trace step, up to a ":" ("call chatgpt q1" is
// "call", "gap:O05" is "gap"); "" for an empty step, so a malformed event cannot
// panic a page.
func StepKind(step string) string {
	f := strings.Fields(step)
	if len(f) == 0 {
		return ""
	}
	kind, _, _ := strings.Cut(f[0], ":")
	return kind
}

func groupKey(e Event) string {
	first := StepKind(e.Step)
	if strings.HasPrefix(e.Step, "llm:") {
		return "llm/" + e.Stage + "/" + e.Step
	}
	switch e.Stage + "/" + first {
	case "diagnose/gap", "diagnose/provenance": // a gap's quote check sits between gap rows
		return "diagnose/gap"
	case "fix/writer", "fix/humanize", "fix/factcheck", "fix/gate": // one line for the drafting passes
		return "fix/draft"
	case "measure/call", "diagnose/source", "diagnose/fetch":
		return e.Stage + "/" + first
	}
	return ""
}

// timelineItems: oldest first, newest last. role "" = every event; otherwise
// only that agent's events. A person's act is a Note carrying their name, the
// agents' work is system events, stage changes are status entries.
func timelineItems(r *Run, role string, n int) []components.TimelineItem {
	var items []components.TimelineItem
	var ev []Event
	for _, e := range r.Trace {
		if role == "" || roleKey(e) == role {
			ev = append(ev, e)
		}
	}
	for i := 0; i < len(ev); {
		j := i + 1
		if k := groupKey(ev[i]); k != "" && actor(ev[i]) == "" {
			for j < len(ev) && groupKey(ev[j]) == k {
				j++
			}
		}
		items = append(items, traceItem(r, ev[i:j]))
		i = j
	}
	if len(items) > n {
		items = items[len(items)-n:]
	}
	return plainMetaSeq(items)
}

// plainMetaSeq is plainMeta over a list, dropping the actor of an event whose actor equals the previous
// event's ("Pipeline, 21:06:47" then just "21:06:47"); status entries keep their sentence.
func plainMetaSeq(items []components.TimelineItem) []components.TimelineItem {
	out := make([]components.TimelineItem, len(items))
	for i, it := range items {
		if i > 0 && it.Kind == components.TimelineEvent && items[i-1].Kind == components.TimelineEvent && it.Label == items[i-1].Label && it.Author == items[i-1].Author {
			it.Label = ""
		}
		out[i] = plainMeta(it)
	}
	return out
}

// plainMeta folds the meta parts (caption, author, time) into Time joined by
// commas: components.Timeline joins them with a middle dot, which the owner bans.
// upstream: go-panel Timeline meta separator.
func plainMeta(it components.TimelineItem) components.TimelineItem {
	var parts []string
	for _, p := range []string{it.Label, it.Author, it.Time} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	it.Label, it.Author, it.Time = "", "", strings.Join(parts, ", ")
	return it
}

func cleanStatus(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "_", " ")) }

func sentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	s = strings.ToUpper(s[:1]) + s[1:]
	if !strings.HasSuffix(s, ".") && !strings.HasSuffix(s, "?") && !strings.HasSuffix(s, "!") {
		s += "."
	}
	return s
}

func money(c float64) string {
	if c < 0.01 {
		return ""
	}
	return fmt.Sprintf(" $%.2f.", c)
}

func traceItem(r *Run, g []Event) components.TimelineItem {
	e := g[len(g)-1]
	label := stageLabel(e.Stage)
	if k := roleKey(e); k != "" {
		label = roleLabel(k)
	}
	if groupKey(g[0]) == "fix/draft" {
		label = "Writer, Fact-checker"
	}
	if t := eventTool(e); t != "" {
		label += ", " + t
	}
	it := components.TimelineItem{Kind: components.TimelineEvent, Label: label, Time: clock(e.TS)}
	if e.Stage == "fix" && e.Step == "approval" && e.Decision == "reset" {
		it.Kind, it.Label, it.Body = components.TimelineNote, "Human decision", "Approval reset: "+replaceIDs(r, strings.TrimSpace(e.Reason))
		return it
	}
	if by := actor(e); by != "" {
		it.Kind, it.Author, it.Label, it.Body = components.TimelineNote, by, "Human decision", scrubPaths(humanBody(r, e))
		return it
	}
	if from, to, label, ok := stageChange(e); ok {
		it.Kind, it.From, it.To, it.Label = components.TimelineStatus, from, to, label
		return it
	}
	it.Body = scrubPaths(systemBody(r, g))
	return it
}

// stageChange maps a pipeline stage event to From -> To chips.
func stageChange(e Event) (from, to components.TimelineChip, label string, ok bool) {
	if e.Stage != "orchestrator" {
		return
	}
	d := strings.Fields(e.Decision)
	if len(d) < 2 {
		return
	}
	var stage string
	switch e.Step {
	case "stage_start", "stage_skip", "stage_stale":
		stage = d[1]
	case "stage_done", "stage_failed":
		stage = d[0]
	default:
		return
	}
	name := stageLabel(stage) + " stage"
	switch e.Step {
	case "stage_start":
		return components.TimelineChip{Label: "Waiting"}, components.TimelineChip{Label: "Running", Tone: components.ToneBlue}, name + " started", true
	case "stage_done":
		return components.TimelineChip{Label: "Running", Tone: components.ToneBlue}, components.TimelineChip{Label: "Done"}, name + " finished", true
	case "stage_failed":
		why := clampWords(reExit.ReplaceAllString(strings.TrimSpace(strings.SplitN(e.Reason, "\n", 2)[0]), ""), 120)
		return components.TimelineChip{Label: "Running", Tone: components.ToneBlue}, components.TimelineChip{Label: "Failed", Tone: components.ToneRed}, name + " failed: " + why, true
	case "stage_skip":
		return components.TimelineChip{Label: "Needed"}, components.TimelineChip{Label: "Skipped"}, name + " skipped: its output already exists", true
	default:
		return components.TimelineChip{Label: "Up to date"}, components.TimelineChip{Label: "Out of date"}, name + " rerun: an earlier stage changed", true
	}
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// replaceIDs puts a fix's title where its internal id was.
func replaceIDs(r *Run, s string) string {
	return reActID.ReplaceAllStringFunc(s, func(id string) string {
		for _, d := range r.Fixes.Drafts {
			if d.ActionID == id {
				return "\"" + clampWords(d.Title, 80) + "\""
			}
		}
		return "a fix"
	})
}

// humanBody is a person's act as a sentence; the name is the entry's Author.
func humanBody(r *Run, e Event) string {
	what := e.Decision
	if m := reBy.FindStringSubmatch(what); m != nil {
		what = m[1]
	}
	what = cleanStatus(what)
	switch e.Step {
	case "approval":
		what = e.Decision + " " + strings.TrimSpace(reBy.ReplaceAllString(e.Reason, "$1"))
		what = reBy.ReplaceAllString(what, "$1")
	case "answer":
		qid, _, _ := strings.Cut(e.Reason, ":")
		for _, q := range r.Questions {
			if q.ID == strings.TrimSpace(qid) {
				what += ": " + clampWords(q.Question, 100)
			}
		}
	case "apply", "redraft":
		if e.Reason != "" && e.Step == "apply" {
			what += ": " + e.Reason
		}
	}
	return sentence(replaceIDs(r, what))
}

// actor is the person behind an event: the by field (events this panel writes),
// or the name the gate CLI puts in an approval's reason ("act-01 approved by Anna").
func actor(e Event) string {
	if e.By != "" {
		return e.By
	}
	if e.Stage == "fix" && e.Step == "approval" {
		if _, after, ok := strings.Cut(e.Reason, " by "); ok {
			who, _, _ := strings.Cut(after, ": ")
			return who
		}
	}
	if e.Stage == "flow" && e.Step == "approve" {
		if _, after, ok := strings.Cut(e.Reason, "by "); ok {
			who, _, _ := strings.Cut(after, " ")
			return who
		}
	}
	return ""
}

func systemBody(r *Run, g []Event) string {
	e := g[len(g)-1]
	n := len(g)
	var cost float64
	for _, x := range g {
		if !summarySteps[x.Stage+"/"+StepKind(x.Step)] {
			cost += x.CostUSD
		}
	}
	target := r.Brief.Business.Name
	first := StepKind(e.Step)
	if strings.HasPrefix(e.Step, "llm:") {
		tin, tout, cached := 0, 0, 0
		for _, x := range g {
			tin += x.TokensIn
			tout += x.TokensOut
			if x.Decision == "cache hit" || x.Reason == "cache hit" {
				cached++
			}
		}
		out := fmt.Sprintf("Model calls for the %s step: %d", strings.TrimPrefix(e.Step, "llm:"), n)
		if cached > 0 {
			out += fmt.Sprintf(" (%d from cache)", cached)
		}
		if tin+tout > 0 {
			out += fmt.Sprintf(", %d tokens", tin+tout)
		}
		return out + "." + money(cost)
	}
	if groupKey(g[0]) == "fix/draft" {
		return draftingBody(r, g, cost)
	}
	switch e.Stage + "/" + first {
	case "measure/start":
		if m := reMeasureStart.FindStringSubmatch(e.Reason); m != nil {
			return fmt.Sprintf("Measurement started: %s answers planned (%s questions, %s engines, %s runs each).", m[1], m[2], m[3], m[4])
		}
		return "Measurement started."
	case "measure/call":
		paid, cached := 0, 0
		for _, x := range g {
			if x.Decision == "cache hit" {
				cached++
			} else {
				paid++
			}
		}
		return fmt.Sprintf("Collected %d answers from the engines (%d fresh, %d reused from cache).%s", n, paid, cached, money(cost))
	case "measure/aggregate":
		if m := reAggregate.FindStringSubmatch(e.Reason); m != nil {
			return fmt.Sprintf("Measurement done: %s named in %s of %s answers.%s", target, m[3], m[4], money(e.CostUSD))
		}
		return "Measurement written."
	case "diagnose/crawlability":
		bots := reLeadInt.FindString(strings.TrimPrefix(e.Decision, "robots: "))
		if m := reCrawlFlags.FindStringSubmatch(e.Reason); m != nil {
			yn := func(s string) string { return map[bool]string{true: "present", false: "missing"}[s == "True"] }
			return fmt.Sprintf("Checked crawlability: %s AI crawlers blocked, llms.txt %s, sitemap %s, %s schema types.", bots, yn(m[1]), yn(m[2]), m[3])
		}
		return "Checked crawlability."
	case "diagnose/inventory":
		return "Read the site: " + sentence(e.Decision)
	case "diagnose/select_queries":
		if m := reSelected.FindStringSubmatch(e.Decision); m != nil {
			return fmt.Sprintf("Chose %s of %s questions to analyse: the ones not named reliably.", m[1], m[2])
		}
	case "diagnose/fetch_evidence":
		if m := reFetched.FindStringSubmatch(e.Decision); m != nil {
			return fmt.Sprintf("Fetched %s of %s pages the engines cite.", m[1], m[2])
		}
	case "diagnose/fetch":
		return fmt.Sprintf("%d cited pages could not be read (blocked or unavailable).", n)
	case "diagnose/gap", "diagnose/provenance":
		gaps, dropped := 0, 0
		for _, x := range g {
			if strings.HasPrefix(x.Step, "gap") {
				gaps++
			} else {
				dropped++
			}
		}
		out := fmt.Sprintf("Analysed why competitors win %d %s.", gaps, traceNoun(gaps, "job", "jobs"))
		if dropped > 0 {
			out += " Quotes not found word for word on the page were dropped."
		}
		return out + money(cost)
	case "diagnose/source":
		return fmt.Sprintf("Assessed %d third-party %s the engines cite.%s", n, traceNoun(n, "site", "sites"), money(cost))
	case "diagnose/sources":
		return sentence(e.Decision)
	case "diagnose/community":
		return "Read community threads for the jobs: " + sentence(strings.SplitN(e.Decision, " for", 2)[0])
	case "diagnose/plan":
		if m := rePlan.FindStringSubmatch(e.Decision); m != nil {
			return fmt.Sprintf("Planned %s fixes for %s jobs.%s", m[2], m[1], money(e.CostUSD))
		}
	case "diagnose/interview":
		if m := reLeadInt.FindString(e.Decision); m != "" {
			b := ""
			if bm := reBlock.FindStringSubmatch(e.Reason); bm != nil {
				b = fmt.Sprintf(", %s block a draft", bm[1])
			}
			return fmt.Sprintf("Wrote %s questions for the expert%s.%s", m, b, money(e.CostUSD))
		}
	case "diagnose/done":
		return "Diagnosis finished." + money(e.CostUSD)
	case "fix/plan":
		if m := reFixPlan.FindStringSubmatch(e.Decision); m != nil {
			return fmt.Sprintf("Fix stage started: %s drafts to write.", m[1])
		}
	case "fix/facts":
		return "Collected " + strings.SplitN(e.Reason, " from", 2)[0] + " facts from the live site."
	case "fix/writer":
		return fmt.Sprintf("Wrote %d %s.%s", n, traceNoun(n, "draft", "drafts"), money(cost))
	case "fix/factcheck":
		drops := 0
		for _, x := range g {
			if x.Decision == "drop" {
				drops++
			}
		}
		return fmt.Sprintf("Fact-checked the drafts against the site: %d %s, sentences removed in %d of them.%s", n, traceNoun(n, "check", "checks"), drops, money(cost))
	case "fix/gate":
		ready, needs := 0, 0
		for _, x := range g {
			if x.Decision == "ready" {
				ready++
			} else {
				needs++
			}
		}
		return fmt.Sprintf("Gate: %d %s ready for approval, %d need facts from the expert.%s", ready, traceNoun(ready, "draft", "drafts"), needs, money(cost))
	case "fix/needs":
		if m := reNeeds.FindStringSubmatch(e.Reason); m != nil {
			return fmt.Sprintf("Wrote %s expert questions from %s open items across %s drafts.", m[1], m[2], m[3])
		}
	case "fix/fix":
		return fixDone(e)
	case "fix/apply":
		return applyBody(r, e)
	case "orchestrator/pipeline_done":
		return "Pipeline finished: " + sentence(e.Decision) + " Nothing is published until a person does it in the CMS."
	case "orchestrator/resume":
		return "Round opened: " + sentence(e.Reason)
	case "flow/workflow":
		switch e.Decision {
		case "waiting_approval", "paused":
			return "Waiting for a person at the approval gate."
		case "completed":
			return "Workflow finished."
		case "failed":
			return "Workflow failed: " + sentence(errTail(e.Reason))
		case "resumed":
			if e.Reason != "" {
				return "Round 2 opened: " + sentence(e.Reason)
			}
			return "Round 2 opened."
		case "started":
			return "Workflow started."
		}
		return sentence(cleanStatus(e.Decision)) + "."
	case "flow/measure", "flow/diagnose", "flow/fix":
		return stageLabel(first) + " stage " + cleanStatus(e.Decision) + ": " + errTail(strings.TrimPrefix(e.Reason, "skipped: "))
	case "flow/apply":
		return applyBody(r, e)
	}
	return sentence(cleanStatus(e.Step+": "+e.Decision)) + moneyIf(e)
}

func moneyIf(e Event) string { return money(e.CostUSD) }

func traceNoun(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// fixDone renders the fix stage's JSON summary as a sentence.
func fixDone(e Event) string {
	var d struct {
		Drafts, Ready int
		NeedsFacts    int     `json:"needs_facts"`
		Blocked       int     `json:"blocked"`
		Verified      int     `json:"claims_verified"`
		Removed       int     `json:"claims_caught_and_removed"`
		Cost          float64 `json:"cost_usd"`
	}
	if err := json.Unmarshal([]byte(e.Reason), &d); err != nil || d.Drafts == 0 {
		return "Fix stage finished."
	}
	return fmt.Sprintf("Fix stage finished: %d drafts, %d ready, %d need facts, %d claims checked against a source, %d removed.%s", d.Drafts, d.Ready, d.NeedsFacts, d.Verified, d.Removed, money(d.Cost))
}

func clock(ts string) string {
	if t, err := time.Parse(time.RFC3339, ts); err == nil {
		return t.Local().Format("15:04:05")
	}
	return ts
}

// traceCells is the Agents page header as a strip: steps, cost, time. The time cell is left out when the trace is too short to span one.
func traceCells(r *Run) []components.KPI {
	cells := []components.KPI{{Label: "Steps", Value: fmt.Sprint(len(r.Trace))}, {Label: "Cost", Value: fmt.Sprintf("$%.2f", r.CostUSD)}}
	if len(r.Trace) > 1 {
		a, e1 := time.Parse(time.RFC3339, r.Trace[0].TS)
		b, e2 := time.Parse(time.RFC3339, r.Trace[len(r.Trace)-1].TS)
		if e1 == nil && e2 == nil && b.After(a) {
			d := b.Sub(a)
			if d >= time.Hour {
				cells = append(cells, components.KPI{Label: "Time", Value: fmt.Sprintf("%dh %dmin", int(d.Hours()), int(d.Minutes())%60)})
			} else {
				cells = append(cells, components.KPI{Label: "Time", Value: fmt.Sprintf("%d min", max(1, int(d.Minutes())))})
			}
		}
	}
	return cells
}

// toolParts splits a roster tool cell "…, asks ChatGPT, Claude" into its text head and the assistants it asks, as
// engine keys; ok is false when the cell asks nobody or names an assistant that has no mark.
func toolParts(tool string) (head string, engines []string, ok bool) {
	i := strings.Index(tool, "asks ")
	if i < 0 {
		return tool, nil, false
	}
	byName := map[string]string{}
	for _, k := range []string{"chatgpt", "claude", "gemini", "perplexity"} {
		byName[ovEngine(k)] = k
	}
	for _, n := range strings.Split(tool[i+len("asks "):], ", ") {
		k, known := byName[strings.TrimSpace(n)]
		if !known {
			return tool, nil, false
		}
		engines = append(engines, k)
	}
	return strings.TrimSuffix(strings.TrimSpace(tool[:i]), ","), engines, true
}

// ---- agents: who did what, derived from the trace ----

// roleOrder is the roster order and the only hand-kept list: role key -> label.
var roleOrder = []struct{ Key, Label string }{
	{"measurer", "Measurer"}, {"site", "Site inspector"}, {"source", "Source reader"},
	{"community", "Community reader"}, {"diagnostician", "Diagnostician"}, {"interviewer", "Interviewer"},
	{"writer", "Writer"}, {"humanizer", "Humanizer"}, {"checker", "Fact-checker"}, {"executor", "Executor"}, {"human", "Human"},
}

func roleLabel(key string) string {
	for _, r := range roleOrder {
		if r.Key == key {
			return r.Label
		}
	}
	return stageLabel(key)
}

// llmAgent maps a model role (common/models.py) to the agent that used it.
var llmAgent = map[string]string{"parse": "measurer", "diagnose": "diagnostician", "interview": "interviewer",
	"writer": "writer", "humanizer": "humanizer", "extractor": "checker", "verifier": "checker"}

// roleKey maps an event to the agent role that did it ("" = pipeline plumbing).
// An event that names its own role (new trace field) wins.
func roleKey(e Event) string {
	if strings.HasPrefix(e.Step, "llm:") { // a model call: it belongs to the agent whose job it was
		return llmAgent[strings.TrimPrefix(e.Step, "llm:")]
	}
	if e.Role != "" {
		return strings.ToLower(strings.ReplaceAll(e.Role, " ", "_"))
	}
	if actor(e) != "" || e.Stage == "human" {
		return "human"
	}
	first := StepKind(e.Step)
	switch e.Stage + "/" + first {
	case "measure/call", "measure/aggregate", "measure/start":
		return "measurer"
	case "diagnose/crawlability", "diagnose/inventory", "diagnose/fetch", "diagnose/fetch_evidence", "fix/facts":
		return "site"
	case "diagnose/source", "diagnose/sources":
		return "source"
	case "diagnose/community":
		return "community"
	case "diagnose/plan", "diagnose/gap", "diagnose/select_queries", "diagnose/provenance":
		return "diagnostician"
	case "diagnose/interview", "fix/needs":
		return "interviewer"
	case "fix/writer":
		return "writer"
	case "fix/humanize":
		return "humanizer"
	case "fix/factcheck", "fix/gate":
		return "checker"
	case "fix/apply", "flow/apply":
		return "executor"
	case "fix/approval", "flow/approve":
		return "human"
	}
	return ""
}

// eventTool is the model or tool an event used, from its provider/model fields.
// (A measurement call names the assistant being measured in its reason: that is
// the subject, not the tool doing the work.)
func eventTool(e Event) string {
	if e.Model != "" || e.Provider != "" {
		t := e.Model
		if e.Provider == "local" {
			if t != "" {
				t += ", "
			}
			return t + "local, free"
		}
		if e.Provider != "" && t != "" {
			return t + " (" + e.Provider + ")"
		}
		return t + e.Provider
	}
	return ""
}

var (
	reClaims  = regexp.MustCompile(`: (\d+) claims`)
	reHumDone = regexp.MustCompile(`(\d+) -> (\d+) AI tells`)
	reRemoved = regexp.MustCompile(`removed (\d+) sentence`)
	reLeadN   = regexp.MustCompile(`^(\d+)`)
)

// AgentRow is one roster line.
type AgentRow struct {
	Key, Label, Did, Tool string
	Cost                  float64
	Wall                  time.Duration
	Events                int
}

// roster derives one row per role that acted, in roleOrder.
func roster(r *Run) []AgentRow {
	by := map[string][]Event{}
	for _, e := range r.Trace {
		if k := roleKey(e); k != "" {
			by[k] = append(by[k], e)
		}
	}
	var keys []string
	for _, ro := range roleOrder {
		if len(by[ro.Key]) > 0 {
			keys = append(keys, ro.Key)
			delete(by, ro.Key)
		}
	}
	var extra []string
	for k := range by { // roles only a newer trace names
		extra = append(extra, k)
	}
	sort.Strings(extra)
	all := map[string][]Event{}
	for _, e := range r.Trace {
		if k := roleKey(e); k != "" {
			all[k] = append(all[k], e)
		}
	}
	var rows []AgentRow
	for _, k := range append(keys, extra...) {
		ev := all[k]
		row := AgentRow{Key: k, Label: roleLabel(k), Events: len(ev), Did: roleDid(r, k, ev), Wall: activeWall(ev)}
		tools := map[string]bool{}
		for _, e := range ev {
			if !summarySteps[e.Stage+"/"+StepKind(e.Step)] {
				row.Cost += e.CostUSD
			}
			if t := eventTool(e); t != "" {
				tools[t] = true
			}
		}
		var ts []string
		for t := range tools {
			ts = append(ts, t)
		}
		sort.Strings(ts)
		row.Tool = strings.Join(ts, ", ")
		if k == "measurer" { // the assistants it asks are the subjects measured, not its own model
			if asks := measuredAssistants(ev); asks != "" {
				if row.Tool != "" {
					row.Tool += ", "
				}
				row.Tool += "asks " + asks
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// activeWall adds the gaps between consecutive events that are under five
// minutes: waiting for a person or a resumed run is not agent time.
func activeWall(ev []Event) time.Duration {
	var ts []time.Time
	for _, e := range ev {
		if t, err := time.Parse(time.RFC3339, e.TS); err == nil {
			ts = append(ts, t)
		}
	}
	sort.Slice(ts, func(i, j int) bool { return ts[i].Before(ts[j]) })
	var d time.Duration
	for i := 1; i < len(ts); i++ {
		if g := ts[i].Sub(ts[i-1]); g < 5*time.Minute {
			d += g
		}
	}
	return d
}

func wallText(d time.Duration) string {
	switch {
	case d < time.Second:
		return "under 1 s"
	case d < time.Minute:
		return fmt.Sprintf("%d s", int(d.Seconds()))
	}
	return fmt.Sprintf("%d min %d s", int(d.Minutes()), int(d.Seconds())%60)
}

func costText(c float64) string {
	if c < 0.005 {
		return "free"
	}
	return fmt.Sprintf("$%.2f", c)
}

// roleDid says what the role did, as counts in words, from its events.
func roleDid(r *Run, key string, ev []Event) string {
	var parts []string
	add := func(f string, a ...any) { parts = append(parts, fmt.Sprintf(f, a...)) }
	switch key {
	case "measurer":
		// a resumed run repeats calls: count each (engine, question, run) once, at its latest state
		engines := map[string]bool{}
		last := map[string]string{}
		for _, e := range ev {
			if f := strings.Fields(e.Step); len(f) > 1 && f[0] == "call" {
				engines[f[1]] = true
				last[e.Step] = e.Decision
			}
		}
		cached := 0
		for _, d := range last {
			if d == "cache hit" {
				cached++
			}
		}
		if len(last) > 0 {
			add("%d %s from %d %s", len(last), traceNoun(len(last), "answer", "answers"), len(engines), traceNoun(len(engines), "assistant", "assistants"))
			if cached > 0 {
				add("%d reused from cache", cached)
			}
		}
	case "site":
		// each step once, at its latest value (a rerun repeats them)
		last := map[string]string{}
		var order []string
		for _, e := range ev {
			var t string
			switch e.Step {
			case "inventory":
				t = strings.TrimSpace(e.Decision)
			case "fetch_evidence":
				if m := reFetched.FindStringSubmatch(e.Decision); m != nil {
					t = m[1] + " of " + m[2] + " cited pages fetched"
				}
			case "facts":
				t = strings.SplitN(e.Reason, " from", 2)[0] + " collected"
			case "crawlability":
				t = "crawlability checked"
			}
			if t == "" {
				continue
			}
			if _, ok := last[e.Step]; !ok {
				order = append(order, e.Step)
			}
			last[e.Step] = t
		}
		for _, k := range order {
			parts = append(parts, last[k])
		}
	case "source":
		seen := map[string]bool{}
		for _, e := range ev {
			if strings.HasPrefix(e.Step, "source:") {
				seen[e.Step] = true
			}
		}
		if len(seen) > 0 {
			add("%d sources read", len(seen))
		}
	case "community":
		n := ""
		for _, e := range ev {
			if m := reLeadN.FindString(e.Decision); m != "" {
				n = m
			}
		}
		if n != "" {
			add("%s community threads read", n)
		}
	case "diagnostician":
		gaps, plan := map[string]bool{}, ""
		for _, e := range ev {
			if strings.HasPrefix(e.Step, "gap:") {
				gaps[e.Step] = true
			}
			if m := rePlan.FindStringSubmatch(e.Decision); m != nil {
				plan = fmt.Sprintf("%s fixes planned for %s jobs", m[2], m[1])
			}
		}
		if len(gaps) > 0 {
			add("%d questions analysed for why competitors win", len(gaps))
		}
		if plan != "" {
			parts = append(parts, plan)
		}
	case "interviewer":
		n := ""
		for _, e := range ev {
			switch e.Step {
			case "interview":
				if m := reLeadN.FindString(strings.TrimSpace(e.Decision)); m != "" {
					n = m
				}
			case "needs":
				if nm := reNeeds.FindStringSubmatch(e.Reason); nm != nil {
					n = nm[1]
				}
			}
		}
		if n != "" {
			add("%s questions written for the expert", n)
		}
	case "writer":
		drafts := map[string]bool{}
		for _, e := range ev {
			act, _, _ := strings.Cut(e.Reason, ":")
			drafts[act] = true
		}
		add("%d drafts written", len(drafts))
	case "humanizer":
		if n, before, after, rejected := humanizeTotals(r.Fixes.Drafts); n > 0 {
			add("%d %s: %d → %d AI tells, %s rejected (would have changed a fact)", n, traceNoun(n, "draft", "drafts"), before, after, plural(rejected, "rewrite", "rewrites"))
		}
	case "checker":
		claims := map[string]int{}
		removed, rounds := 0, 0
		for _, e := range ev {
			act, _, _ := strings.Cut(e.Reason, ":")
			switch e.Step {
			case "gate":
				if m := reClaims.FindStringSubmatch(e.Reason); m != nil {
					claims[act] = atoi(m[1]) // the latest gate per draft
				}
			default:
				rounds++
				if m := reRemoved.FindStringSubmatch(e.Reason); m != nil {
					removed += atoi(m[1])
				}
			}
		}
		_ = removed
		if c := countsOf(r); c.Claims > 0 { // the same function the Overview reads: current drafts
			add("%d verified, %d removed across %d drafts", c.Claims, c.Removed, len(r.Fixes.Drafts))
		} else {
			total := 0
			for _, n := range claims {
				total += n
			}
			if total > 0 {
				add("%d claims checked across %d drafts", total, len(claims))
			}
		}
	case "executor":
		add("%d %s", len(ev), traceNoun(len(ev), "apply step", "apply steps"))
	case "human":
		// an approval or rejection stands per fix until a reset undoes it
		standing := map[string]string{} // act id -> person
		others := 0
		resets, automated := 0, 0
		names := map[string]bool{}
		for _, e := range ev {
			switch {
			case e.Stage == "fix" && e.Step == "approval":
				act := reActID.FindString(e.Reason)
				if e.Decision == "reset" {
					if _, ok := standing[act]; ok {
						delete(standing, act)
					}
					resets++
					if strings.Contains(e.Reason, "automated") {
						automated++
					}
				} else {
					standing[act] = actor(e)
				}
			case e.Stage == "flow": // repeats the fix stage's own approval line
			default:
				others++
				if a := actor(e); a != "" {
					names[a] = true
				}
			}
		}
		for _, who := range standing {
			names[who] = true
		}
		n := len(standing) + others
		var ns []string
		for x := range names {
			if x != "" {
				ns = append(ns, x)
			}
		}
		sort.Strings(ns)
		out := fmt.Sprintf("%d %s", n, traceNoun(n, "decision", "decisions"))
		if len(ns) > 0 {
			out += " by " + strings.Join(ns, ", ")
		}
		parts = append(parts, out)
		if resets > 0 {
			kind := "approval"
			if automated == resets {
				kind = "automated test approval"
			}
			parts[len(parts)-1] += fmt.Sprintf("; %d %s reset", resets, kind)
		}
	}
	if len(parts) == 0 {
		return fmt.Sprintf("%d steps", len(ev))
	}
	return strings.Join(parts, ", ")
}

// ---- audit chain ----

var auditSrc struct {
	sync.Mutex
	repo, runs string
	cache      map[string]auditResult
}

type auditResult struct {
	at     time.Time
	Status string // "intact", "broken", "none"
	N      int
	Detail string // why it is not verified, or what the check printed
}

// SetAuditSource tells the trace page where the flow binary and the runs live.
func SetAuditSource(repo, runsDir string) {
	auditSrc.Lock()
	defer auditSrc.Unlock()
	// absolute: the flag may be relative (`--repo ..`) and the check runs with another working directory
	if a, err := filepath.Abs(repo); err == nil && repo != "" {
		repo = a
	}
	if a, err := filepath.Abs(runsDir); err == nil && runsDir != "" {
		runsDir = a
	}
	auditSrc.repo, auditSrc.runs = repo, runsDir
	auditSrc.cache = map[string]auditResult{}
}

var reAuditN = regexp.MustCompile(`(\d+) record`)

// AuditStatus runs `oxanswer-flow verify-audit <run>` (the flow's own hash-chain
// check, not a copy of it) and caches the answer for ten seconds.
func AuditStatus(runID string) auditResult {
	auditSrc.Lock()
	defer auditSrc.Unlock()
	if c, ok := auditSrc.cache[runID]; ok && time.Since(c.at) < 10*time.Second {
		return c
	}
	res := auditResult{at: time.Now(), Status: "none"}
	defer func() { auditSrc.cache[runID] = res }()
	if auditSrc.repo == "" || !idRE.MatchString(runID) {
		res.Detail = "the panel does not know where the runs live"
		return res
	}
	root := auditSrc.repo
	if filepath.Base(auditSrc.runs) == "runs" {
		root = filepath.Dir(auditSrc.runs)
	}
	if _, err := os.Stat(filepath.Join(auditSrc.runs, runID, "flow", "audit.jsonl")); err != nil {
		res.Detail = "this run has no audit file (flow/audit.jsonl)"
		return res
	}
	bin := filepath.Join(auditSrc.repo, "flow", "bin", "oxanswer-flow")
	if _, err := os.Stat(bin); err != nil {
		res.Detail = "the flow binary is missing: build it with `cd flow && go build -o bin/oxanswer-flow ./cmd/oxanswer-flow`"
		return res
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "verify-audit", runID) // #nosec G204 -- fixed binary, run id validated
	cmd.Dir, cmd.Env = root, append(os.Environ(), "OXANSWER_ROOT="+root)
	out, err := cmd.CombinedOutput()
	if m := reAuditN.FindStringSubmatch(string(out)); m != nil {
		res.N = atoi(m[1])
	}
	res.Detail = scrubPaths(strings.TrimSpace(string(out)))
	switch {
	case err == nil && strings.Contains(string(out), "intact"):
		res.Status = "intact"
	case strings.Contains(string(out), "BROKEN"):
		res.Status = "broken"
	default:
		if err != nil {
			res.Detail = scrubPaths(err.Error()) + ": " + res.Detail
		}
	}
	return res
}

// auditBadge is the badge class, its text, and a title that says why a chain is not verified.
func auditBadge(runID string) (class, text, title string) {
	a := AuditStatus(runID)
	switch a.Status {
	case "intact":
		return "badge badge-green", fmt.Sprintf("Audit chain intact, %d %s", a.N, traceNoun(a.N, "entry", "entries")), "Checked by oxanswer-flow verify-audit"
	case "broken":
		return "badge badge-red", "Audit chain broken", a.Detail
	}
	return "badge", "Audit not verified", a.Detail
}

func auditIntact(runID string) bool { return AuditStatus(runID).Status == "intact" }

// auditCount is the intact chain's size for the badge ("17 entries"); its words ride in the badge title.
func auditCount(runID string) string {
	n := AuditStatus(runID).N
	return fmt.Sprintf("%d %s", n, traceNoun(n, "entry", "entries"))
}

func rosterHref(vm VM, key string) string {
	u := vm.CBase + "/trace/"
	if key != "" {
		u += "?role=" + key
	}
	return withRun(vm, u)
}

func fragHref(vm VM, key string) string {
	u := vm.Base + "/frag/trace/?run=" + vm.Run.ID
	if key != "" {
		u += "&role=" + key
	}
	return u
}

func measuredAssistants(ev []Event) string {
	seen := map[string]bool{}
	for _, e := range ev {
		if f := strings.Fields(e.Step); len(f) > 1 && f[0] == "call" {
			seen[visEngine(f[1])] = true
		}
	}
	var out []string
	for n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return strings.Join(out, ", ")
}

// laterApplyOK reports whether an apply step succeeded after e (for the same
// fix when e names one), so an old failure can be marked superseded.
func laterApplyOK(r *Run, e Event) bool {
	act := reActID.FindString(e.Reason)
	after := false
	for _, x := range r.Trace {
		if x.TS == e.TS && x.Step == e.Step && x.Decision == e.Decision && x.Reason == e.Reason {
			after = true
			continue
		}
		if !after || x.Step != "apply" {
			continue
		}
		if x.Stage == "flow" && x.Decision == "ok" && act == "" {
			return true
		}
		if x.Stage == "fix" && act != "" && reActID.FindString(x.Reason) == act && (x.Decision == "applied" || x.Decision == "ok") {
			return true
		}
	}
	return false
}

// applyBody says an apply outcome in plain words.
func applyBody(r *Run, e Event) string {
	title := liveDraft(r, e.Reason)
	var out string
	switch {
	case e.Decision == "payload_only" && strings.Contains(strings.ToLower(e.Reason), "key"):
		out = "Key missing: payload prepared for " + title + ", nothing sent."
	case e.Decision == "payload_only":
		out = "Payload prepared for " + title + " (no CMS target: it is site code, left for the owner to ship as a pull request)."
	case e.Decision == "patch_failed":
		out = "Apply stopped on " + title + ": the page changed since the draft was written, so the patch had nothing to attach to."
	case e.Decision == "failed" && strings.Contains(e.Reason, "unrecognized arguments"):
		out = "The apply step failed: it passed options the fix command does not accept (a wiring bug, since fixed)."
	case e.Decision == "failed":
		out = "The apply step failed: " + clampWords(scrubPaths(replaceIDs(r, strings.TrimSpace(strings.SplitN(e.Reason, "\n", 2)[0]))), 140) + "."
	case e.Decision == "ok":
		out = "Apply step finished."
	default:
		out = sentence("Apply: " + cleanStatus(e.Decision) + " " + replaceIDs(r, e.Reason))
	}
	if (e.Decision == "failed" || e.Decision == "patch_failed") && laterApplyOK(r, e) {
		out += " Superseded by a later success."
	}
	return out
}

// draftingBody is the one line for a run of writer, fact-check and gate passes:
// "Wrote 14 drafts and fact-checked them: 403 claims, 39 removed, $5.28". The
// final attempt reads the same function the Overview does (current drafts);
// earlier attempts count from their own trace events.
func draftingBody(r *Run, g []Event, cost float64) string {
	drafts := map[string]bool{}
	claims := map[string]int{}
	removed := 0
	hum := map[string][2]int{} // draft -> tells before, after the humanize step (latest event per draft)
	for _, x := range g {
		act, _, _ := strings.Cut(x.Reason, ":")
		if StepKind(x.Step) == "humanize" && x.Decision == "done" {
			if m := reHumDone.FindStringSubmatch(x.Reason); m != nil {
				hum[act] = [2]int{atoi(m[1]), atoi(m[2])}
			}
		}
		switch x.Step {
		case "writer":
			drafts[act] = true
		case "gate":
			drafts[act] = true
			if m := reClaims.FindStringSubmatch(x.Reason); m != nil {
				claims[act] = atoi(m[1])
			}
		case "factcheck":
			if m := reRemoved.FindStringSubmatch(x.Reason); m != nil {
				removed += atoi(m[1])
			}
		}
	}
	nClaims, nRemoved, nDrafts := 0, removed, len(drafts)
	for _, n := range claims {
		nClaims += n
	}
	if g[len(g)-1].TS >= lastDraftingTS(r) { // the attempt behind the current drafts
		if c := countsOf(r); c.Claims > 0 {
			nClaims, nRemoved, nDrafts = c.Claims, c.Removed, len(r.Fixes.Drafts)
		}
	}
	humanized := ""
	if len(hum) > 0 {
		before, after := 0, 0
		for _, h := range hum {
			before, after = before+h[0], after+h[1]
		}
		if g[len(g)-1].TS >= lastDraftingTS(r) { // the attempt behind the current drafts: tells left in the page as reviewed
			if n, b, a, _ := humanizeTotals(r.Fixes.Drafts); n > 0 {
				before, after = b, a
			}
		}
		humanized = fmt.Sprintf(", humanized them (%d → %d AI tells)", before, after)
	}
	return fmt.Sprintf("Wrote %d %s%s and fact-checked them: %d claims, %d removed.%s", nDrafts, traceNoun(nDrafts, "draft", "drafts"), humanized, nClaims, nRemoved, money(cost))
}

// lastDraftingTS is the timestamp of the newest writer, fact-check or gate event.
func lastDraftingTS(r *Run) string {
	last := ""
	for _, e := range r.Trace {
		if e.Stage == "fix" && (e.Step == "writer" || e.Step == "factcheck" || e.Step == "gate" || StepKind(e.Step) == "humanize") && e.TS > last {
			last = e.TS
		}
	}
	return last
}

// ---- the page's timeline: human decisions, then attempts newest first ----

// Attempt is one pass of the pipeline over this run.
type Attempt struct {
	Title string
	Items []components.TimelineItem
}

// TimelineView is what the Agents page lists under the roster.
type TimelineView struct {
	Human    []components.TimelineItem
	Attempts []Attempt // newest first; the first is open, the rest sit under "Earlier attempts"
}

// attemptStart marks the events that open a new pass: a workflow start or
// resume, or a long silence.
func attemptStart(prev, e Event) bool {
	if (e.Stage == "flow" && e.Step == "workflow" && (e.Decision == "started" || e.Decision == "resumed")) ||
		(e.Stage == "orchestrator" && e.Step == "resume") {
		return true
	}
	a, err1 := time.Parse(time.RFC3339, prev.TS)
	b, err2 := time.Parse(time.RFC3339, e.TS)
	return err1 == nil && err2 == nil && b.Sub(a) > 15*time.Minute
}

func timelineView(r *Run, role string) TimelineView {
	var tv TimelineView
	var human, sys []Event
	for _, e := range r.Trace {
		if role != "" && roleKey(e) != role {
			continue
		}
		switch {
		case roleKey(e) == "human" || actor(e) != "":
			if e.Stage != "flow" { // the flow's approve line repeats the fix stage's own
				human = append(human, e)
			}
		default:
			sys = append(sys, e)
		}
	}
	// a reset sits right under the approval it undoes
	var ordered []Event
	used := map[int]bool{}
	for i, e := range human {
		if used[i] {
			continue
		}
		ordered = append(ordered, e)
		if e.Step == "approval" && e.Decision != "reset" {
			act := reActID.FindString(e.Reason)
			for j := i + 1; j < len(human); j++ {
				if x := human[j]; !used[j] && x.Step == "approval" && x.Decision == "reset" && act != "" && reActID.FindString(x.Reason) == act {
					ordered, used[j] = append(ordered, x), true
				}
			}
		}
	}
	for _, e := range ordered {
		tv.Human = append(tv.Human, plainMeta(traceItem(r, []Event{e})))
	}
	// split the agents' events into attempts
	var segs [][]Event
	for i, e := range sys {
		if i == 0 || attemptStart(sys[i-1], e) {
			segs = append(segs, nil)
		}
		segs[len(segs)-1] = append(segs[len(segs)-1], e)
	}
	for i := len(segs) - 1; i >= 0; i-- {
		seg := segs[i]
		var items []components.TimelineItem
		for a := 0; a < len(seg); {
			b := a + 1
			if k := groupKey(seg[a]); k != "" {
				for b < len(seg) && groupKey(seg[b]) == k {
					b++
				}
			}
			items = append(items, traceItem(r, seg[a:b]))
			a = b
		}
		items = plainMetaSeq(items)
		title := fmt.Sprintf("Attempt of %s, %d steps", clock(seg[0].TS), len(seg))
		if i == len(segs)-1 {
			title = "Latest attempt, started " + clock(seg[0].TS)
		}
		tv.Attempts = append(tv.Attempts, Attempt{Title: title, Items: items})
	}
	return tv
}
