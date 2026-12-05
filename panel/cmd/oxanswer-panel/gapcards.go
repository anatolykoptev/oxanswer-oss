package main

import (
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/anatolykoptev/go-panel/components"
)

// Gap cards: each gap as one card that answers "who wins, what they say that we do not, what to do".
// Every field comes from diagnosis.json / visibility.json / interview.json / fixes.json; the only
// derivation is splitting prose into sentences when the structured fields are empty.

type gapComp struct{ Name, Href string }

type gapStep struct {
	Label, Href string
	Primary     bool
}

type gapQuote struct{ Text, Host, URL string }

type gapCard struct {
	Gap         Gap
	Title       string
	Competitors []gapComp
	CitedPages  []gapComp // competitor pages cited, when no competitor name is known
	They        []gapQuote
	TheyProse   []string
	You         []string
	Questions   []string
	Step        gapStep
	StepNote    string
	Open        int
}

// gapTitle is the job up to its first clause break; the full job goes in the title attribute.
func gapTitle(job string) string {
	for _, sep := range []string{", ", " including ", " (", ": "} {
		if i := strings.Index(job, sep); i > 12 {
			return job[:i]
		}
	}
	return job
}

func openQuestionsFor(r *Run, actionID string) int {
	n := 0
	for _, q := range r.Questions {
		if answerFor(r, q.ID).Answer != "" || !q.Blocks {
			continue
		}
		for _, a := range q.ActionIDs {
			if a == actionID {
				n++
				break
			}
		}
	}
	return n
}

func openBlocking(r *Run) int {
	n := 0
	for _, q := range r.Questions {
		if q.Blocks && answerFor(r, q.ID).Answer == "" {
			n++
		}
	}
	return n
}

// sentences splits prose on sentence ends; no wording changes.
func sentences(s string) []string {
	var out []string
	start := 0
	rs := []rune(s)
	for i, c := range rs {
		if (c == '.' || c == '!' || c == '?') && (i+1 == len(rs) || rs[i+1] == ' ') {
			if t := strings.TrimSpace(string(rs[start : i+1])); t != "" {
				out = append(out, t)
			}
			start = i + 1
		}
	}
	if t := strings.TrimSpace(string(rs[start:])); t != "" {
		out = append(out, t)
	}
	return out
}

func compKeyHost(name, rawURL string) bool {
	k := nameKey(name)
	h := nonAlnum.ReplaceAllString(strings.ToLower(hostOf(rawURL)), "")
	return k != "" && strings.Contains(h, k)
}

func buildGapCard(vm VM, g Gap) gapCard {
	r := vm.Run
	c := gapCard{Gap: g, Title: gapTitle(g.Job)}
	targetHost := hostOf(g.TargetPageURL)
	if g.TargetPageURL == "" {
		targetHost = ""
	}
	// competitor pages: every url the gap cites that is not ours
	var theirs []string
	seen := map[string]bool{}
	add := func(u string) {
		if u == "" || seen[u] || r.ownsHost(hostOf(u)) || (targetHost != "" && hostOf(u) == targetHost) {
			return
		}
		seen[u] = true
		theirs = append(theirs, u)
	}
	for _, u := range g.EvidenceURLs {
		add(u)
	}
	for _, p := range g.Provenance {
		if p.SourceKind != "live_page" {
			add(p.URL)
		}
	}
	// names the assistants give instead, from visibility.json per_query
	best := map[string]float64{}
	for _, qid := range g.QueryIDs {
		for _, pq := range r.Vis.PerQuery {
			if pq.QueryID != qid {
				continue
			}
			for _, tc := range pq.TopCompetitors {
				if tc.Rate > best[tc.Name] {
					best[tc.Name] = tc.Rate
				}
			}
		}
	}
	names := make([]string, 0, len(best))
	for n := range best {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		if best[names[i]] != best[names[j]] {
			return best[names[i]] > best[names[j]]
		}
		return names[i] < names[j]
	})
	if len(names) > 5 {
		names = names[:5]
	}
	for _, n := range names {
		co := gapComp{Name: n}
		for _, u := range theirs {
			if compKeyHost(n, u) {
				co.Href = u
				break
			}
		}
		c.Competitors = append(c.Competitors, co)
	}
	if len(c.Competitors) == 0 {
		for _, u := range theirs {
			c.CitedPages = append(c.CitedPages, gapComp{Name: hostOf(u), Href: u})
		}
	}
	// They say / You don't
	for _, p := range g.Provenance {
		if p.Verified && p.Quote != "" && (p.SourceKind == "cited_source" || p.SourceKind == "competitor_page") {
			c.They = append(c.They, gapQuote{Text: p.Quote, Host: hostOf(p.URL), URL: p.URL})
		}
	}
	c.You = append(c.You, g.MissingOnTarget...)
	if len(c.They) == 0 && len(c.You) == 0 {
		name := strings.ToLower(r.Brief.Business.Name)
		for _, s := range sentences(g.Why) {
			if name != "" && strings.Contains(strings.ToLower(s), name) {
				c.You = append(c.You, s)
			} else {
				c.TheyProse = append(c.TheyProse, s)
			}
		}
	}
	for _, qid := range g.QueryIDs {
		c.Questions = append(c.Questions, r.queryText(qid))
	}
	// next step
	if a, ok := gapFix(r, g); ok {
		st := draftState(r, a.ID)
		c.Open = openQuestionsFor(r, a.ID)
		switch {
		case st == "ready" || st == "approved":
			c.Step = gapStep{Label: "Open draft", Href: fixHref(vm, a.ID), Primary: true}
		case c.Open > 0:
			c.Step = gapStep{Label: "Answer " + plural(c.Open, "question", "questions"), Href: interviewURL(vm), Primary: true}
		default:
			c.Step = gapStep{Label: "Open fix", Href: fixHref(vm, a.ID), Primary: true}
		}
		if st != "" && st != "ready" {
			c.StepNote = "Draft: " + st
		}
	}
	return c
}

func (c gapCard) draftReady() bool { return c.Step.Label == "Open draft" }

// gapCards are the cards, most questions first, then drafts ready first.
func gapCards(vm VM) []gapCard {
	var out []gapCard
	for _, g := range vm.Run.Diag.Gaps {
		out = append(out, buildGapCard(vm, g))
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := len(out[i].Gap.QueryIDs), len(out[j].Gap.QueryIDs)
		if a != b {
			return a > b
		}
		return out[i].draftReady() && !out[j].draftReady()
	})
	return out
}

func gapKPIs(vm VM, cs []gapCard) []components.KPI {
	qs := map[string]bool{}
	ready := 0
	for _, c := range cs {
		for _, q := range c.Gap.QueryIDs {
			qs[q] = true
		}
		if c.draftReady() {
			ready++
		}
	}
	return []components.KPI{
		{Label: "Gaps", Value: fmt.Sprint(len(cs))},
		{Label: "Questions affected", Value: fmt.Sprint(len(qs))},
		{Label: "Drafts ready", Value: fmt.Sprint(ready), Href: withRun(vm, companyBase(vm)+"/fixes/")},
		{Label: "Waiting on your answers", Value: fmt.Sprint(openBlocking(vm.Run)), Href: interviewURL(vm)},
	}
}

func targetLabel(u string) string {
	if p, err := url.Parse(u); err == nil && p.Path != "" && p.Path != "/" {
		return hostOf(u) + p.Path
	}
	return hostOf(u)
}
