package main

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/anatolykoptev/go-panel/components"
)

// Reliability page: how often the agents' steps work, how they fail, and how
// good the fact-check is. Every count is read from runs/*/trace.jsonl, runs/*/fixes.json
// and eval/*.json when the page is requested; nothing here is a hand-typed number.

// ---- decision classes: the ONE mapping table ----

type decisionClass string

const (
	clsOK           decisionClass = "ok"
	clsFailed       decisionClass = "failed"
	clsSkipped      decisionClass = "skipped"
	clsHuman        decisionClass = "human"
	clsInfo         decisionClass = "info"
	clsUnclassified decisionClass = "unclassified"
)

// classOrder is the order classes are listed in.
var classOrder = []decisionClass{clsOK, clsFailed, clsSkipped, clsHuman, clsInfo, clsUnclassified}

// decisionRule maps one decision value of one step kind to a class. Decisions
// are partly free text ("ok https://...", "3 jobs, 8 actions"), so a rule matches
// by pattern. A rule that names a Reason pattern needs that too.
type decisionRule struct {
	Stage    string
	KindName string         // the step kind (a pattern): the step's first word up to ":"
	Kind     *regexp.Regexp // KindName anchored
	Decision *regexp.Regexp
	Reason   *regexp.Regexp // nil: any reason
	Class    decisionClass
	Group    string // the kind this rule counts under when it differs from the step kind (one step with two outcomes)
	Retry    bool   // the event is a re-attempt by design (a rewrite round)
	Label    string // how the decision value reads in the inventory
}

func rule(stage, kind, decision string, class decisionClass, label string) decisionRule {
	return decisionRule{Stage: stage, KindName: kind, Kind: regexp.MustCompile("^(?:" + kind + ")$"), Decision: regexp.MustCompile(decision), Class: class, Label: label}
}

func (r decisionRule) withReason(re string) decisionRule {
	r.Reason = regexp.MustCompile(re)
	return r
}

func (r decisionRule) retry() decisionRule { r.Retry = true; return r }

func (r decisionRule) group(g string) decisionRule { r.Group = g; return r }

// decisionRules is read top to bottom, first match wins. An event no rule
// matches is "unclassified": it is shown as such on the page and never counted as ok.
var decisionRules = []decisionRule{
	rule("measure", "start", `^measure$`, clsInfo, "measure"),
	rule("measure", "call", `^paid call$`, clsOK, "paid call"),
	rule("measure", "call", `^cache hit$`, clsInfo, "cache hit (a stored answer reused, no model call)"),
	rule("measure", "call", `^skip$`, clsFailed, "skip, reason starts with error").withReason(`^error `),
	rule("measure", "call", `^skip$`, clsSkipped, "skip"),
	rule("measure", "aggregate", `^write visibility\.json$`, clsInfo, "write visibility.json (stage total)"),
	rule("measure", "reaggregate", `^rewrite visibility\.json$`, clsOK, "rewrite visibility.json"),

	rule("diagnose", "crawlability", `^robots: `, clsOK, "robots: N AI bots blocked"),
	rule("diagnose", "inventory", `^\d+ target pages inventoried$`, clsOK, "N target pages inventoried"),
	rule("diagnose", "select_queries", `^\d+ of \d+ queries analysed`, clsOK, "N of M queries analysed"),
	rule("diagnose", "fetch_evidence", `^\d+/\d+ cited/competitor pages fetched$`, clsInfo, "N/M pages fetched (roll-up of the fetch events)"),
	rule("diagnose", "fetch", `^ok `, clsOK, "ok <url>"),
	rule("diagnose", "fetch", `^FAILED `, clsFailed, "FAILED <url>"),
	rule("diagnose", "gap", `^coverage=`, clsOK, "coverage=<level> job=<job>"),
	rule("diagnose", "provenance", `^\d+ quote\(s\) rejected$`, clsFailed, "N quote(s) rejected"),
	rule("diagnose", "plan", `^\d+ jobs, \d+ actions`, clsOK, "N jobs, M actions"),
	rule("diagnose", "source", `^\w+ worth_it=`, clsOK, "<kind> worth_it=<level> target_listed=<state>"),
	rule("diagnose", "sources", `^failed$`, clsFailed, "failed"),
	rule("diagnose", "sources", `^\d+ third-party sources assessed`, clsOK, "N third-party sources assessed"),
	rule("diagnose", "community", `^\d+ Reddit thread`, clsOK, "N Reddit thread(s) read"),
	rule("diagnose", "interview", `^\d+ questions for the expert$`, clsOK, "N questions for the expert"),
	rule("diagnose", "done", `^diagnosis\.json written$`, clsInfo, "diagnosis.json written (stage total)"),

	rule("fix", "facts", `^built$`, clsOK, "built"),
	rule("fix", "plan", `^start$`, clsInfo, "start"),
	rule("fix", "writer", `^drafted$`, clsOK, "drafted"),
	rule("fix", "humanize", `^rewrote$`, clsOK, "rewrote (a paragraph with fewer AI tells, facts identical)"),
	rule("fix", "humanize", `^rejected$`, clsFailed, "rejected (the rewrite would have changed a fact; original kept)"),
	rule("fix", "humanize", `^kept$`, clsSkipped, "kept (no usable rewrite; original kept)"),
	rule("fix", "humanize", `^skipped$`, clsSkipped, "skipped (humanizer rules not found)"),
	rule("fix", "humanize", `^failed$`, clsFailed, "failed (the model call failed or the page-level fact check differed)"),
	rule("fix", "humanize", `^done$`, clsInfo, "done (draft total)"),
	rule("fix", "factcheck", `^round0$`, clsOK, "round0 (first check)"),
	rule("fix", "factcheck", `^round[1-9]\d*$`, clsOK, "round1, round2 (check after a rewrite)").retry(),
	rule("fix", "factcheck", `^drop$`, clsFailed, "drop (sentences removed that stayed unverified)"),
	rule("fix", "gate", `^ready$`, clsOK, "ready"),
	rule("fix", "gate", `^needs_facts$`, clsHuman, "needs_facts (waits for the owner's facts)"),
	rule("fix", "gate", `^blocked$`, clsFailed, "blocked"),
	rule("fix", "needs", `^written$`, clsOK, "written"),
	rule("fix", "fix", `^done$`, clsInfo, "done (stage total)"),
	rule("fix", "approval", `^(approved|reset)$`, clsHuman, "approved, reset"),
	rule("fix", "apply", `^drafted$`, clsOK, "drafted"),
	rule("fix", "apply", `^payload_only$`, clsSkipped, "payload_only (site code, not CMS content)"),
	rule("fix", "apply", `^(patch_failed|credential_missing|failed)$`, clsFailed, "patch_failed, credential_missing, failed"),

	rule("flow", "workflow", `^(started|resumed)$`, clsInfo, "started, resumed"),
	rule("flow", "workflow", `^round opened$`, clsHuman, "round opened (an operator opens a new approval round)"),
	rule("flow", "workflow", `^waiting_approval$`, clsHuman, "waiting_approval"),
	rule("flow", "workflow", `^completed$`, clsOK, "completed"),
	rule("flow", "workflow", `^failed$`, clsFailed, "failed"),
	rule("flow", "measure|diagnose|fix", `^skipped$`, clsSkipped, "skipped"),
	rule("flow", "approve", `^approved$`, clsHuman, "approved"),
	rule("flow", "apply", `^ok$`, clsOK, "ok"),
	rule("flow", "apply", `^failed$`, clsFailed, "failed"),

	rule("orchestrator", "resume", `^resume `, clsInfo, "resume <run>"),
	rule("orchestrator", "stage_skip", `^skip \w+$`, clsSkipped, "skip <stage>"),
	rule("orchestrator", "stage_start", `^run \w+$`, clsInfo, "run <stage>"),
	rule("orchestrator", "stage_done", `^\w+ done$`, clsOK, "<stage> done").group("stage run"),
	rule("orchestrator", "stage_failed", `^(stop before \w+|\w+ failed)$`, clsFailed, "<stage> failed, stop before <stage>").group("stage run"),
	rule("orchestrator", "stage_stale", `^rerun \w+$`, clsInfo, "rerun <stage>"),
	rule("orchestrator", "pipeline_done", `^\d+ drafts, \d+ waiting for a human$`, clsInfo, "N drafts, M waiting for a human"),
}

