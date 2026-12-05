package main

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/anatolykoptev/go-panel/render"
)

// upstream: go-panel Resource over in-memory rows. resource.Resource owns its
// own route, tenant WHERE and SQL-shaped ListQuery, so a run-scoped list of
// measured rows cannot be declared as one; this page uses the same markup
// (.crm-table, .filter-chip form, row-name links) by hand.

// PerQuery is one entry of visibility.json per_query: the single source for a
// question's named count and for who was named instead.
type PerQuery struct {
	QueryID        string  `json:"query_id"`
	Text           string  `json:"text"`
	Named          int     `json:"named"`
	Total          int     `json:"total"`
	Rate           float64 `json:"rate"`
	TopCompetitors []struct {
		Name string  `json:"name"`
		Rate float64 `json:"rate"`
	} `json:"top_competitors"`
}

// State filter values, carried in the "f" URL parameter.
const (
	fNotNamed = "not-named"
	fNamed    = "named"
	fDraft    = "draft"
	fNeeds    = "needs"
)

// Next-step kinds, in the order a row is classified.
const (
	nextApproved = "approved"
	nextReady    = "ready"
	nextNeeds    = "needs"
	nextNone     = "none"
)

// QueryFilter: Status ("f" param: not-named, named, draft, needs) and Set (the
// "set" param: a query-set name, or an engine on a query's detail) are
// independent, so picking a state chip keeps the chosen set.
type QueryFilter struct {
	Status  string
	Set     string
	Unnamed bool // legacy ?unnamed=1
}

// State is the state chip selected, "" for All.
func (f QueryFilter) State() string {
	if f.Unnamed {
		return fNotNamed
	}
	switch f.Status {
	case fNotNamed, fNamed, fDraft, fNeeds:
		return f.Status
	}
	return ""
}

// SetName is the query-set chip selected, "" for none.
func (f QueryFilter) SetName() string { return f.Set }

type CompCount struct {
	Name         string
	Count, Total int
}

// QueryRow is one question rolled up from the measurement.
type QueryRow struct {
	ID, Text, Set string
	Cells         map[string][2]int // engine -> named, answers
	Named, Total  int
	BestRank      int // 0 = never named
	Instead       []CompCount
	Next          NextStep
}

// NextStep is what happens to this query next, derived from its fixes and questions.
type NextStep struct {
	Kind  string
	Label string
	Page  string // page the label links to
	Act   string // fix id for a link to one draft
}

type QueryCounts struct{ All, NotNamed, Named, Draft, Needs int }

var qEngineLabels = map[string]string{"chatgpt": "ChatGPT", "claude": "Claude", "gemini": "Gemini", "perplexity": "Perplexity"}

func qEngine(k string) string {
	if v, ok := qEngineLabels[k]; ok {
		return v
	}
	if k == "" {
		return k
	}
	return strings.ToUpper(k[:1]) + k[1:]
}

func (r *Run) EngineNames() []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range r.Responses {
		if !seen[x.Engine] {
			seen[x.Engine] = true
			out = append(out, x.Engine)
		}
	}
	sort.Strings(out)
	return out
}

