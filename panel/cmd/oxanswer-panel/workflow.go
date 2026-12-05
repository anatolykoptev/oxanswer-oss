package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/anatolykoptev/go-panel/components"
)

// Workflow page: the go-workflow DAG that runs OxAnswer, drawn from the flow's own
// template and the run's persisted workflow state. Nothing here is hand-listed except
// the plain-word label and the page each step id links to.

const (
	flowTemplatePath = "flow/cmd/oxanswer-flow/templates/oxanswer.json"
	flowMainPath     = "flow/cmd/oxanswer-flow/main.go"
	wfPrefixID       = "oxflow-"
	wfEventsMax      = 15

	// effective node states (words on the screen)
	wsWaiting = "waiting"
	wsRunning = "running"
	wsDone    = "done"
	wsFailed  = "failed"
	wsYou     = "waiting for you"
)

// wfPresentation is how one step id reads on the page: plain words and the page that
// shows what the step produced. The DAG itself (nodes, edges, retries, timeouts) is
// read from the template; an id missing here falls back to its title-cased id.
var wfPresentation = map[string]struct{ Label, Page, PageLabel string }{
	"measure":  {"Measure", "queries", "Queries"},
	"diagnose": {"Diagnose", "why", "Gaps"},
	"fix":      {"Write fixes", "fixes", "Fixes"},
	"approve":  {"Human approval", "fixes", "Fixes"},
	"apply":    {"Apply", "fixes", "Fixes"},

	"preflight":       {"Pre-publish check", "fixes", "Fixes"},
	"publish_approve": {"Publish approval", "fixes", "Fixes"},
	"publish":         {"Publish", "fixes", "Fixes"},
}

// ---- repo location ----

// workflowRoots is the repo root and the runs directory the panel was started with.
func workflowRoots() (root, runs string) {
	auditSrc.Lock()
	defer auditSrc.Unlock()
	runs, root = auditSrc.runs, auditSrc.repo
	if filepath.Base(runs) == "runs" {
		root = filepath.Dir(runs)
	}
	return root, runs
}

// ---- template ----

type tplStep struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind"`
	DependsOn []string `json:"depends_on"`
	Config    struct {
		Tool      string `json:"tool"`
		TimeoutMS int64  `json:"timeout_ms"`
	} `json:"config"`
	Retry struct {
		Max int `json:"max"`
	} `json:"retry"`
}

func loadTemplate(root string) ([]tplStep, error) {
	b, err := os.ReadFile(filepath.Join(root, flowTemplatePath))
	if err != nil {
		return nil, err
	}
	var t struct {
		Steps []tplStep `json:"steps"`
	}
	if err := json.Unmarshal(b, &t); err != nil {
		return nil, err
	}
	if len(t.Steps) == 0 {
		return nil, fmt.Errorf("template has no steps")
	}
	return t.Steps, nil
}

// levels is each step's column: the longest dependency path to it.
func levels(steps []tplStep) map[string]int {
	by := map[string]tplStep{}
	for _, s := range steps {
		by[s.ID] = s
	}
	memo := map[string]int{}
	var lv func(id string, depth int) int
	lv = func(id string, depth int) int {
		if v, ok := memo[id]; ok {
			return v
		}
		if depth > len(steps) { // a cycle: the engine would have refused it
			return 0
		}
		n := 0
		for _, d := range by[id].DependsOn {
			if _, ok := by[d]; ok {
				n = max(n, lv(d, depth+1)+1)
			}
		}
		memo[id] = n
		return n
	}
	for _, s := range steps {
		lv(s.ID, 0)
	}
	return memo
}

var reBudget = regexp.MustCompile(`(?m)^\s*budgetUSD\s*=\s*([0-9]+(?:\.[0-9]+)?)`)

// flowBudget is the workflow engine's budget cap, read from the flow's main.go.
func flowBudget(root string) (float64, bool) {
	b, err := os.ReadFile(filepath.Join(root, flowMainPath))
	if err != nil {
		return 0, false
	}
	m := reBudget.FindSubmatch(b)
	if m == nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(string(m[1]), 64)
	return v, err == nil
}