// kindOf is the kind an event counts under: its rule's group, else the step kind.
func kindOf(e Event, rule int) string {
	if rule >= 0 && decisionRules[rule].Group != "" {
		return decisionRules[rule].Group
	}
	return StepKind(e.Step)
}

// hasPassRule says whether the table has an ok rule for the kind: a kind with none logs
// only its failures, so a success rate for it would be 0% by construction.
func hasPassRule(stage, kind string) bool {
	for _, r := range decisionRules {
		if r.Class == clsOK && r.Stage == stage && (r.Group == kind || (r.Group == "" && r.Kind.MatchString(kind))) {
			return true
		}
	}
	return false
}

// classify returns the class of an event and the index of the rule that decided it (-1: none).
func classify(e Event) (decisionClass, int) {
	kind := StepKind(e.Step)
	for i, r := range decisionRules {
		if r.Stage == e.Stage && r.Kind.MatchString(kind) && r.Decision.MatchString(e.Decision) &&
			(r.Reason == nil || r.Reason.MatchString(e.Reason)) {
			return r.Class, i
		}
	}
	return clsUnclassified, -1
}

// ---- failure causes: ONE ordered rule list over the failure's text ----

type causeRule struct {
	Label string
	RE    *regexp.Regexp
}

func cause(label, re string) causeRule {
	return causeRule{Label: label, RE: regexp.MustCompile("(?i)" + re)}
}

// causeRules is read top to bottom over "decision reason" of a failed event; the first match wins.
// A failure no rule matches is listed as "other" with its examples.
var causeRules = []causeRule{
	cause("Credential missing", `credential_missing|credentials? (is |are )?missing|no credentials`),
	cause("Timeout", `timed? ?out|timeout|deadline exceeded`),
	cause("CLI usage error", `usage: |unrecognized arguments|exit status 2`),
	cause("Patch anchor not found", `anchor not found`),
	cause("Quote not found on the page", `not found verbatim`),
	cause("Model output invalid", `max_tokens|ThinkingBlock|JSONDecodeError|invalid (json|output)`),
	cause("Page fetch blocked", `HTTP (401|403|429)|robots\.txt|captcha`),
	cause("Page unavailable", `HTTP (404|410|5\d\d)|unavailable|connection (refused|reset)|could not resolve`),
	cause("Parse error", `parse error|failed to parse|cannot parse|ParseError`),
	cause("Claim not supported by the facts, removed", `unverified`),
	cause("Budget cap reached", `budget .* reached`),
	cause("Exception in agent code", `StopIteration|Traceback|AttributeError|TypeError|KeyError|RuntimeError`),
	cause("Stopped by an earlier failure", `^\S+ after approval$`),
}

