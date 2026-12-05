package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Competitors and sources page: the result each business already gets from the assistants.
// The model is in competitors.go; this file holds the small helpers the page and Overview share.

type engineRow struct {
	Name string
	R    Rate
}

func engineRows(r *Run) []engineRow {
	out := make([]engineRow, 0, len(r.Vis.PerEngine))
	for n, v := range r.Vis.PerEngine {
		out = append(out, engineRow{n, v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func topCompetitors(r *Run, n int) []Rate {
	c := append([]Rate(nil), r.Vis.Competitors...)
	sort.SliceStable(c, func(i, j int) bool { return c[i].Rate > c[j].Rate })
	if len(c) > n {
		c = c[:n]
	}
	return c
}

// namedOf is "17 of 30".
func namedOf(r Rate) string { return fmt.Sprintf("%d of %d", r.Named, r.Total) }

// engineChange is "5 of 30 → 25 of 30" for an engine both runs measured, from comparison.json.
func engineChange(vm VM, engine string) (before, after, verdict string, ok bool) {
	if vm.Run.Cmp == nil {
		return "", "", "", false
	}
	b, ok := vm.Run.Cmp.PerEngine[engine]
	if !ok {
		return "", "", "", false
	}
	return namedOf(Rate{Named: b.Baseline.Named, Total: b.Baseline.Total}), namedOf(Rate{Named: b.Later.Named, Total: b.Later.Total}), verdictWords(b.Verdict), true
}

// engineLine is the one line the page keeps from the per-engine table: "ChatGPT 0 of 30" per engine,
// "5 of 30 → 25 of 30 (outside the noise)" when the run has a comparison.
func engineLine(vm VM) []string {
	var out []string
	for _, e := range engineRows(vm.Run) {
		s := visEngine(e.Name) + " " + namedOf(e.R)
		if before, after, verdict, ok := engineChange(vm, e.Name); ok {
			s = visEngine(e.Name) + " " + before + " → " + after + " (" + verdict + ")"
		}
		out = append(out, s)
	}
	return out
}

func visHeadline(r *Run) string {
	o := r.Vis.Overall
	return fmt.Sprintf("%s was named in %d of %d answers.", r.Brief.Business.Name, o.Named, o.Total)
}

var visEngineNames = map[string]string{"chatgpt": "ChatGPT", "claude": "Claude", "gemini": "Gemini", "perplexity": "Perplexity"}

// visEngine is the proper name of an engine key.
func visEngine(e string) string {
	if n, ok := visEngineNames[e]; ok {
		return n
	}
	return e
}

var (
	mdLinkRE = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)
	mdMarkRE = regexp.MustCompile(`\*\*|__`)
)

// plainQuote drops markdown marks from a quote for display (bold, link targets); the words are the answer's.
func plainQuote(s string) string {
	return strings.TrimSpace(mdMarkRE.ReplaceAllString(mdLinkRE.ReplaceAllString(s, "$1"), ""))
}

// pctOf is a share as a whole percent for a bar width.
func pctOf(n, of int) int {
	if of <= 0 {
		return 0
	}
	return n * 100 / of
}

// kindWords is a diagnosis source kind ("review_marketplace") as words.
func kindWords(k string) string { return strings.ReplaceAll(k, "_", " ") }