// ---- persisted state ----

type wfStep struct {
	ID        string          `json:"id"`
	State     string          `json:"state"`
	Result    json.RawMessage `json:"result"`
	Error     string          `json:"error"`
	Retries   int             `json:"retries"`
	StartedAt int64           `json:"started_at_ms"`
	EndedAt   int64           `json:"ended_at_ms"`
}

type wfStored struct {
	ID        string   `json:"id"`
	State     string   `json:"state"`
	Error     string   `json:"error"`
	Steps     []wfStep `json:"steps"`
	CreatedAt int64    `json:"created_at_ms"`
	UpdatedAt int64    `json:"updated_at_ms"`
	Round     int      `json:"-"`
}

func (w wfStored) step(id string) (wfStep, bool) {
	for _, s := range w.Steps {
		if s.ID == id {
			return s, true
		}
	}
	return wfStep{}, false
}

// resultText is a step result as plain text ("" when none).
func (s wfStep) resultText() string {
	var str string
	if json.Unmarshal(s.Result, &str) == nil {
		return str
	}
	return ""
}

// resultActions is the action ids an approval step passed on.
func (s wfStep) resultActions() []string {
	var r struct {
		Actions []string `json:"actions"`
	}
	_ = json.Unmarshal(s.Result, &r)
	return r.Actions
}

// loadRounds reads every round of the run's workflow: oxflow-<run> is round 1,
// oxflow-<run>-r<n> round n. Oldest first.
func loadRounds(runsDir, runID string) []wfStored {
	if runsDir == "" || !idRE.MatchString(runID) {
		return nil
	}
	files, _ := filepath.Glob(filepath.Join(runsDir, runID, "flow", "store", wfPrefixID+"*.json"))
	var out []wfStored
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		rest, ok := strings.CutPrefix(name, wfPrefixID+runID)
		if !ok {
			continue
		}
		round := 1
		if rest != "" {
			n, err := strconv.Atoi(strings.TrimPrefix(rest, "-r"))
			if !strings.HasPrefix(rest, "-r") || err != nil || n < 2 {
				continue
			}
			round = n
		}
		var w wfStored
		if !readJSON(f, &w) {
			continue
		}
		w.Round = round
		out = append(out, w)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Round < out[j].Round })
	return out
}

// ---- trace helpers ----

func eventTime(e Event) time.Time {
	t, _ := time.Parse(time.RFC3339, e.TS)
	return t
}

// resetAfter is the first approval reset in the trace that falls in (from, until).
func resetAfter(tr []Event, from, until time.Time) (Event, bool) {
	for _, e := range tr {
		if e.Stage == "fix" && e.Step == "approval" && e.Decision == "reset" {
			if t := eventTime(e); t.After(from) && (until.IsZero() || t.Before(until)) {
				return e, true
			}
		}
	}
	return Event{}, false
}

var reOrchStage = regexp.MustCompile(`^\S+`)

// eventStepID says which workflow step a trace event belongs to ("" = none).
func eventStepID(e Event, nodes []tplStep) string {
	approval, first := "", ""
	for i, n := range nodes {
		if i == 0 {
			first = n.ID
		}
		if n.Kind == "approval" && approval == "" { // the first gate is the fixes approval; publish_approve is matched by name below
			approval = n.ID
		}
	}
	switch e.Stage {
	case "flow":
		switch e.Step {
		case "workflow":
			// the Agents sentence builder words every workflow event "Pipeline started", so only
			// the start event, which that wording fits, is scoped to a stage
			if e.Decision == "started" {
				return first
			}
			return ""
		}
		return e.Step
	case "fix":
		switch e.Step {
		case "approval":
			return approval
		case "apply":
			return "apply"
		case "preflight":
			return "preflight"
		case "publish":
			return "publish"
		}
		return "fix"
	case "human":
		switch {
		case strings.Contains(e.Step, "publish"):
			return "publish_approve"
		case strings.Contains(e.Step, "apply"):
			return "apply"
		case strings.Contains(e.Step, "approv"), strings.Contains(e.Step, "reject"):
			return approval
		}
		return ""
	case "measure", "diagnose":
		return e.Stage
	case "orchestrator":
		d := strings.Fields(e.Decision)
		switch e.Step {
		case "stage_start", "stage_skip", "stage_stale":
			if len(d) > 1 {
				return d[1]
			}
		case "stage_done", "stage_failed":
			if len(d) > 0 {
				return reOrchStage.FindString(d[0])
			}
		}
	}
	return ""
}