const causeOther = "Other, not matched by any rule"

// causeOf is the cause label of a failed event.
func causeOf(e Event) string {
	text := e.Decision + " " + e.Reason
	for _, c := range causeRules {
		if c.RE.MatchString(text) {
			return c.Label
		}
	}
	return causeOther
}

// ---- retries ----

var (
	reURL       = regexp.MustCompile(`https?://\S+`)
	reAct       = regexp.MustCompile(`act-\d+`)
	reStageWord = regexp.MustCompile(`\b(measure|diagnose|fix)\b`)
)

// subjectOf names what an event is about, so a later event on the same subject
// after a failure reads as a retry: the page of a fetch, the draft of a fix
// step, the stage of an orchestrator event, else the step itself.
func subjectOf(e Event) string {
	switch e.Stage {
	case "orchestrator":
		if m := reStageWord.FindString(e.Decision); m != "" {
			return m
		}
	case "fix":
		if m := reAct.FindString(e.Reason); m != "" {
			return m
		}
	case "diagnose":
		if u := reURL.FindString(e.Decision); u != "" {
			return u
		}
	}
	return e.Step
}

// ---- the report ----

// relEvent is one trace event with its class, in run order.
type relEvent struct {
	RunID string
	Slug  string // the run's company in the URL; "" when the brief is unreadable
	Event Event
	Class decisionClass
	Rule  int
	Retry bool
	Kind  string
}

// kindStats is one row of the stage table.
type kindStats struct {
	Stage, Kind                       string
	Attempts, OK, Failed, Retries     int
	FirstTry                          int
	Rate, Lo, Hi                      float64
	Median, P90                       time.Duration
	Timed                             int
	CostPerSuccess                    float64
	HasCost, CostElsewhere, NoSuccess bool
	PassesNotLogged                   bool
}

type exampleRef struct {
	Text, When, Href string
}

type causeRow struct {
	Label    string
	Count    int
	Examples []exampleRef
}

type unclassRow struct {
	Stage, Kind, Decision string
	Count                 int
}

type inventoryRow struct {
	Stage, Kind, Label string
	Class              decisionClass
	Retry              bool
	Count              int
}

type prodRow struct {
	Run                            string
	Checked, Removed, Kept, Reread int
	NotOwner, NotLive, NotOther    int
	NotReread                      int
	HasFixes                       bool
}

type evalVariant struct {
	File, Models                     string
	Caught, Planted, FalseRej, NTrue int
	CatchLo, CatchHi, FRLo, FRHi     float64
	Cost                             float64
}

// Reliability is everything the page shows.
type Reliability struct {
	Runs                                           int
	Events                                         int
	ByClass                                        map[decisionClass]int
	Attempts, FirstTry, Retried, RetriedOK, Failed int
	Unpaired                                       int // failures of kinds whose passes the trace never logs
	Rows                                           []kindStats
	Total                                          kindStats
	Causes                                         []causeRow
	Other                                          causeRow
	Unclassified                                   []unclassRow
	Inventory                                      []inventoryRow
	Seed, Holdout                                  *evalSet
	Variants                                       []evalVariant
	Prod                                           []prodRow
	ProdTotal                                      prodRow
}

// allowedRun is the per-operator scope: the run's company is one the signed-in operator may
// open (cos is the list s.companiesFor gives the page, so no second allow-list exists).
func allowedRun(cos []Company, brief Brief) bool {
	_, ok := companyOfRun(cos, &Run{Brief: brief})
	return ok
}

// loadEvents reads the trace of every run of the companies in cos under runsDir (fixtures excluded, like the rest of the panel), classified.
func loadEvents(runsDir string, cos []Company) (evs []relEvent, runs int) {
	st := Store{Root: runsDir}
	for _, id := range st.runIDs() {
		dir, err := st.RunDir(id)
		if err != nil {
			continue
		}
		var brief Brief
		slug := ""
		if readJSON(filepath.Join(dir, "brief.json"), &brief) && brief.Business.Name != "" {
			slug = slugOf(brief.Business.Name)
		}
		if !allowedRun(cos, brief) {
			continue
		}
		runs++
		failedBefore := map[string]bool{} // subject key -> its latest attempt failed
		for _, e := range readJSONL(filepath.Join(dir, "trace.jsonl")) {
			cls, ri := classify(e)
			re := relEvent{RunID: id, Slug: slug, Event: e, Class: cls, Rule: ri, Kind: kindOf(e, ri)}
			if cls == clsOK || cls == clsFailed {
				key := e.Stage + "/" + re.Kind + "/" + subjectOf(e)
				re.Retry = (ri >= 0 && decisionRules[ri].Retry) || failedBefore[key]
				failedBefore[key] = cls == clsFailed
			}
			evs = append(evs, re)
		}
	}
	return evs, runs
}

