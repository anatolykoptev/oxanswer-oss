package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/anatolykoptev/go-panel/components"
)

// Gaps page ("why"): crawlability, why competitors win each job, and the
// third-party sources the assistants cite.

// Source is one entry of diagnosis.json sources[]: a third-party site the
// engines cite, and whether and how the target can be listed there.
type Source struct {
	Domain         string   `json:"domain"`
	Citations      int      `json:"citations"`
	Kind           string   `json:"kind"`
	TargetListed   string   `json:"target_listed"`
	HowToGetListed string   `json:"how_to_get_listed"`
	SubmissionURL  *string  `json:"submission_url"`
	WorthIt        string   `json:"worth_it"`
	NamedAlongside []string `json:"named_alongside"`
	QueryIDs       []string `json:"query_ids"`
}

func blockedBots(d Diagnosis) []string {
	var out []string
	for b, st := range d.Crawl.Bots {
		if st != "allowed" {
			out = append(out, b+": "+st)
		}
	}
	sort.Strings(out)
	return out
}

func botLines(d Diagnosis) []string {
	var out []string
	for b, st := range d.Crawl.Bots {
		out = append(out, b+": "+st)
	}
	sort.Strings(out)
	return out
}

func schemaLine(d Diagnosis) string {
	if len(d.Crawl.SchemaTypes) == 0 {
		return "none"
	}
	return strings.Join(d.Crawl.SchemaTypes, ", ")
}

// crawlSummary is one plain sentence: "All 10 AI crawlers allowed, llms.txt and
// sitemap present, 7 schema types."
func crawlSummary(d Diagnosis) string {
	n := len(d.Crawl.Bots)
	var parts []string
	if blocked := len(blockedBots(d)); blocked == 0 {
		parts = append(parts, fmt.Sprintf("All %d AI crawlers allowed", n))
	} else {
		parts = append(parts, fmt.Sprintf("%d of %d AI crawlers not allowed", blocked, n))
	}
	switch {
	case d.Crawl.LLMSTxt && d.Crawl.Sitemap:
		parts = append(parts, "llms.txt and sitemap present")
	case d.Crawl.LLMSTxt:
		parts = append(parts, "llms.txt present, no sitemap")
	case d.Crawl.Sitemap:
		parts = append(parts, "sitemap present, no llms.txt")
	default:
		parts = append(parts, "no llms.txt and no sitemap")
	}
	parts = append(parts, fmt.Sprintf("%d schema types", len(d.Crawl.SchemaTypes)))
	return strings.Join(parts, ", ") + "."
}

// crawlProblem is true when the summary should be a notice, not a line.
func crawlProblem(d Diagnosis) bool {
	return len(blockedBots(d)) > 0
}

func blockedNotice(d Diagnosis) components.Notice {
	b := blockedBots(d)
	if len(b) == 0 {
		return components.Notice{}
	}
	return components.Notice{Level: components.NoticeDanger, Title: "AI crawlers are blocked.",
		Text: strings.Join(b, "; ") + ". The assistants cannot read the site for these."}
}

func coverageLabel(c string) string {
	switch c {
	case "ANSWERS":
		return "Page answers it"
	case "PARTIAL":
		return "Page partly answers it"
	case "NONE":
		return "No page answers it"
	}
	return "Coverage unknown"
}

func coverageSentence(c string, n int) string {
	switch c {
	case "ANSWERS":
		return fmt.Sprintf("%d jobs where the page already answers the question", n)
	case "PARTIAL":
		return fmt.Sprintf("%d jobs where the page partly answers the question", n)
	case "NONE":
		return fmt.Sprintf("%d jobs with no page that answers the question", n)
	}
	return fmt.Sprintf("%d jobs", n)
}

// gapsUniform reports whether every gap has the same coverage (then it is the
// list's subtitle, not a badge on each row).
func gapsUniform(gs []Gap) bool {
	for _, g := range gs {
		if g.Coverage != gs[0].Coverage {
			return false
		}
	}
	return true
}

func topGaps(r *Run, n int) []Gap {
	g := append([]Gap(nil), r.Diag.Gaps...)
	rank := map[string]int{"NONE": 0, "PARTIAL": 1, "ANSWERS": 2}
	sort.SliceStable(g, func(i, j int) bool { return rank[g[i].Coverage] < rank[g[j].Coverage] })
	if len(g) > n {
		g = g[:n]
	}
	return g
}

// gapFix is the page fix planned for a gap (same job; listing fixes belong to
// sources, not to a job's page).
func gapFix(r *Run, g Gap) (Action, bool) {
	for _, a := range r.Diag.Actions {
		if a.Job == g.Job && a.Kind != "listing" {
			return a, true
		}
	}
	// the job text can differ between gap and action: fall back to the page
	// fix that shares the most queries with the gap
	best, bestN := Action{}, 0
	for _, a := range r.Diag.Actions {
		if a.Kind == "listing" {
			continue
		}
		n := 0
		for _, q := range a.QueryIDs {
			for _, gq := range g.QueryIDs {
				if q == gq {
					n++
				}
			}
		}
		if n > bestN {
			best, bestN = a, n
		}
	}
	return best, bestN > 0
}