// ---- view model ----

type wfNode struct {
	ID, Label, Kind string
	Level           int
	Gate            bool
	State           string
	Active, Sel     bool
	Facts           []wfFact // facts under the name, in reading order
	Produced        string
	Href, HrefLabel string
	ShowHref        bool   // the step produced something: its page link is worth showing
	GateTitle       string // the gate's honesty sentence, carried by the gate icon
	Note            string // the reason a step waits again
	Pick            string // hx-get URL, the push URL
	PickURL         string
}

// wfFact is one line under a node's name: an icon and a short value, the old words in Title.
// Icon "" is a plain sentence; Text "" is an icon alone (Title is its label).
type wfFact struct {
	Icon        IconName
	Text, Title string
}

type wfRound struct {
	N    int
	Text string
	Chip components.TimelineChip
}

// wfGuarantee is one fact of "what the workflow guarantees": icon, label, value, detail in Title.
type wfGuarantee struct {
	Icon                IconName
	Label, Value, Title string
}

type wfGate struct {
	Show   bool
	Drafts int
	Href   string
}

type WorkflowView struct {
	Err          string
	Started      bool // a workflow is stored for this run
	WFID         string
	Status       string
	Running      bool
	Cols         [][]wfNode
	ActiveCol    int
	Rounds       []wfRound
	Gate         wfGate
	Guarantees   []wfGuarantee
	Sel          string
	SelLabel     string
	Events       []components.TimelineItem
	NEvents      int // events of the stage itself (Events also holds earlier-round lines)
	EventsCapped bool
	PollURL      string
}

// HasActive says a node is working or waiting for a person (the caret points at it).
func (v WorkflowView) HasActive() bool {
	for _, c := range v.Cols {
		for _, n := range c {
			if n.Active {
				return true
			}
		}
	}
	return false
}

func duration(ms int64) string {
	switch {
	case ms < 1000:
		return "under 1 s"
	case ms < 60_000:
		return fmt.Sprintf("%d s", ms/1000)
	case ms < 3_600_000:
		return fmt.Sprintf("%d min %d s", ms/60_000, ms/1000%60)
	}
	return fmt.Sprintf("%d h %d min", ms/3_600_000, ms/60_000%60)
}

// durShort is a duration for a fact line: "<1 s" where duration says "under 1 s".
func durShort(ms int64) string {
	if ms < 1000 {
		return "<1 s"
	}
	return duration(ms)
}

func wfClock(ms int64) string { return time.UnixMilli(ms).Local().Format("15:04:05") }

// wfTimeFacts is when a step ran and how long it took (or has waited): clock and timer facts.
func wfTimeFacts(st wfStep, gate bool) []wfFact {
	if st.EndedAt >= st.StartedAt {
		took := "Took "
		if gate {
			took = "Waited "
		}
		at := wfClock(st.StartedAt)
		if e := wfClock(st.EndedAt); e != at {
			at += "–" + e
		}
		return []wfFact{
			{Icon: IcClock, Text: at, Title: wfStamp(st.StartedAt) + " to " + wfClock(st.EndedAt)},
			{Icon: IcTimer, Text: durShort(st.EndedAt - st.StartedAt), Title: took + duration(st.EndedAt-st.StartedAt)},
		}
	}
	ago := time.Since(time.UnixMilli(st.StartedAt)).Milliseconds()
	return []wfFact{
		{Icon: IcClock, Text: wfClock(st.StartedAt), Title: "Since " + wfStamp(st.StartedAt)},
		{Icon: IcTimer, Text: durShort(ago), Title: "For " + duration(ago)},
	}
}