// wilsonCI is the 95% Wilson score interval for k successes in n trials.
func wilsonCI(k, n int) (lo, hi float64) {
	if n == 0 {
		return 0, 1
	}
	const z = 1.96
	p, nf := float64(k)/float64(n), float64(n)
	d := 1 + z*z/nf
	c := (p + z*z/(2*nf)) / d
	h := z * math.Sqrt(p*(1-p)/nf+z*z/(4*nf*nf)) / d
	return math.Max(0, c-h), math.Min(1, c+h)
}

// quantile is the nearest-rank quantile q of a sorted list.
func quantile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	i := int(math.Ceil(q*float64(len(sorted)))) - 1
	return sorted[max(0, min(i, len(sorted)-1))]
}

var stageRank = map[string]int{"measure": 0, "diagnose": 1, "fix": 2, "flow": 3, "orchestrator": 4}

func rankOf(stage string) int {
	if r, ok := stageRank[stage]; ok {
		return r
	}
	return len(stageRank)
}

// eventHref is the Agents page of the event's run, filtered to the agent that did it.
func eventHref(re relEvent) string {
	if re.Slug == "" {
		return ""
	}
	u := adminBase + "/tenant/" + re.Slug + "/trace/?run=" + re.RunID
	if k := roleKey(re.Event); k != "" {
		u += "&role=" + k
	}
	return u
}

func whenText(ts string) string {
	if t, err := time.Parse(time.RFC3339, ts); err == nil {
		return t.Local().Format("Jan 2, 15:04")
	}
	return ts
}

// exampleOf is one sentence about a failure: the decision and the first line of its reason.
func exampleOf(e Event) string {
	line, _, _ := strings.Cut(strings.TrimSpace(e.Reason), "\n")
	s := strings.TrimSpace(e.Decision)
	if !reURL.MatchString(s) {
		s = cleanStatus(s)
	}
	if line != "" {
		s += ": " + line
	}
	s = scrubPaths(s)
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "..."
	}
	return sentence(s)
}

// buildReliability derives the whole page from the events and the eval and draft files.
func buildReliability(evs []relEvent, runs int, runsDir, evalDir string, cos []Company) Reliability {
	rep := Reliability{Runs: runs, Events: len(evs), ByClass: map[decisionClass]int{}}
	type acc struct {
		kindStats
		dur  []float64
		cost float64
	}
	groups := map[string]*acc{}
	causes := map[string]*causeRow{}
	unc := map[string]*unclassRow{}
	inv := map[int]int{}
	for _, re := range evs {
		rep.ByClass[re.Class]++
		e := re.Event
		if re.Rule >= 0 {
			inv[re.Rule]++
		}
		switch re.Class {
		case clsUnclassified:
			k := e.Stage + "\x00" + re.Kind + "\x00" + e.Decision
			if unc[k] == nil {
				unc[k] = &unclassRow{Stage: e.Stage, Kind: re.Kind, Decision: e.Decision}
			}
			unc[k].Count++
		case clsOK, clsFailed:
			key := e.Stage + "/" + re.Kind
			g := groups[key]
			if g == nil {
				g = &acc{kindStats: kindStats{Stage: e.Stage, Kind: re.Kind}}
				groups[key] = g
			}
			paired := hasPassRule(e.Stage, re.Kind) // else only failures are logged: the rates leave it out
			g.PassesNotLogged = !paired
			g.Attempts++
			if paired {
				rep.Attempts++
			}
			if re.Retry {
				g.Retries++
				if paired {
					rep.Retried++
				}
			}
			if re.Class == clsOK {
				g.OK++
				if re.Retry {
					rep.RetriedOK++
				} else {
					g.FirstTry++
					rep.FirstTry++
				}
			} else {
				g.Failed++
				if paired {
					rep.Failed++
				} else {
					rep.Unpaired++
				}
				label := causeOf(e)
				c := causes[label]
				if c == nil {
					c = &causeRow{Label: label}
					causes[label] = c
				}
				c.Count++
				if len(c.Examples) < 3 {
					c.Examples = append(c.Examples, exampleRef{Text: exampleOf(e), When: whenText(e.TS), Href: eventHref(re)})
				}
			}
			if e.DurationMS > 0 {
				g.dur = append(g.dur, e.DurationMS)
			}
			if !summarySteps[e.Stage+"/"+StepKind(e.Step)] { // a stage total repeats costs already counted
				g.cost += e.CostUSD
			} else {
				g.CostElsewhere = true
			}
		}
	}
	finish := func(g *acc) kindStats {
		s := g.kindStats
		s.Rate = float64(s.OK) / math.Max(1, float64(s.Attempts))
		s.Lo, s.Hi = wilsonCI(s.OK, s.Attempts)
		sort.Float64s(g.dur)
		s.Timed = len(g.dur)
		s.Median = time.Duration(quantile(g.dur, 0.5) * float64(time.Millisecond))
		s.P90 = time.Duration(quantile(g.dur, 0.9) * float64(time.Millisecond))
		s.NoSuccess = s.OK == 0
		if s.OK > 0 && !s.CostElsewhere {
			s.CostPerSuccess, s.HasCost = g.cost/float64(s.OK), true
		}
		return s
	}
	var accs []*acc
	for _, g := range groups {
		accs = append(accs, g)
	}
	sort.Slice(accs, func(i, j int) bool {
		a, b := accs[i], accs[j]
		if rankOf(a.Stage) != rankOf(b.Stage) {
			return rankOf(a.Stage) < rankOf(b.Stage)
		}
		if a.Attempts != b.Attempts {
			return a.Attempts > b.Attempts
		}
		return a.Kind < b.Kind
	})
	for _, g := range accs {
		rep.Rows = append(rep.Rows, finish(g))
	}
	rep.Total.Attempts, rep.Total.OK, rep.Total.Failed, rep.Total.Retries = rep.Attempts, rep.ByClass[clsOK], rep.Failed, rep.Retried
	rep.Total.Rate = float64(rep.Total.OK) / math.Max(1, float64(rep.Attempts))
	rep.Total.Lo, rep.Total.Hi = wilsonCI(rep.Total.OK, rep.Attempts)

	for _, c := range causes {
		if c.Label == causeOther {
			rep.Other = *c
			continue
		}
		rep.Causes = append(rep.Causes, *c)
	}
	sort.Slice(rep.Causes, func(i, j int) bool {
		if rep.Causes[i].Count != rep.Causes[j].Count {
			return rep.Causes[i].Count > rep.Causes[j].Count
		}
		return rep.Causes[i].Label < rep.Causes[j].Label
	})
	for _, u := range unc {
		rep.Unclassified = append(rep.Unclassified, *u)
	}
	sort.Slice(rep.Unclassified, func(i, j int) bool {
		a, b := rep.Unclassified[i], rep.Unclassified[j]
		return a.Stage+a.Kind+a.Decision < b.Stage+b.Kind+b.Decision
	})
	for i, r := range decisionRules {
		rep.Inventory = append(rep.Inventory, inventoryRow{Stage: r.Stage, Kind: r.KindName, Label: r.Label, Class: r.Class, Retry: r.Retry, Count: inv[i]})
	}
	rep.Seed, rep.Holdout, rep.Variants = loadEvalSets(evalDir)
	rep.Prod, rep.ProdTotal = loadProduction(runsDir, cos)
	return rep
}

