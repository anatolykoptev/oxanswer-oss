package main

import (
	"fmt"
	"github.com/a-h/templ"
	"github.com/anatolykoptev/go-panel/components"
	"math"
	"sort"
	"strings"
	"time"
)

// upstream: go-panel (loop row with a value line per step; the move rule)

const (
	stDone = "done"
	stWait = "wait"
	stRun  = "run"
	stUp   = "up"
)

type loopStep struct{ Key, Label, Value, Href, State string }

// move is the one thing the page asks of the person. Step is the key of the loop step it belongs to
// ("" when nothing waits): the step line draws exactly that step as the current ring.
type move struct {
	Sentence, Sub, Button, Href, Step string
	Primary                           bool
}

const (
	freshSecs  = 20
	notStarted = "Not started"
)

// runningStage is the stage the agent is working in right now, from a fresh
// last trace line; "" when idle.
func runningStage(r *Run) (stage, what string) {
	if len(r.Trace) == 0 {
		return "", ""
	}
	e := r.Trace[len(r.Trace)-1]
	t, err := time.Parse(time.RFC3339, e.TS)
	if err != nil || time.Since(t) > freshSecs*time.Second || e.Stage == "human" {
		return "", ""
	}
	if e.Step == "approval" || e.Step == "done" { // gate and terminal events are not work in progress
		return "", ""
	}
	if e.Stage == "measure" || e.Stage == "diagnose" || e.Stage == "fix" {
		return e.Stage, e.Decision
	}
	return "", ""
}

type counts struct {
	Answered, BlockingOpen, Unlocks                        int
	Ready, NeedsFacts                                      int
	ReadyUnapproved, ApprovedNotApplied                    int
	Claims, Removed                                        int
	LastDecisionBy, LastDecisionAt, LastDecisionAct, State string
}

func countsOf(r *Run) counts {
	var c counts
	for _, a := range r.Answers {
		if a.Answer != "" {
			c.Answered++
		}
	}
	for _, q := range r.Questions {
		if q.Blocks && answerFor(r, q.ID).Answer == "" {
			c.BlockingOpen++
		}
	}
	approved := 0
	for _, d := range r.Fixes.Drafts {
		switch d.Status {
		case "ready":
			c.Ready++
		case "needs_facts":
			c.NeedsFacts++
		}
		pending := d.Approval.State == "" || d.Approval.State == "pending"
		if d.Status == "ready" && pending {
			c.ReadyUnapproved++
		}
		if d.Approval.State == "approved" {
			approved++
		}
		if d.Approval.At != "" && d.Approval.By != "" && d.Approval.At > c.LastDecisionAt {
			c.LastDecisionAt, c.LastDecisionBy, c.State, c.LastDecisionAct = d.Approval.At, d.Approval.By, d.Approval.State, d.ActionID
		}
		v, rm, _ := d.Counts() // the same counts the Fixes rows print: verified + removed = claims in the draft
		c.Claims += v
		c.Removed += rm
	}
	w, p := r.applyNow()
	c.ApprovedNotApplied = max(approved-w-p, 0)
	c.Unlocks = c.NeedsFacts
	return c
}