func timeoutText(ms int64) string {
	switch {
	case ms <= 0:
		return "no timeout"
	case ms%60_000 == 0:
		return fmt.Sprintf("%d min", ms/60_000)
	}
	return fmt.Sprintf("%d s", ms/1000)
}

func wfStamp(ms int64) string { return time.UnixMilli(ms).Local().Format("Jan 2, 15:04:05") }

// approvalVerdict says whether the approval the workflow recorded still stands: the
// drafts it passed on are approved in fixes.json, or someone reset them.
type approvalVerdict struct {
	Stands    bool
	By        []string
	Titles    []string
	Reset     bool // a reset event follows the approval
	Automated bool // the reset event says the approval was an automated test
}

func verdictOf(r *Run, actions []string, approvedAt time.Time, until time.Time) approvalVerdict {
	var v approvalVerdict
	names := map[string]bool{}
	for _, d := range r.Fixes.Drafts {
		for _, a := range actions {
			if d.ActionID == a && d.Approval.State == "approved" {
				v.Stands = true
				v.Titles = append(v.Titles, d.Title)
				if d.Approval.By != "" {
					names[d.Approval.By] = true
				}
			}
		}
	}
	for n := range names {
		v.By = append(v.By, n)
	}
	sort.Strings(v.By)
	if ev, ok := resetAfter(r.Trace, approvedAt, until); ok {
		v.Reset = true
		v.Automated = strings.Contains(strings.ToLower(ev.Reason), "automated")
	}
	return v
}