func (r *Run) QuerySets() []string {
	seen := map[string]bool{}
	var out []string
	for _, q := range r.Brief.Queries {
		if n := q.SetName(); !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

func (r *Run) perQuery(id string) (PerQuery, bool) {
	for _, p := range r.Vis.PerQuery {
		if p.QueryID == id {
			return p, true
		}
	}
	return PerQuery{}, false
}

func qHas(ids []string, id string) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

// nextStep: Approved beats Draft ready beats Needs N answers beats nothing.
func (r *Run) nextStep(qid string) NextStep {
	var approved, ready, needs bool
	var act string
	for _, a := range r.Diag.Actions {
		if !qHas(a.QueryIDs, qid) {
			continue
		}
		for _, d := range r.Fixes.Drafts {
			if d.ActionID != a.ID {
				continue
			}
			switch {
			case d.Approval.State == "approved":
				approved, act = true, a.ID
			case d.Approval.State == "rejected":
			case d.Status == "ready":
				if !ready {
					act = a.ID
				}
				ready = true
			case d.Status == "needs_facts":
				needs = true
			}
		}
	}
	switch {
	case approved:
		return NextStep{nextApproved, "Approved", "fixes", act}
	case ready:
		return NextStep{nextReady, "Draft ready", "fixes", act}
	case needs:
		if n := r.openQuestions(qid); n > 0 {
			return NextStep{nextNeeds, fmt.Sprintf("Needs %d %s", n, qPlural(n, "answer", "answers")), "interview", ""}
		}
		return NextStep{nextNeeds, "Needs facts", "interview", ""}
	}
	return NextStep{Kind: nextNone, Label: "No fix planned"}
}

// openQuestions counts blocking questions of this query nobody answered yet.
func (r *Run) openQuestions(qid string) int {
	n := 0
	for _, q := range r.Questions {
		if q.Blocks && qHas(q.QueryIDs, qid) && strings.TrimSpace(answerFor(r, q.ID).Answer) == "" {
			n++
		}
	}
	return n
}

func qPlural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func (r *Run) allQueryRows() []QueryRow {
	rows := make([]QueryRow, 0, len(r.Brief.Queries))
	for _, q := range r.Brief.Queries {
		row := QueryRow{ID: q.ID, Text: q.Text, Set: q.SetName(), Cells: map[string][2]int{}, Next: r.nextStep(q.ID)}
		for _, x := range r.Responses {
			if x.QueryID != q.ID {
				continue
			}
			c := row.Cells[x.Engine]
			c[1]++
			if x.TargetNamed {
				c[0]++
				if x.TargetRank != nil && (row.BestRank == 0 || *x.TargetRank < row.BestRank) {
					row.BestRank = *x.TargetRank
				}
			}
			row.Cells[x.Engine] = c
		}
		row.Named, row.Total = 0, 0
		if pq, ok := r.perQuery(q.ID); ok {
			row.Named, row.Total = pq.Named, pq.Total
			for _, c := range pq.TopCompetitors {
				row.Instead = append(row.Instead, CompCount{c.Name, int(math.Round(c.Rate * float64(pq.Total))), pq.Total})
			}
		} else {
			for _, c := range row.Cells {
				row.Named += c[0]
				row.Total += c[1]
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func (row QueryRow) matches(f QueryFilter) bool {
	if f.SetName() != "" && row.Set != f.SetName() {
		return false
	}
	switch f.State() {
	case fNotNamed:
		return row.Named == 0
	case fNamed:
		return row.Named > 0
	case fDraft:
		return row.Next.Kind == nextReady
	case fNeeds:
		return row.Next.Kind == nextNeeds
	}
	return true
}

// QueryRows is the filtered list plus the chip counts over all rows.
func (r *Run) QueryRows(f QueryFilter) ([]QueryRow, QueryCounts) {
	all := r.allQueryRows()
	var c QueryCounts
	var rows []QueryRow
	for _, row := range all {
		c.All++
		if row.Named == 0 {
			c.NotNamed++
		} else {
			c.Named++
		}
		switch row.Next.Kind {
		case nextReady:
			c.Draft++
		case nextNeeds:
			c.Needs++
		}
		if row.matches(f) {
			rows = append(rows, row)
		}
	}
	return rows, c
}

// anyRank: the Best-rank column exists only when some query was ever ranked.
func qAnyRank(rows []QueryRow) bool {
	for _, r := range rows {
		if r.BestRank > 0 {
			return true
		}
	}
	return false
}

func (r *Run) Query(id string) (BriefQuery, bool) {
	for _, q := range r.Brief.Queries {
		if q.ID == id {
			return q, true
		}
	}
	return BriefQuery{}, false
}

// ResponsesFor lists a query's answers, optionally one engine's.
func (r *Run) ResponsesFor(id, engine string) []Response {
	var out []Response
	for _, x := range r.Responses {
		if x.QueryID == id && (engine == "" || x.Engine == engine) {
			out = append(out, x)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Engine != out[j].Engine {
			return out[i].Engine < out[j].Engine
		}
		return out[i].Run < out[j].Run
	})
	return out
}

func (r *Run) engineCount(id, engine string) int {
	n := 0
	for _, x := range r.Responses {
		if x.QueryID == id && x.Engine == engine {
			n++
		}
	}
	return n
}

// Feeds says which gaps, actions and interview questions this query feeds.
func (r *Run) Feeds(id string) (gaps []Gap, acts []Action, qs []Question) {
	for _, g := range r.Diag.Gaps {
		if qHas(g.QueryIDs, id) {
			gaps = append(gaps, g)
		}
	}
	for _, a := range r.Diag.Actions {
		if qHas(a.QueryIDs, id) {
			acts = append(acts, a)
		}
	}
	for _, q := range r.Questions {
		if qHas(q.QueryIDs, id) {
			qs = append(qs, q)
		}
	}
	return
}

// fixState is the plain-text state of a fix in the rail.
func qFixState(r *Run, actID string) string {
	w, n := qFixStatus(r, actID)
	if n > 0 {
		return fmt.Sprintf("%s, %d %s", w, n, qPlural(n, "question", "questions"))
	}
	return w
}

// qFixStatus is a fix's state word and, when it needs facts, how many questions are open (0 otherwise).
func qFixStatus(r *Run, actID string) (word string, questions int) {
	for _, d := range r.Fixes.Drafts {
		if d.ActionID != actID {
			continue
		}
		switch {
		case d.Approval.State == "approved":
			return "Approved", 0
		case d.Approval.State == "rejected":
			return "Rejected", 0
		case d.Status == "ready":
			return "Ready", 0
		case d.Status == "needs_facts":
			return "Needs facts", len(d.Questions)
		}
		return d.Status, 0
	}
	return "", 0
}

// QuerySummary is the one sentence under the title: named count, then who was
// named instead, both from visibility.json.
func (r *Run) QuerySummary(id string) string {
	pq, ok := r.perQuery(id)
	if !ok {
		return ""
	}
	s := fmt.Sprintf("%d of %d named", pq.Named, pq.Total)
	var parts []string
	for i, c := range pq.TopCompetitors {
		if i == 3 {
			break
		}
		parts = append(parts, fmt.Sprintf("%s %d", c.Name, int(math.Round(c.Rate*float64(pq.Total)))))
	}
	if len(parts) > 0 {
		s += " · instead: " + strings.Join(parts, ", ")
	}
	return s
}

// CitedDomains counts the domains the engines cited for one query.
func (r *Run) CitedDomains(id string, n int) []CompCount {
	freq := map[string]int{}
	for _, x := range r.Responses {
		if x.QueryID != id {
			continue
		}
		seen := map[string]bool{}
		for _, u := range x.CitedURLs {
			if p, err := url.Parse(u); err == nil && p.Hostname() != "" {
				h := strings.TrimPrefix(strings.ToLower(p.Hostname()), "www.")
				if !seen[h] {
					seen[h] = true
					freq[h]++
				}
			}
		}
	}
	out := make([]CompCount, 0, len(freq))
	for d, c := range freq {
		out = append(out, CompCount{Name: d, Count: c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

func (r *Run) TargetNames() []string {
	b := r.Brief.Business
	return []string{b.Name, b.Domain}
}

var tagRE = regexp.MustCompile(`<[^>]*>`)

// RenderAnswer renders the engine's markdown with go-panel's renderer and wraps
// every mention of the target (name, domain) in <mark>. Marking touches text
// nodes only, never tags or attributes.
func qRenderAnswer(text string, names []string) string {
	html := string(render.Markdown(text))
	var alts []string
	for _, n := range names {
		if strings.TrimSpace(n) != "" {
			alts = append(alts, regexp.QuoteMeta(n))
		}
	}
	if len(alts) == 0 {
		return html
	}
	re := regexp.MustCompile(`(?i)(` + strings.Join(alts, "|") + `)`)
	tags := tagRE.FindAllStringIndex(html, -1)
	var b strings.Builder
	last := 0
	mark := func(seg string) { b.WriteString(re.ReplaceAllString(seg, "<mark>$1</mark>")) }
	for _, t := range tags {
		mark(html[last:t[0]])
		b.WriteString(html[t[0]:t[1]])
		last = t[1]
	}
	mark(html[last:])
	return b.String()
}

// qAnswerFacts is the <summary> line after the engine mark: run, position, companies named.
// The icon after it (named / not named) is drawn by the template.
func qAnswerFacts(x Response) []qFact {
	f := []qFact{{Text: fmt.Sprintf("run %d", x.Run)}}
	if x.TargetNamed && x.TargetRank != nil {
		f = append(f, qFact{Text: fmt.Sprintf("#%d", *x.TargetRank), Title: fmt.Sprintf("named at position %d", *x.TargetRank)})
	}
	if n := len(x.Brands); n > 0 {
		f = append(f, qFact{Text: fmt.Sprintf("%d cos", n), Title: fmt.Sprintf("%d %s named", n, qPlural(n, "company", "companies"))})
	}
	return f
}

type qFact struct{ Text, Title string }

func qCell(c [2]int) string {
	if c[1] == 0 {
		return "none"
	}
	return fmt.Sprintf("%d/%d", c[0], c[1])
}

func qOf(named, total int) string { return fmt.Sprintf("%d of %d", named, total) }

func qLink(vm VM, q, set string) string {
	v := url.Values{}
	if q != "" {
		v.Set("q", q)
	}
	if set != "" {
		v.Set("set", set)
	}
	u := vm.CBase + "/queries/"
	if len(v) > 0 {
		u += "?" + v.Encode()
	}
	return withRun(vm, u)
}

func qChip(on bool) string {
	if on {
		return "filter-chip active"
	}
	return "filter-chip"
}

func qPageLink(vm VM, page, frag string) string {
	u := vm.CBase + "/" + page + "/"
	if frag != "" {
		return withRun(vm, u) + "#" + frag
	}
	return withRun(vm, u)
}

// prevNext are the neighbours of a query in brief order.
func (r *Run) prevNext(id string) (prev, next string) {
	for i, q := range r.Brief.Queries {
		if q.ID == id {
			if i > 0 {
				prev = r.Brief.Queries[i-1].ID
			}
			if i+1 < len(r.Brief.Queries) {
				next = r.Brief.Queries[i+1].ID
			}
		}
	}
	return
}

// qSetLink selects a query set and keeps the chosen state chip.
func qSetLink(vm VM, set string) string {
	v := url.Values{"set": {set}}
	if st := vm.Filter.State(); st != "" {
		v.Set("f", st)
	}
	return vm.CBase + "/queries/?" + v.Encode()
}

// draftCounts: unit check for the chips, which count queries while the Overview
// counts drafts. A draft serves several queries, so both numbers are right.
func (r *Run) draftCounts() (ready, needs int) {
	for _, d := range r.Fixes.Drafts {
		if d.Approval.State != "" && d.Approval.State != "pending" {
			continue
		}
		switch d.Status {
		case "ready":
			ready++
		case "needs_facts":
			needs++
		}
	}
	return
}

func qUnitNote(r *Run, c QueryCounts) string {
	ready, needs := r.draftCounts()
	if ready+needs == 0 {
		return ""
	}
	return fmt.Sprintf("The chips count queries. %d %s %s and %d %s %s, and each serves several queries.",
		ready, qPlural(ready, "draft", "drafts"), "ready to approve", needs, qPlural(needs, "draft", "drafts"), "need facts")
}