// overviewModel is the single function the loop row and the "your move" card
// both read, so they cannot disagree.
func overviewModel(vm VM) ([]loopStep, move) {
	r, c := vm.Run, countsOf(vm.Run)
	stage, what := runningStage(r)
	link := func(page string) string { return withRun(vm, vm.CBase+"/"+page+"/") }
	step := func(key, label, val, page, state string) loopStep {
		if stage == key {
			state, val = stRun, what
		}
		return loopStep{key, label, val, link(page), state}
	}
	measure := step("measure", "Measure", "Done", "queries", stDone)
	if !r.HasVis {
		measure = step("measure", "Measure", notStarted, "queries", stUp)
	}
	diag := step("diagnose", "Diagnose", notStarted, "why", stUp)
	if r.HasDiag {
		diag = step("diagnose", "Diagnose", plural(len(r.Diag.Gaps), "gap", "gaps")+" found", "why", stDone)
	}
	iv := step("interview", "Your answers", fmt.Sprintf("%d of %d answered", c.Answered, len(r.Questions)), "interview", stDone)
	if c.BlockingOpen > 0 {
		iv.State, iv.Value = stWait, fmt.Sprintf("%d waiting on you", c.BlockingOpen)
	}
	fix := step("fix", "Fix", "", "fixes", stUp)
	switch {
	case len(r.Fixes.Drafts) == 0:
		fix.Value = notStarted
	case c.ReadyUnapproved > 0:
		fix.State, fix.Value = stWait, fmt.Sprintf("%d ready to approve", c.ReadyUnapproved)
	case c.NeedsFacts > 0:
		fix.Value = fmt.Sprintf("%s written, need your facts", plural(c.NeedsFacts, "draft", "drafts"))
	default:
		fix.Value = "Done"
		if fix.State != stRun {
			fix.State = stDone
		}
	}
	aw, ap := r.applyNow()
	apply := step("apply", "Apply", applyLabel(aw, ap), "fixes", stUp)
	switch {
	case c.ApprovedNotApplied > 0:
		apply.State = stWait
	case aw+ap > 0:
		apply.State = stDone
	}
	re := loopStep{"remeasure", "Re-measure", notStarted, link("queries"), stUp}
	if c := r.Cmp; c != nil {
		re.State, re.Value = stDone, compareLine(c.Overall)
	} else if vm.Prev != nil {
		re.State, re.Value = stDone, fmt.Sprintf("%d → %d of %d", vm.Prev.Named, r.Vis.Overall.Named, r.Vis.Overall.Total)
	}
	steps := []loopStep{measure, diag, iv, fix, apply, re}

	mv := move{Href: link("queries")}
	switch {
	case stage != "":
		mv.Sentence, mv.Step = "The agent is working on "+stage, stage
	case c.ApprovedNotApplied > 0:
		mv = move{Sentence: countNoun(c.ApprovedNotApplied, "approved draft is", "approved drafts are") + " ready to apply", Button: fmt.Sprintf("Apply %d approved drafts", c.ApprovedNotApplied), Href: link("fixes"), Primary: true, Step: "apply"}
	case c.ReadyUnapproved > 0:
		mv = move{Sentence: countNoun(c.ReadyUnapproved, "draft is", "drafts are") + " ready for your approval", Button: fmt.Sprintf("Review %d drafts", c.ReadyUnapproved), Href: link("fixes"), Primary: true, Step: "fix"}
		if c.BlockingOpen > 0 {
			mv.Sub = fmt.Sprintf("%s unblock %d more drafts", countNoun(c.BlockingOpen, "question", "questions"), c.Unlocks)
		}
	case c.BlockingOpen > 0:
		mv = move{Sentence: countNoun(c.BlockingOpen, "question is", "questions are") + " waiting on you", Sub: "The fix drafts need facts only you have.", Button: fmt.Sprintf("Answer %d questions", c.BlockingOpen), Href: link("interview"), Primary: true, Step: "interview"}
	default:
		mv = move{Sentence: "Nothing waits on you", Button: "Open questions", Href: link("queries")}
	}
	// One current ring per workspace: the step the move belongs to. Another waiting step reads as upcoming
	// (OxDrum: "Your answers: 8 still open" while Fix is the current step).
	for i := range steps {
		if steps[i].State == stWait && steps[i].Key != mv.Step {
			steps[i].State = stUp
			if steps[i].Key == "interview" {
				steps[i].Value = fmt.Sprintf("%d still open", c.BlockingOpen)
			}
		}
	}
	return steps, mv
}

// verdictWords is the compare verdict in plain words; the verdict itself comes from comparison.json.
func verdictWords(v string) string {
	switch v {
	case "outside_noise_up", "outside_noise_down":
		return "outside the noise"
	case "within_noise":
		return "within the noise"
	}
	return "too few answers to tell"
}

// compareLine is "43 → 61 of 120, outside the noise".
func compareLine(b CompareBlock) string {
	return fmt.Sprintf("%d → %d of %d, %s", b.Baseline.Named, b.Later.Named, b.Later.Total, verdictWords(b.Verdict))
}

func countNoun(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// headline is the page's h1, built from the run's data.
func headline(r *Run) string {
	name := r.Brief.Business.Name
	if r.Baseline {
		return fmt.Sprintf("A person asked the ChatGPT app %d questions. It named %s in %d.", r.Vis.Overall.Total, name, r.Vis.Overall.Named)
	}
	if !r.HasVis {
		return "No measurement yet for " + name + "."
	}
	nq := len(r.Brief.Queries)
	if r.Vis.Overall.Named == 0 {
		return fmt.Sprintf("AI assistants answered %d buyer questions %d times. They never named %s.", nq, r.Vis.Overall.Total, name)
	}
	return fmt.Sprintf("AI assistants named %s in %d of %d answers to %d buyer questions.", name, r.Vis.Overall.Named, r.Vis.Overall.Total, nq)
}

func engineList(r *Run) string {
	var out []string
	for _, e := range engineRows(r) {
		out = append(out, ovEngine(e.Name))
	}
	return strings.Join(out, ", ")
}

func (r *Run) metaLine() string {
	b := r.Brief.Business
	if !r.Baseline { // the engines are listed right below and the date is in the Check select
		var parts []string
		for _, p := range []string{b.Domain, b.City, plural(len(r.Brief.Queries), "question", "questions")} {
			if strings.TrimSpace(p) != "" && !strings.HasPrefix(p, "0 ") {
				parts = append(parts, p)
			}
		}
		return strings.Join(parts, " · ")
	}
	parts := []string{b.Domain, b.City}
	if !r.Baseline {
		parts = append(parts, engineList(r))
	}
	if !r.MeasuredAt.IsZero() {
		layout := "Jan 2, 15:04"
		if r.Baseline {
			layout = "Jan 2"
		}
		parts = append(parts, "measured "+r.MeasuredAt.Local().Format(layout))
	}
	var keep []string
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			keep = append(keep, p)
		}
	}
	return strings.Join(keep, ", ")
}