// FailedAll is every failure event, including the kinds whose passes the trace never logs.
func (r Reliability) FailedAll() int { return r.Failed + r.Unpaired }

// Headline is the one sentence at the top.
func (r Reliability) Headline() string {
	if r.Attempts == 0 {
		return fmt.Sprintf("Across %s: no agent step has run yet.", plural(r.Runs, "run", "runs"))
	}
	n := float64(r.Attempts)
	lo, hi := wilsonCI(r.FirstTry, r.Attempts)
	s := fmt.Sprintf("Across %s: %s of %d agent steps succeeded first try (95%% CI %s to %s), %s needed a retry, %s failed",
		plural(r.Runs, "run", "runs"), fmtPct(float64(r.FirstTry)/n), r.Attempts, fmtPct(lo), fmtPct(hi),
		fmtPct(float64(r.RetriedOK)/n), fmtPct(float64(r.Failed)/n))
	if c := r.topFailure(); c != "" {
		s += "; " + c
	}
	return s + "."
}

// topFailure is the "most common failure" clause, or "" when nothing failed.
func (r Reliability) topFailure() string {
	if len(r.Causes) == 0 && r.Other.Count == 0 {
		return ""
	}
	top := causeRow{}
	if len(r.Causes) > 0 {
		top = r.Causes[0]
	}
	if r.Other.Count > top.Count {
		top = r.Other
	}
	return fmt.Sprintf("most common failure: %s (%d of %d)", strings.ToLower(top.Label[:1])+top.Label[1:], top.Count, r.FailedAll())
}

// TopFailureLine is the clause under the strip, capitalised and closed.
func (r Reliability) TopFailureLine() string {
	c := r.topFailure()
	if c == "" {
		return ""
	}
	return strings.ToUpper(c[:1]) + c[1:] + "."
}

// Cells is the headline as a strip: the same shares and interval the sentence carried.
func (r Reliability) Cells() []components.KPI {
	if r.Attempts == 0 {
		return nil
	}
	n := float64(r.Attempts)
	lo, hi := wilsonCI(r.FirstTry, r.Attempts)
	return []components.KPI{
		{Label: "First try", Value: fmtPct(float64(r.FirstTry) / n), Note: "95% CI " + fmtPct(lo) + " to " + fmtPct(hi)},
		{Label: "Retry", Value: fmtPct(float64(r.RetriedOK) / n)},
		{Label: "Failed", Value: fmtPct(float64(r.Failed) / n)},
		{Label: "Steps", Value: fmt.Sprint(r.Attempts), Note: plural(r.Runs, "run", "runs")},
	}
}

// ---- eval files ----

type evalItem struct {
	Text     string   `json:"text"`
	Category string   `json:"category"`
	Notes    []string `json:"notes"`
}

type evalCounts struct {
	NSentences          int                                                             `json:"n_sentences"`
	NPlanted            int                                                             `json:"n_planted_false"`
	NTrue               int                                                             `json:"n_true"`
	Caught              int                                                             `json:"caught"`
	FalseRej            int                                                             `json:"false_rejections"`
	ByDifficulty        map[string]struct{ Planted, Caught, True, FalseRejections int } `json:"by_difficulty"`
	CaughtByLayer       map[string]int                                                  `json:"caught_by_layer"`
	MissedItems         []evalItem                                                      `json:"missed_items"`
	FalseRejectionItems []evalItem                                                      `json:"false_rejection_items"`
	CostUSD             float64                                                         `json:"cost_usd"`
}