func wfCount(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

func oneOrMany(s []string) string { return strings.Join(s, ", ") }

// notStandingText is the approve node's line when the recorded approval no longer counts.
func notStandingText(v approvalVerdict, actions []string) string {
	switch {
	case v.Reset && v.Automated:
		return "Automated test approval, reset; no person has approved yet"
	case v.Reset:
		return "Approval reset; no person has approved yet"
	}
	return "The recorded approval of " + oneOrMany(actions) + " no longer stands: the draft is pending again"
}

// BuildWorkflow assembles the page from the template, the stored rounds and the run.
func BuildWorkflow(vm VM, sel string) WorkflowView {
	root, runs := workflowRoots()
	var v WorkflowView
	if root == "" {
		v.Err = "The panel does not know where the flow lives."
		return v
	}
	steps, err := loadTemplate(root)
	if err != nil {
		v.Err = "The workflow template could not be read: " + err.Error()
		return v
	}
	r := vm.Run
	rounds := loadRounds(runs, r.ID)
	var wf wfStored
	if len(rounds) > 0 {
		wf = rounds[len(rounds)-1]
		v.Started = true
		v.WFID = wf.ID
	}
	live := liveOf(r.ID)
	lv := levels(steps)
	counts := countsOf(r)

	nodes := make([]wfNode, len(steps))
	byID := map[string]int{}
	reopened := false
	for i, ts := range steps {
		byID[ts.ID] = i
		pres, ok := wfPresentation[ts.ID]
		if !ok {
			pres.Label = strings.ToUpper(ts.ID[:1]) + ts.ID[1:]
		}
		n := wfNode{ID: ts.ID, Label: pres.Label, Kind: ts.Kind, Level: lv[ts.ID], Gate: ts.Kind == "approval", State: wsWaiting}
		if pres.Page != "" {
			n.Href, n.HrefLabel = withRun(vm, vm.CBase+"/"+pres.Page+"/"), pres.PageLabel
		}
		st, have := wf.step(ts.ID)
		if have {
			switch st.State {
			case "completed", "skipped":
				n.State = wsDone
			case "running":
				n.State = wsRunning
			case "failed", "dead_lettered":
				n.State = wsFailed
			}
		}
		// facts: when, how long, retries, timeout
		if n.Gate {
			n.GateTitle = "A person decides here; the agent cannot pass it."
		}
		if have && st.StartedAt > 0 {
			n.Facts = append(n.Facts, wfTimeFacts(st, n.Gate)...)
		}
		// absence is shown by no icon: a step without retries or a timeout has no such fact
		if ts.Kind != "approval" && ts.Retry.Max > 0 {
			n.Facts = append(n.Facts, wfFact{Icon: IcRepeat, Text: fmt.Sprintf("%d/%d", st.Retries, ts.Retry.Max), Title: fmt.Sprintf("Retries used: %d of %d", st.Retries, ts.Retry.Max)})
		}
		if ts.Kind != "approval" && ts.Config.TimeoutMS > 0 {
			n.Facts = append(n.Facts, wfFact{Icon: IcHourglass, Text: timeoutText(ts.Config.TimeoutMS), Title: "Timeout " + timeoutText(ts.Config.TimeoutMS)})
		}
		if have && strings.HasPrefix(st.resultText(), "skipped:") {
			n.Facts = append(n.Facts, wfFact{Icon: IcRecycle, Title: "Saved output reused, nothing re-run"})
		}
		if have && st.Error != "" && n.State == wsFailed {
			n.Facts = append(n.Facts, wfFact{Text: "Error: " + clampWords(strings.SplitN(st.Error, "\n", 2)[0], 140)})
		}
		n.Pick = fmt.Sprintf("%s/frag/workflow/?run=%s&step=%s", vm.Base, url.QueryEscape(r.ID), url.QueryEscape(ts.ID))
		n.PickURL = withRun(vm, vm.CBase+"/workflow/") + stepQuery(vm, ts.ID)
		// what the step produced
		switch ts.ID {
		case "measure":
			if r.HasVis {
				n.Produced = fmt.Sprintf("%s collected; %s named in %d of them", wfCount(r.Vis.Overall.Total, "answer", "answers"), r.Brief.Business.Name, r.Vis.Overall.Named)
			}
		case "diagnose":
			if r.HasDiag {
				n.Produced = fmt.Sprintf("%s, %s planned", wfCount(len(r.Diag.Gaps), "gap", "gaps"), wfCount(len(r.Diag.Actions), "fix", "fixes"))
			}
		case "fix":
			if len(r.Fixes.Drafts) > 0 {
				n.Produced = fmt.Sprintf("%s: %d ready, %d need facts", wfCount(len(r.Fixes.Drafts), "draft", "drafts"), counts.Ready, counts.NeedsFacts)
			}
			// the humanize pass is a sub-step of this node (writer, humanize, fact-check run inside one tool call)
			if hn, before, after, rejected := humanizeTotals(r.Fixes.Drafts); hn > 0 {
				n.Facts = append(n.Facts, wfFact{Text: fmt.Sprintf("Inside: write, humanize, fact-check. Humanizer: %d → %d AI tells in %s, %s rejected", before, after, wfCount(hn, "draft", "drafts"), plural(rejected, "rewrite", "rewrites"))})
			}
		case "apply":
			if aw, ap := r.applyNow(); aw+ap > 0 {
				n.Produced = applyLabel(aw, ap)
			} else if t := cleanStatus(st.resultText()); t != "" {
				n.Produced = sentence(t)
			}
		}
		nodes[i] = n
	}

	// the approval gate, and what depends on it
	firstGate := ""
	for i, ts := range steps {
		if ts.Kind != "approval" {
			continue
		}
		if firstGate == "" {
			firstGate = ts.ID
		} else { // a later gate (publish_approve) is a person's click on one CMS draft, not the fixes approval
			publishGateNode(&nodes[i], wf, ts.ID)
			continue
		}
		n := &nodes[i]
		st, have := wf.step(ts.ID)
		actions := st.resultActions()
		wfParked := wf.State == "waiting_approval"
		switch {
		case have && st.State == "completed":
			from := time.UnixMilli(st.EndedAt)
			ver := verdictOf(r, actions, from, time.Time{})
			if ver.Stands {
				n.Produced = "Approved by " + oneOrMany(ver.By) + ": " + oneOrMany(titlesQuoted(ver.Titles))
			} else {
				n.State, reopened = wsYou, true
				if counts.ReadyUnapproved == 0 { // the gate is open but there is nothing to decide on
					n.State = wsWaiting
					n.Facts = append(n.Facts, wfFact{Text: fmt.Sprintf("Nothing to approve yet: %s", wfCount(counts.NeedsFacts, "draft needs facts", "drafts need facts"))})
				}
				n.Produced = notStandingText(ver, actions)
				n.GateTitle = "A person decides here; the agent cannot pass it. A new approval round opens the gate."
			}
		case have && wfParked && st.State != "failed":
			n.State = wsYou
		case have && wf.State == "cancelled":
			n.State = wsFailed
			n.Produced = "Rejected at the gate"
		}
		if n.State == wsYou {
			v.Gate = wfGate{Show: counts.ReadyUnapproved > 0, Drafts: counts.ReadyUnapproved, Href: n.Href}
		}
		if n.Produced == "" && n.State == wsDone {
			n.Produced = "Passed " + oneOrMany(actions)
		}
		// everything after a reopened gate waits again
		if reopened {
			for j := range nodes {
				if j == i {
					continue
				}
				for _, d := range steps[j].DependsOn {
					if d == ts.ID {
						after := &nodes[j]
						if after.State == wsDone || after.State == wsFailed {
							if after.Produced != "" {
								after.Note = "Ran once on the earlier approval: " + after.Produced
							}
							after.Produced = ""
							after.State = wsWaiting
							after.Facts = []wfFact{{Text: "Waits for a person's approval"}}
						}
					}
				}
			}
		}
	}
	for i := range nodes { // a link to a page the step has not filled yet is noise
		nodes[i].ShowHref = nodes[i].Href != "" && (nodes[i].Produced != "" || nodes[i].State == wsDone)
	}

	// the active node: the first one working or waiting for a person
	active := ""
	for i := range nodes {
		if nodes[i].State == wsRunning || nodes[i].State == wsYou {
			active = nodes[i].ID
			nodes[i].Active = true
			break
		}
	}
	// selection: asked-for step, else the active one, else the last with events
	evs := map[string][]Event{}
	for _, e := range r.Trace {
		if id := eventStepID(e, steps); id != "" {
			evs[id] = append(evs[id], e)
		}
	}
	if _, ok := byID[sel]; !ok {
		sel = active
	}
	if sel == "" {
		for i := len(nodes) - 1; i >= 0; i-- {
			if len(evs[nodes[i].ID]) > 0 {
				sel = nodes[i].ID
				break
			}
		}
	}
	if sel == "" {
		sel = nodes[0].ID
	}
	v.Sel, v.SelLabel = sel, nodes[byID[sel]].Label
	nodes[byID[sel]].Sel = true

	maxLv := 0
	for _, n := range nodes {
		maxLv = max(maxLv, n.Level)
	}
	v.Cols = make([][]wfNode, maxLv+1)
	for _, n := range nodes {
		v.Cols[n.Level] = append(v.Cols[n.Level], n)
		if n.Active {
			v.ActiveCol = n.Level
		}
	}

	// the events of the selected stage, as the Agents page words them
	cp := *r
	cp.Trace = evs[sel]
	var earlier []components.TimelineItem
	if steps[byID[sel]].Kind == "approval" && len(rounds) > 1 && v.Started {
		// a gate's events default to the current round; each earlier round is one line on how its gate ended
		cut := time.UnixMilli(wf.CreatedAt)
		cp.Trace = nil
		for _, e := range evs[sel] {
			if t, err := time.Parse(time.RFC3339, e.TS); err != nil || !t.Before(cut) {
				cp.Trace = append(cp.Trace, e)
			}
		}
		for i := range rounds {
			if rounds[i].Round < wf.Round {
				// a Note: go-panel draws a Status item as From/To chips only and never prints its Body
				earlier = append(earlier, components.TimelineItem{Kind: components.TimelineNote, Body: fmt.Sprintf("Round %d: %s", rounds[i].Round, roundText(r, rounds, i, steps))})
			}
		}
	}
	v.Events = append(earlier, timelineItems(&cp, "", wfEventsMax)...)
	v.NEvents = len(v.Events) - len(earlier)
	v.EventsCapped = v.NEvents == wfEventsMax

	// state of the workflow in words, and whether to poll
	switch {
	case !v.Started && live.Running:
		v.Status, v.Running = "Starting.", true
	case !v.Started:
		v.Status = "No workflow was recorded for this check."
	default:
		switch wf.State {
		case "running", "pending":
			v.Status, v.Running = "Running.", wf.State == "running" || live.Running
		case "waiting_approval":
			v.Status = "Stopped at approval gate"
		case "completed":
			v.Status = "Finished."
			if reopened {
				v.Status = "Finished once; the gate is open again because its approval does not stand."
			}
		case "failed":
			v.Status = "Failed: " + clampWords(strings.SplitN(wf.Error, "\n", 2)[0], 160)
		case "cancelled":
			v.Status = "Rejected at the gate."
		default:
			v.Status = sentence(cleanStatus(wf.State))
		}
		if len(rounds) > 1 {
			v.Status = strings.TrimSuffix(v.Status, ".") + fmt.Sprintf(" · round %d", wf.Round)
		}
	}
	if v.Running {
		v.PollURL = fmt.Sprintf("%s/frag/workflow/?run=%s&step=%s", vm.Base, url.QueryEscape(r.ID), url.QueryEscape(v.Sel))
	}

	// earlier rounds, read from the store
	if len(rounds) > 1 {
		for i, w := range rounds {
			v.Rounds = append(v.Rounds, wfRound{N: w.Round, Text: roundText(r, rounds, i, steps), Chip: roundChip(r, rounds, i, steps)})
		}
	}

	// the guarantees, as facts of this run
	skipped, tools := 0, 0
	for _, ts := range steps {
		if ts.Kind == "tool" && ts.Config.Tool != "apply" {
			tools++
			if st, ok := wf.step(ts.ID); ok && strings.HasPrefix(st.resultText(), "skipped:") {
				skipped++
			}
		}
	}
	g := []wfGuarantee{{Icon: IcLifeBuoy, Label: "Recovery", Value: "Resumes after a crash", Title: fmt.Sprintf("store: runs/%s/flow/store", r.ID)}}
	if v.Started {
		g = append(g, wfGuarantee{Icon: IcWorkflow, Label: "Scope", Value: "One workflow per run", Title: "id " + wfPrefixID + r.ID})
		g = append(g, wfGuarantee{Icon: IcRecycle, Label: "No repeat spend", Value: fmt.Sprintf("%d of %d stages reused", skipped, tools), Title: "Stages with saved output are skipped, so there is no repeat spend"})
	}
	if b, ok := flowBudget(root); ok {
		g = append(g, wfGuarantee{Label: "Budget cap", Value: fmt.Sprintf("$%.2f", b), Title: "Budget cap on the workflow engine; stage spend is traced from the ledger"})
	}
	switch a := AuditStatus(r.ID); a.Status {
	case "intact":
		g = append(g, wfGuarantee{Icon: IcShieldCheck, Label: "Audit chain", Value: fmt.Sprintf("%d entries, intact", a.N), Title: "Every step is in the audit chain"})
	case "broken":
		g = append(g, wfGuarantee{Icon: IcCircleX, Label: "Audit chain", Value: "broken", Title: "A record was edited or removed"})
	}
	v.Guarantees = g
	return v
}

func titlesQuoted(ts []string) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = "\"" + t + "\""
	}
	return out
}