// deltaLine compares with the previous check of the same query set.
func deltaLine(vm VM) string {
	if vm.Run.Baseline {
		return "different protocol from the API checks; not compared"
	}
	if vm.Prev == nil {
		return "" // no delta line says the same
	}
	d := (vm.Run.Vis.Overall.Rate - vm.Prev.Rate) * 100
	when := vm.Prev.At.Local().Format("Jan 2")
	switch {
	case math.Abs(d) < 0.05:
		return "= no change vs " + when
	case d > 0:
		return fmt.Sprintf("▲ +%.0f pts vs %s", d, when)
	}
	return fmt.Sprintf("▼ %.0f pts vs %s", d, when)
}

func crawlFailure(d Diagnosis) string {
	b := blockedBots(d)
	if len(b) == 0 {
		return ""
	}
	return strings.SplitN(b[0], ":", 2)[0] + " is blocked in robots.txt"
}

// ovEngine is the display name of an engine key (Overview-private so page files can own their own).
func ovEngine(k string) string {
	switch k {
	case "chatgpt":
		return "ChatGPT"
	case "claude":
		return "Claude"
	case "gemini":
		return "Gemini"
	case "perplexity":
		return "Perplexity"
	}
	return k
}

// engineMark is a compact text mark for an engine key (no logos ship, none are hotlinked); the full name goes
// in title/aria-label. One map next to ovEngine.
func engineMark(k string) string {
	switch k {
	case "chatgpt":
		return "GPT"
	case "claude":
		return "CLD"
	case "gemini":
		return "GEM"
	case "perplexity":
		return "PPLX"
	}
	return strings.ToUpper(k)
}

// applyNow is the one answer to "what has been applied": results of the CURRENT approvals only.
// apply/<id>.json outlives an approval round, so a draft whose approval was reset to pending
// (a new round) does not count. written = saved as a CMS draft; prepared = a payload file only
// (structured data, llms.txt: nothing was sent to a CMS). The Overview and the Workflow page both read it.
func (r *Run) applyNow() (written, prepared int) {
	for _, d := range r.Fixes.Drafts {
		if d.Approval.State != "approved" || r.AppliedAt[d.ActionID] == "" {
			continue
		}
		switch r.ApplyStatus[d.ActionID] {
		case "failed":
		case "drafted", "drafted_no_digest":
			written++
		default:
			prepared++
		}
	}
	return written, prepared
}

func applyLabel(written, prepared int) string {
	var parts []string
	if written > 0 {
		parts = append(parts, plural(written, "draft", "drafts")+" saved in the CMS, not published")
	}
	if prepared > 0 {
		parts = append(parts, plural(prepared, "payload", "payloads")+" prepared, not written")
	}
	if len(parts) == 0 {
		return notStarted
	}
	return strings.Join(parts, ", ")
}

// ovSubtitle is the line under the page title: what was asked and how many answers that makes.
// "15 buyer questions, each asked twice to 4 assistants: 120 answers"; when the answers are not an even
// multiple of questions x assistants (a partial run) the plain form is used instead of a wrong "twice".
func ovSubtitle(r *Run) string {
	nq, ne, total := len(r.Brief.Queries), len(r.Vis.PerEngine), r.Vis.Overall.Total
	if !r.HasVis || nq == 0 || ne == 0 || total == 0 {
		return ""
	}
	if reps := total / (nq * ne); reps*nq*ne == total {
		return fmt.Sprintf("%s, each asked %s to %s: %s", plural(nq, "buyer question", "buyer questions"), timesWord(reps), plural(ne, "assistant", "assistants"), plural(total, "answer", "answers"))
	}
	return fmt.Sprintf("%s across %s: %s", plural(nq, "buyer question", "buyer questions"), plural(ne, "assistant", "assistants"), plural(total, "answer", "answers"))
}

func timesWord(n int) string {
	switch n {
	case 1:
		return "once"
	case 2:
		return "twice"
	}
	return fmt.Sprintf("%d times", n)
}

