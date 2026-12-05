package main

// The Live page's three money blocks, all derived from data already on disk: live.json "pages" (deep fetches
// per path by window), the run's diagnosis (gaps and actions with a target page), its site inventory and fixes.

import (
	"fmt"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/anatolykoptev/go-panel/components"
)

const (
	insightTopPages = 6
	liveUnseenShown = 5
	insightLabelMax = 64
	insightGapMax   = 110
)

// invPage is one page of raw/diagnose/inventory.json: what diagnose stores about the site's own pages.
type invPage struct {
	URL    string   `json:"url"`
	Status int      `json:"status"`
	Title  string   `json:"title"`
	H1     []string `json:"h1"`
}

func loadInventory(runsRoot, runID string) []invPage {
	if runID == "" || strings.ContainsAny(runID, `/\`) {
		return nil
	}
	var inv []invPage
	readJSON(filepath.Join(runsRoot, runID, "raw", "diagnose", "inventory.json"), &inv)
	return inv
}

type askedRow struct {
	Label, Path string
	This, Prev  int
	Delta       string
	Trend       components.Trend
}

type holeRow struct {
	Label, Path, Gap, Href string
	Fetches30              int
}

type unseenRow struct{ Label, Path string }

// LiveInsights is the view-model of the three blocks above the feed.
type LiveInsights struct {
	Has         bool // live.json carries per-page windows
	Asked       []askedRow
	WeekTotal   int
	PrevTotal   int
	Holes       []holeRow
	Unseen      []unseenRow
	UnseenCount int
	KPIs        []components.KPI
}

// livePath is the pageKey of a live.json path on the company's site.
func livePageKey(domain, path string) string { return pageKey("https://" + domain + path) }

// slugLabel makes "/services/ecu-programming-coding" readable: "Ecu programming coding".
func slugLabel(path string) string {
	p := strings.Trim(path, "/")
	if p == "" {
		return "Home page"
	}
	p = p[strings.LastIndex(p, "/")+1:]
	p = strings.ReplaceAll(strings.ReplaceAll(p, "-", " "), "_", " ")
	r, n := utf8.DecodeRuneInString(p)
	return strings.ToUpper(string(r)) + p[n:]
}

func liveClip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// pageLabel is the business's own name for a page: its H1, else the title before the brand, else the slug.
func pageLabel(p *invPage, path string) string {
	if p != nil {
		if len(p.H1) > 0 && strings.TrimSpace(p.H1[0]) != "" {
			return liveClip(p.H1[0], insightLabelMax)
		}
		if t := strings.TrimSpace(strings.SplitN(p.Title, " | ", 2)[0]); t != "" {
			return liveClip(t, insightLabelMax)
		}
	}
	return slugLabel(path)
}

func deltaText(this, prev int) (string, components.Trend) {
	switch {
	case prev == 0 && this > 0:
		return "new", components.TrendNew
	case this > prev:
		return fmt.Sprintf("+%d", this-prev), components.TrendUp
	case this < prev:
		return fmt.Sprintf("−%d", prev-this), components.TrendDown
	}
	return "no change", components.TrendNone
}

// liveInsights joins what AI fetched with what the diagnosis says is missing. Pure.
func liveInsights(vm VM) LiveInsights {
	var in LiveInsights
	doc := vm.AIFeed.Doc
	if doc == nil || doc.Pages == nil || vm.Run == nil {
		return in
	}
	in.Has = true
	domain := vm.Run.Brief.Business.Domain
	inv := map[string]*invPage{}
	for i := range vm.AIInv {
		if vm.AIInv[i].Status == 200 {
			inv[pageKey(vm.AIInv[i].URL)] = &vm.AIInv[i]
		}
	}
	// Window counts by page key (paths that differ only in a trailing slash or case of host merge).
	win := func(w string) (map[string]int, map[string]string) {
		c, shown := map[string]int{}, map[string]string{}
		for path, n := range doc.Pages[w] {
			k := livePageKey(domain, path)
			c[k] += n
			shown[k] = path
		}
		return c, shown
	}
	w7, p7 := win("7d")
	wp, pp := win("prev7d")
	w30, p30 := win("30d")
	label := func(k, path string) string { return pageLabel(inv[k], path) }

	keys := map[string]bool{}
	for k := range w7 {
		keys[k] = true
	}
	for k := range wp {
		keys[k] = true
	}
	for k := range keys {
		path := p7[k]
		if path == "" {
			path = pp[k]
		}
		d, tr := deltaText(w7[k], wp[k])
		in.Asked = append(in.Asked, askedRow{Label: label(k, path), Path: path, This: w7[k], Prev: wp[k], Delta: d, Trend: tr})
		in.WeekTotal += w7[k]
		in.PrevTotal += wp[k]
	}
	sort.Slice(in.Asked, func(i, j int) bool {
		a, b := in.Asked[i], in.Asked[j]
		if a.This != b.This {
			return a.This > b.This
		}
		return a.Path < b.Path
	})
	if len(in.Asked) > insightTopPages {
		in.Asked = in.Asked[:insightTopPages]
	}

	// Demand plus a hole: a page AI fetched in 30 days that a gap or an action names as its target.
	actionFor := map[string]string{}
	for _, a := range vm.Run.Diag.Actions {
		if a.TargetURL != "" {
			if _, ok := actionFor[pageKey(a.TargetURL)]; !ok {
				actionFor[pageKey(a.TargetURL)] = a.ID
			}
		}
	}
	seenHole := map[string]bool{}
	add := func(k, gap string) {
		if seenHole[k] || w30[k] == 0 {
			return
		}
		seenHole[k] = true
		href := withRun(vm, companyBase(vm)+"/why/")
		if id, ok := actionFor[k]; ok {
			href = vm.fixURL(id)
		}
		in.Holes = append(in.Holes, holeRow{Label: label(k, p30[k]), Path: p30[k], Gap: liveClip(gap, insightGapMax), Href: href, Fetches30: w30[k]})
	}
	for _, g := range vm.Run.Diag.Gaps {
		if g.TargetPageURL == "" {
			continue
		}
		gap := g.Job
		if len(g.MissingOnTarget) > 0 {
			gap = g.MissingOnTarget[0]
		}
		add(pageKey(g.TargetPageURL), gap)
	}
	for _, a := range vm.Run.Diag.Actions {
		if a.TargetURL != "" {
			add(pageKey(a.TargetURL), a.Title)
		}
	}
	sort.SliceStable(in.Holes, func(i, j int) bool { return in.Holes[i].Fetches30 > in.Holes[j].Fetches30 })

	// Invisible: site pages with zero AI fetches in 30 days (home is never a deep fetch, so it is not listed).
	var unseen []unseenRow
	seenKey := map[string]bool{}
	for i := range vm.AIInv {
		p := &vm.AIInv[i]
		k := pageKey(p.URL)
		u, err := url.Parse(p.URL)
		if err != nil || pageKey("https://"+domain) != strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") {
			continue // another host, or not a URL
		}
		path := strings.TrimRight(u.EscapedPath(), "/")
		if p.Status != 200 || path == "" || seenKey[k] || w30[k] > 0 {
			continue
		}
		seenKey[k] = true
		unseen = append(unseen, unseenRow{Label: pageLabel(p, path), Path: path})
	}
	sort.Slice(unseen, func(i, j int) bool { return unseen[i].Path < unseen[j].Path })
	in.UnseenCount = len(unseen)
	in.Unseen = unseen

	d, tr := deltaText(in.WeekTotal, in.PrevTotal)
	in.KPIs = []components.KPI{
		{Label: "Questions AI answered from your site this week", Value: fmt.Sprint(in.WeekTotal), Delta: d + " vs last week", Trend: tr},
		{Label: "Pages AI reads that miss what buyers ask", Value: fmt.Sprint(len(in.Holes)), Note: "pages to fix next"},
		{Label: "Pages AI hasn't opened in 30 days", Value: fmt.Sprint(in.UnseenCount), Note: "invisible pages"},
	}
	return in
}

// livePageTitle is the business's own name for a path (inventory H1/title), else the slug.
func livePageTitle(vm VM, path string) string {
	domain := vm.Run.Brief.Business.Domain
	k := livePageKey(domain, path)
	for i := range vm.AIInv {
		if vm.AIInv[i].Status == 200 && pageKey(vm.AIInv[i].URL) == k {
			return pageLabel(&vm.AIInv[i], path)
		}
	}
	return slugLabel(path)
}

// assistantName is the display name of a bot user-agent: "ChatGPT-User" shows as "ChatGPT".
func assistantName(a string) string { return strings.TrimSuffix(a, "-User") }