func stepQuery(vm VM, id string) string {
	sep := "?"
	if !vm.Latest {
		sep = "&"
	}
	return sep + "step=" + url.QueryEscape(id)
}

// roundText is one earlier round in a sentence: how its gate ended.
func roundText(r *Run, rounds []wfStored, i int, steps []tplStep) string {
	t, _ := roundOf(r, rounds, i, steps)
	return t
}

// roundChip is the state chip of a round in the rounds timeline.
func roundChip(r *Run, rounds []wfStored, i int, steps []tplStep) components.TimelineChip {
	switch _, st := roundOf(r, rounds, i, steps); st {
	case "approved":
		return components.TimelineChip{Label: "Approved", Tone: components.ToneGreen}
	case "rejected":
		return components.TimelineChip{Label: "Rejected", Tone: components.ToneRed}
	case "waiting":
		return components.TimelineChip{Label: "Waiting", Tone: components.ToneBlue}
	case "reset":
		return components.TimelineChip{Label: "Reset"}
	case "superseded":
		return components.TimelineChip{Label: "Superseded"}
	default:
		return components.TimelineChip{Label: sentence(strings.TrimSuffix(roundWorkflowState(rounds[i]), "."))}
	}
}

func roundWorkflowState(w wfStored) string { return cleanStatus(w.State) }