// ovHeroSentence answers "how often does AI name me" in words; the number itself is printed once, in the ring.
func ovHeroSentence(r *Run) string {
	named, total, name := r.Vis.Overall.Named, r.Vis.Overall.Total, r.Brief.Business.Name
	switch {
	case named <= 0:
		return fmt.Sprintf("AI does not name %s yet", name)
	case named >= total:
		return "AI names you in every answer"
	}
	n := int(math.Round(float64(total) / float64(named)))
	if n <= 1 {
		return "AI names you in most answers"
	}
	return fmt.Sprintf("AI names you in about 1 answer in %d", n)
}

// ovEngineRings is the per-assistant share, highest first (ties by name, so the order is stable).
func ovEngineRings(r *Run) []engineRow {
	rows := engineRows(r)
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].R.Named > rows[j].R.Named })
	return rows
}

// ovRivals is the top n competitors as answer counts, highest first.
func ovRivals(r *Run, n int) []components.BarRow {
	var out []components.BarRow
	for _, c := range topCompetitors(r, n) {
		out = append(out, components.BarRow{Label: c.Name, Count: int(math.Round(c.Rate * float64(r.Vis.Overall.Total)))})
	}
	return out
}

// ovBarList is "who AI names": you first (the accent row), then the top rivals, every bar on the real
// scale of all answers (Total), never relative to the largest row. A rival with your count is marked
// "tied with you".
// TODO(view model): the tie is computed here from the counts; a tie field on the competitor row would
// let the run data own it (spec Revision 2, "Overview: the tie on a competitor row should be a field").
func ovBarList(r *Run, n int) components.BarList {
	named := r.Vis.Overall.Named
	rows := []components.BarRow{{Label: r.Brief.Business.Name, Count: named, Highlight: true, Note: "You"}}
	for _, b := range ovRivals(r, n) {
		if named > 0 && b.Count == named {
			b.Note = "tied with you"
		}
		rows = append(rows, b)
	}
	return components.BarList{Rows: rows, Total: r.Vis.Overall.Total}
}

// ovRivalTitle is the answer the rival card gives, from the same counts the bars draw.
func ovRivalTitle(r *Run) string {
	named := r.Vis.Overall.Named
	cs := ovRivals(r, len(r.Vis.Competitors))
	if len(cs) == 0 {
		return "No other business is named"
	}
	if named == 0 {
		return fmt.Sprintf("%s is named most, in %d", cs[0].Label, cs[0].Count)
	}
	tied, above := 0, 0
	for _, c := range cs {
		switch {
		case c.Count == named:
			tied++
		case c.Count > named:
			above++
		}
	}
	switch {
	case above > 0:
		return rivalCount(above, "is", "are") + " named more often than you"
	case tied > 0:
		return rivalCount(tied, "is", "are") + " named as often as you"
	}
	return "You are named more often than any rival"
}

// gapRows is the top gaps as list rows, each opening the Gaps page.
func gapRows(vm VM, n int) []components.ListRow {
	var out []components.ListRow
	for _, g := range topGaps(vm.Run, n) {
		out = append(out, components.ListRow{Title: g.Job, Value: plural(len(g.QueryIDs), "question", "questions"), Href: withRun(vm, vm.CBase+"/why/")})
	}
	return out
}

// stepAttrs marks the step the move belongs to as the current one for assistive tech.
func stepAttrs(st loopStep, mv move) templ.Attributes {
	if mv.Step != "" && st.Key == mv.Step {
		return templ.Attributes{"aria-current": "step"}
	}
	return nil
}

func stepperSteps(in []loopStep) []components.Step {
	out := make([]components.Step, 0, len(in))
	for _, st := range in {
		state := components.StepUpcoming
		switch st.State {
		case stDone:
			state = components.StepDone
		case stWait:
			state = components.StepNext
		case stRun:
			state = components.StepCurrent
		}
		out = append(out, components.Step{Label: st.Label + ": " + st.Value, State: state, Tone: components.ToneBlue})
	}
	return out
}

// moveRows: "your move" as queue rows; the first carries the one primary action.
func moveRows(mv move) []components.QueueRow {
	row := components.QueueRow{Title: mv.Sentence}
	if mv.Button != "" {
		v := components.VariantSecondary
		if mv.Primary {
			v = components.VariantPrimary
		}
		row.Actions = []components.RowAction{{Label: mv.Button, Variant: v, Href: mv.Href}}
	}
	rows := []components.QueueRow{row}
	if mv.Sub != "" {
		rows = append(rows, components.QueueRow{Title: mv.Sub})
	}
	return rows
}

// rivalCount starts a sentence: "One rival is", "3 rivals are".
func rivalCount(n int, one, many string) string {
	if n == 1 {
		return "One rival " + one
	}
	return fmt.Sprintf("%d rivals %s", n, many)
}