type evalFile struct {
	GeneratedAt string                                 `json:"generated_at"`
	Models      json.RawMessage                        `json:"models"`
	Model       json.RawMessage                        `json:"model"`
	Overall     evalCounts                             `json:"overall"`
	Businesses  map[string]evalCounts                  `json:"businesses"`
	ByCategory  map[string]struct{ Caught, Total int } `json:"by_category"`
}

// evalSet is one eval, ready to print.
type evalSet struct {
	Title, Written, Models, Generated string
	Overall                           evalCounts
	Hard                              struct{ Caught, Planted int }
	CatchLo, CatchHi, FRLo, FRHi      float64
	HardLo, HardHi                    float64
	Businesses                        []evalBiz
	WeakCategories                    []string
}

type evalBiz struct {
	Name                             string
	Caught, Planted, FalseRej, NTrue int
	CatchLo, CatchHi, FRLo, FRHi     float64
}

func modelsText(f evalFile) string {
	var m map[string]string
	if json.Unmarshal(f.Models, &m) == nil && len(m) > 0 {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var parts []string
		for _, k := range keys {
			parts = append(parts, k+" "+m[k])
		}
		return strings.Join(parts, ", ")
	}
	var s string
	if json.Unmarshal(f.Model, &s) == nil {
		return s
	}
	return ""
}

// modelsFromName reads "extractor-X.verifier-Y" out of a results file name, for files that predate the models field.
func modelsFromName(name string) string {
	n := strings.TrimSuffix(strings.TrimPrefix(name, "factcheck_results."), ".json")
	n = strings.Replace(n, ".verifier-", ", verifier ", 1)
	return strings.Replace(n, "extractor-", "extractor ", 1)
}

func readEval(path string) (evalFile, bool) {
	var f evalFile
	return f, readJSON(path, &f) && f.Overall.NPlanted+f.Overall.NTrue > 0
}

func newEvalSet(title, written string, f evalFile) *evalSet {
	s := &evalSet{Title: title, Written: written, Models: modelsText(f), Generated: whenText(f.GeneratedAt), Overall: f.Overall}
	o := f.Overall
	s.CatchLo, s.CatchHi = wilsonCI(o.Caught, o.NPlanted)
	s.FRLo, s.FRHi = wilsonCI(o.FalseRej, o.NTrue)
	if h, ok := o.ByDifficulty["hard"]; ok {
		s.Hard.Caught, s.Hard.Planted = h.Caught, h.Planted
		s.HardLo, s.HardHi = wilsonCI(h.Caught, h.Planted)
	}
	for name, b := range f.Businesses {
		bz := evalBiz{Name: name, Caught: b.Caught, Planted: b.NPlanted, FalseRej: b.FalseRej, NTrue: b.NTrue}
		bz.CatchLo, bz.CatchHi = wilsonCI(b.Caught, b.NPlanted)
		bz.FRLo, bz.FRHi = wilsonCI(b.FalseRej, b.NTrue)
		s.Businesses = append(s.Businesses, bz)
	}
	sort.Slice(s.Businesses, func(i, j int) bool { return s.Businesses[i].Name < s.Businesses[j].Name })
	for cat, c := range f.ByCategory {
		if c.Caught < c.Total {
			s.WeakCategories = append(s.WeakCategories, fmt.Sprintf("%s: caught %d of %d", cleanStatus(cat), c.Caught, c.Total))
		}
	}
	sort.Strings(s.WeakCategories)
	return s
}

// loadEvalSets reads the seed eval (eval/factcheck_results.json), the independent
// hold-out when it has been run, and the seed set re-run with other checker models.
func loadEvalSets(dir string) (seed, holdout *evalSet, variants []evalVariant) {
	seedGenerated := ""
	if f, ok := readEval(filepath.Join(dir, "factcheck_results.json")); ok {
		seed = newEvalSet("Seed set", "written by the builders", f)
		seedGenerated = f.GeneratedAt
	}
	if f, ok := readEval(filepath.Join(dir, "holdout_independent_results.json")); ok {
		holdout = newEvalSet("Independent hold-out", "written without seeing the checker's rules", f)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "factcheck_results.*.json"))
	sort.Strings(files)
	for _, p := range files {
		f, ok := readEval(p)
		if !ok {
			continue
		}
		if seed != nil && f.GeneratedAt == seedGenerated { // the same run as the seed set above
			continue
		}
		models := modelsText(f)
		if !strings.Contains(models, "verifier") {
			models = modelsFromName(filepath.Base(p))
		}
		v := evalVariant{File: filepath.Base(p), Models: models, Caught: f.Overall.Caught, Planted: f.Overall.NPlanted,
			FalseRej: f.Overall.FalseRej, NTrue: f.Overall.NTrue, Cost: f.Overall.CostUSD}
		v.CatchLo, v.CatchHi = wilsonCI(v.Caught, v.Planted)
		v.FRLo, v.FRHi = wilsonCI(v.FalseRej, v.NTrue)
		variants = append(variants, v)
	}
	return seed, holdout, variants
}