// roundOf is the round's sentence and a closed state word for its chip.
func roundOf(r *Run, rounds []wfStored, i int, steps []tplStep) (text, state string) {
	w := rounds[i]
	gate := ""
	for _, ts := range steps {
		if ts.Kind == "approval" && gate == "" { // the fixes approval; the publish gate has its own text
			gate = ts.ID
		}
	}
	st, ok := w.step(gate)
	if !ok {
		return "workflow " + cleanStatus(w.State), ""
	}
	switch {
	case st.State == "completed":
		var until time.Time
		if i+1 < len(rounds) {
			until = time.UnixMilli(rounds[i+1].CreatedAt)
		}
		actions := st.resultActions()
		ver := verdictOf(r, actions, time.UnixMilli(st.EndedAt), until)
		switch {
		case ver.Reset && ver.Automated:
			return "automated test approval, reset", "reset"
		case ver.Reset:
			return "approval of " + oneOrMany(actions) + ", reset", "reset"
		case i+1 < len(rounds):
			return "approval of " + oneOrMany(actions) + " no longer stands", "superseded"
		case ver.Stands:
			return "approved by " + oneOrMany(ver.By) + ": " + oneOrMany(actions), "approved"
		}
		return "approval of " + oneOrMany(actions) + " no longer stands", "superseded"
	case w.State == "cancelled":
		return "rejected at the gate", "rejected"
	case w.State == "waiting_approval":
		return "waiting for a person", "waiting"
	}
	return "workflow " + cleanStatus(w.State), ""
}