// draftState is the fix's state in words, from fixes.json.
func draftState(r *Run, actionID string) string {
	for _, d := range r.Fixes.Drafts {
		if d.ActionID != actionID {
			continue
		}
		switch {
		case d.Approval.State == "approved":
			return "approved"
		case d.Approval.State == "rejected":
			return "rejected"
		case d.Status == "needs_facts":
			return "needs facts"
		case d.Status == "blocked":
			return "blocked"
		}
		return "ready"
	}
	return ""
}

func fixHref(vm VM, actionID string) string {
	return withRun(vm, vm.CBase+"/fixes/") + "#fix-" + actionID
}

func gapRow(vm VM, g Gap, uniform bool) components.QueueRow {
	row := components.QueueRow{
		ID:        "",
		Title:     g.Job,
		Secondary: clampWords(g.Why, 240),
	}
	if !uniform {
		row.Badge = coverageLabel(g.Coverage)
	}
	if a, ok := gapFix(vm.Run, g); ok {
		row.Actions = []components.RowAction{{Label: "Open fix", Variant: components.VariantSecondary, Href: fixHref(vm, a.ID)}}
	}
	return row
}

// clampWords returns s whole: the owner bans cutting content with an ellipsis,
// so the length argument is kept only for the call sites.
func clampWords(s string, _ int) string { return s }

func provenanceKind(k string) string {
	switch k {
	case "cited_source":
		return "Cited page"
	case "live_page":
		return "Our page"
	case "competitor_page":
		return "Competitor page"
	}
	return sourceKind(k)
}

func sourceKind(k string) string {
	if k == "" {
		return ""
	}
	return strings.ToUpper(k[:1]) + strings.ReplaceAll(k[1:], "_", " ")
}

// sourceKindIcon is the icon of a source type, with the word as its label; ok is false for another or empty
// kind, which keeps its word.
func sourceKindIcon(k string) (IconName, string, bool) {
	n := strings.ToLower(strings.ReplaceAll(k, "_", " "))
	switch {
	case strings.Contains(n, "review"):
		return IcStar, "review site", true
	case strings.Contains(n, "directory"):
		return IcBookOpen, "directory", true
	case strings.Contains(n, "community"), strings.Contains(n, "forum"), strings.Contains(n, "reddit"):
		return IcUsers, "community", true
	case strings.Contains(n, "press"), strings.Contains(n, "news"):
		return IcNewspaper, "press", true
	case strings.Contains(n, "official"), strings.Contains(n, "dealer"), strings.Contains(n, "brand"):
		return IcBuilding2, "official site", true
	case strings.Contains(n, "own site"), strings.Contains(n, "company"):
		return IcHouse, "own site", true
	}
	return "", "", false
}

// listedIcon is the icon of the "target listed" answer: listed, not listed (not a failure), unknown.
func listedIcon(s string) (IconName, string) {
	switch s {
	case "yes":
		return IcCheck, "listed"
	case "no":
		return IcMinus, "not listed"
	}
	return IcCircleDotDashed, "unknown"
}

// gapFacts is the icon line under a gap row: queries served, and the fix state when there is one.
func gapFacts(vm VM, g Gap) []fxFact {
	f := []fxFact{{Icon: IcSearch, Text: fmt.Sprint(len(g.QueryIDs)), Label: plural(len(g.QueryIDs), "query", "queries")}}
	if a, ok := gapFix(vm.Run, g); ok {
		if st := draftState(vm.Run, a.ID); st != "" {
			if strings.Contains(st, "needs") {
				f = append(f, fxFact{Icon: IcCircleQuestionMark, Text: "needs facts", Label: "fix needs facts"})
			} else {
				f = append(f, fxFact{Text: "fix " + st, Label: "fix " + st})
			}
		}
	}
	return f
}

func listedLabel(s string) string {
	switch s {
	case "yes":
		return "Yes"
	case "no":
		return "No"
	}
	return "Unknown"
}

// listingAction is the fix that gets the target listed on a source's domain.
func listingAction(r *Run, domain string) (Action, bool) {
	for _, a := range r.Diag.Actions {
		if a.Kind == "listing" && a.SourceDomain == domain {
			return a, true
		}
	}
	return Action{}, false
}

func sourcesSorted(r *Run) []Source {
	s := append([]Source(nil), r.Diag.Sources...)
	sort.SliceStable(s, func(i, j int) bool { return s[i].Citations > s[j].Citations })
	return s
}