// ---- production counts from the drafts ----

// loadProduction counts the claims in each run's fixes.json: checked, removed, and
// the ones whose quote the checker did not re-read.
func loadProduction(runsDir string, cos []Company) (rows []prodRow, total prodRow) {
	st := Store{Root: runsDir}
	for _, id := range st.runIDs() {
		dir, err := st.RunDir(id)
		if err != nil {
			continue
		}
		var brief Brief
		readJSON(filepath.Join(dir, "brief.json"), &brief)
		if !allowedRun(cos, brief) {
			continue
		}
		var f struct {
			Drafts []struct {
				Claims []struct {
					Provenance *struct {
						SourceKind string `json:"source_kind"`
						Reread     string `json:"reread"`
					} `json:"provenance"`
				} `json:"claims"`
				Removed []json.RawMessage `json:"removed_claims"`
			} `json:"drafts"`
		}
		row := prodRow{Run: id}
		if !readJSON(filepath.Join(dir, "fixes.json"), &f) {
			rows = append(rows, row)
			continue
		}
		row.HasFixes = true
		for _, d := range f.Drafts {
			row.Removed += len(d.Removed)
			for _, c := range d.Claims {
				row.Kept++
				p := c.Provenance
				switch {
				case p != nil && p.Reread == "quote_found":
					row.Reread++
				case p != nil && p.Reread == "not_applicable" && p.SourceKind == "owner_docs":
					row.NotOwner++
				case p != nil && p.Reread == "not_applicable" && p.SourceKind == "live_page":
					row.NotLive++
				default:
					row.NotOther++
				}
			}
		}
		row.Checked = row.Kept + row.Removed
		row.NotReread = row.NotOwner + row.NotLive + row.NotOther
		rows = append(rows, row)
		total.Kept += row.Kept
		total.Removed += row.Removed
		total.Checked += row.Checked
		total.Reread += row.Reread
		total.NotOwner += row.NotOwner
		total.NotLive += row.NotLive
		total.NotOther += row.NotOther
		total.NotReread += row.NotReread
		total.HasFixes = true
	}
	total.Run = "All runs"
	return rows, total
}

// ---- text helpers for the template ----

// fmtPct prints a share without rounding a miss up to 100% or a hit down to 0%.
func fmtPct(x float64) string {
	p := x * 100
	switch {
	case p < 1e-6:
		return "0%"
	case p > 100-1e-6:
		return "100%"
	case p >= 99.95:
		return "99.9%"
	case p < 10 || p > 90:
		return fmt.Sprintf("%.1f%%", p)
	}
	return fmt.Sprintf("%.0f%%", p)
}

func rangeText(lo, hi float64) string { return fmtPct(lo) + " to " + fmtPct(hi) }

func ofText(k, n int) string { return fmt.Sprintf("%d of %d", k, n) }

func usd(c float64) string {
	switch {
	case c <= 0:
		return "free"
	case c < 1:
		return fmt.Sprintf("$%.3f", c)
	}
	return fmt.Sprintf("$%.2f", c)
}

func durText(d time.Duration, timed int) string {
	if timed == 0 {
		return "not timed"
	}
	if d < time.Second {
		return fmt.Sprintf("%d ms", d.Milliseconds())
	}
	return wallText(d)
}

func (s kindStats) CostText() string {
	switch {
	case s.CostElsewhere:
		return "counted in other steps"
	case s.NoSuccess:
		return "no success"
	}
	return usd(s.CostPerSuccess)
}

// AttemptsText and OKText: a kind that logs no passes has neither count, only failures.
func (s kindStats) AttemptsText() string {
	if s.PassesNotLogged {
		return "not logged"
	}
	return fmt.Sprint(s.Attempts)
}

func (s kindStats) OKText() string {
	if s.PassesNotLogged {
		return "not logged"
	}
	return fmt.Sprint(s.OK)
}

// RateText is the success rate; a kind that logs no passes has none.
func (s kindStats) RateText() string {
	if s.PassesNotLogged {
		return "passes not logged"
	}
	return fmtPct(s.Rate)
}

// IntervalText is the 95% interval of the success rate.
func (s kindStats) IntervalText() string {
	if s.PassesNotLogged {
		return ""
	}
	return rangeText(s.Lo, s.Hi)
}

func (s kindStats) StageKind() string { return stageLabel(s.Stage) + ", " + cleanStatus(s.Kind) }

// reliabilityNow reads the traces and eval files under the panel's repo and builds the page data for the companies the operator may open.
func reliabilityNow(cos []Company) Reliability {
	root, runs := workflowRoots()
	evs, n := loadEvents(runs, cos)
	return buildReliability(evs, n, runs, filepath.Join(root, "eval"), cos)
}