// fragWorkflow is GET /admin/frag/workflow/?run=&step=: the chain, with the guarantees,
// round history and the stage's events replaced out of band.
func (s *server) fragWorkflow(w http.ResponseWriter, r *http.Request) {
	vm, ok := s.vm(r, r.URL.Query().Get("run"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	vm.Page = "workflow"
	view := BuildWorkflow(vm, r.URL.Query().Get("step"))
	s.render(w, r, WorkflowChain(vm, view), WorkflowGate(vm, view, true), WorkflowAside(vm, view, true))
}

// publishGateNode words the publish gate: waiting for a person, who published what, or closed.
func publishGateNode(n *wfNode, wf wfStored, id string) {
	st, have := wf.step(id)
	var r struct {
		Actions []string `json:"actions"`
		By      string   `json:"by"`
	}
	_ = json.Unmarshal(st.Result, &r)
	switch {
	case have && st.State == "completed" && r.By != "":
		n.Produced = "Approved by " + r.By + ": " + oneOrMany(r.Actions)
	case have && wf.State == "waiting_approval" && st.State == "pending" && wf.stepDone("preflight"):
		n.State = wsYou
		n.Facts = append(n.Facts, wfFact{Text: "A CMS draft to publish, after the checklist and the dry-run diff"})
	case have && wf.State == "cancelled" && st.State != "completed":
		n.Produced = "Closed without publishing"
	}
}

func (w wfStored) stepDone(id string) bool {
	s, ok := w.step(id)
	return ok && s.State == "completed"
}