// Method is the one line under the headline that says what the percentages count.
func (r Reliability) Method() string {
	other := fmt.Sprintf("%d events are not steps that can fail: %d skipped, %d waiting on a person, %d information",
		r.ByClass[clsSkipped]+r.ByClass[clsHuman]+r.ByClass[clsInfo], r.ByClass[clsSkipped], r.ByClass[clsHuman], r.ByClass[clsInfo])
	if n := r.ByClass[clsUnclassified]; n > 0 {
		other += fmt.Sprintf(", and %d with a decision no rule knows (not counted)", n)
	}
	s := fmt.Sprintf("A step is a trace event whose decision is classed ok or failed; %d of the %d events in %s qualify. First try means ok, and not a rewrite round or a repeat after a failure. %s.",
		r.Attempts, r.Events, plural(r.Runs, "run", "runs"), other)
	if r.Unpaired > 0 {
		s += fmt.Sprintf(" %d failures are of a kind whose passes the trace does not log (a quote check logs only the quotes it rejects): they are in Where it breaks but not in the rates.", r.Unpaired)
	}
	return s
}

// evalRow is one line of the side-by-side eval table.
type evalRow struct{ Label, Seed, Hold string }

func (s *evalSet) catchText() string {
	return fmt.Sprintf("%s, 95%% interval %s", ofText(s.Overall.Caught, s.Overall.NPlanted), rangeText(s.CatchLo, s.CatchHi))
}

func (s *evalSet) rejectText() string {
	return fmt.Sprintf("%s, 95%% interval %s", ofText(s.Overall.FalseRej, s.Overall.NTrue), rangeText(s.FRLo, s.FRHi))
}

func (s *evalSet) hardText() string {
	if s.Hard.Planted == 0 {
		return "Not graded by difficulty"
	}
	return fmt.Sprintf("%s, 95%% interval %s", ofText(s.Hard.Caught, s.Hard.Planted), rangeText(s.HardLo, s.HardHi))
}

func (s *evalSet) layerText() string {
	keys := make([]string, 0, len(s.Overall.CaughtByLayer))
	for k := range s.Overall.CaughtByLayer {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s %d", k, s.Overall.CaughtByLayer[k]))
	}
	return strings.Join(parts, ", ")
}

// evalRows lines the two sets up; a set that has not been run reads "Not run yet".
func evalRows(seed, hold *evalSet) []evalRow {
	const none = "Not run yet"
	pick := func(s *evalSet, f func(*evalSet) string) string {
		if s == nil {
			return none
		}
		return f(s)
	}
	rows := []evalRow{
		{"Set", pick(seed, func(s *evalSet) string { return s.Written }), pick(hold, func(s *evalSet) string { return s.Written })},
		{"Sentences", pick(seed, func(s *evalSet) string {
			return fmt.Sprintf("%d, of which %d false and %d true", s.Overall.NPlanted+s.Overall.NTrue, s.Overall.NPlanted, s.Overall.NTrue)
		}), pick(hold, func(s *evalSet) string {
			return fmt.Sprintf("%d, of which %d false and %d true", s.Overall.NPlanted+s.Overall.NTrue, s.Overall.NPlanted, s.Overall.NTrue)
		})},
		{"False sentences caught", pick(seed, (*evalSet).catchText), pick(hold, (*evalSet).catchText)},
		{"True sentences wrongly rejected", pick(seed, (*evalSet).rejectText), pick(hold, (*evalSet).rejectText)},
		{"Hard false sentences caught", pick(seed, (*evalSet).hardText), pick(hold, (*evalSet).hardText)},
		{"Caught by", pick(seed, (*evalSet).layerText), pick(hold, (*evalSet).layerText)},
	}
	names := map[string]bool{}
	for _, s := range []*evalSet{seed, hold} {
		if s != nil {
			for _, b := range s.Businesses {
				names[b.Name] = true
			}
		}
	}
	var biz []string
	for n := range names {
		biz = append(biz, n)
	}
	sort.Strings(biz)
	byName := func(s *evalSet, n string) *evalBiz {
		if s != nil {
			for i := range s.Businesses {
				if s.Businesses[i].Name == n {
					return &s.Businesses[i]
				}
			}
		}
		return nil
	}
	for _, n := range biz {
		n := n
		caught := func(s *evalSet) string {
			if b := byName(s, n); b != nil {
				return fmt.Sprintf("%s, 95%% interval %s", ofText(b.Caught, b.Planted), rangeText(b.CatchLo, b.CatchHi))
			}
			return none
		}
		rej := func(s *evalSet) string {
			if b := byName(s, n); b != nil {
				return fmt.Sprintf("%s, 95%% interval %s", ofText(b.FalseRej, b.NTrue), rangeText(b.FRLo, b.FRHi))
			}
			return none
		}
		rows = append(rows, evalRow{n + ", false sentences caught", caught(seed), caught(hold)}, evalRow{n + ", true sentences rejected", rej(seed), rej(hold)})
	}
	rows = append(rows,
		evalRow{"Checker models", pick(seed, func(s *evalSet) string { return s.Models }), pick(hold, func(s *evalSet) string { return s.Models })},
		evalRow{"Run", pick(seed, func(s *evalSet) string { return s.Generated }), pick(hold, func(s *evalSet) string { return s.Generated })})
	return rows
}

// notReread is the sentence about claims whose quote the checker did not re-read.
func (p prodRow) notRereadText() string {
	return fmt.Sprintf("%d owner-document and %d live-page claims not re-read, out of %d kept", p.NotOwner, p.NotLive, p.Kept)
}

// relMissing is true for the closed phrases a table cell uses when the trace never recorded the value.
func relMissing(t string) bool {
	return t == "not timed" || t == "not logged" || t == "passes not logged"
}
