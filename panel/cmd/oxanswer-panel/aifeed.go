package main

// Live: which AI assistants are reading the site right now. The data is live.json, written every minute by
// the host's collector (oxanswer/traffic/livefeed.py, deploy/live-feed.sh) next to the traffic snapshots:
//
//	companies/<domain>/live.json    {"generated_at", "events":[{t,agent,kind,path}], "counts":{"24h":{agent:{...}},"7d":{...}}}
//
// It holds only the time, the assistant and the page. The weekly trend and the call taps are not read from
// live.json: they come from trafficModel, the same code the AI traffic page uses.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/anatolykoptev/go-panel/components"
)

const (
	liveFeedFile    = "live.json"
	liveStaleAfter  = 10 * time.Minute
	liveRecentReads = 5 // reads in the "Last read" list before "Show all"
	liveTopPages    = 3 // pages in the "read most" bar list
	liveWindowDays  = 4 // the hero window: four non-overlapping 24 h buckets
	liveKindDeep    = "deep"
	liveHeadlineID  = "chatgpt-user" // an id in ai_sources.json; the AI traffic page charts its weekly deep fetches
	liveTrendKey    = "agent:" + liveHeadlineID + ":deep"
	liveTrendUnit   = "deep fetches"
	liveTapsMine    = "chatgpt"
	liveFooter      = "From your site's server log: the time, the assistant and the page. No visitor data."
	liveNoneYet     = "No live feed from the server yet."
	liveClockLayout = "Jan 2, 15:04 UTC"
)

// liveBucketLabels name the hero columns, oldest first: hours before now.
var liveBucketLabels = [liveWindowDays]string{"72–96 h", "48–72 h", "24–48 h", "0–24 h"}

type liveEvent struct {
	T     string `json:"t"`
	Agent string `json:"agent"`
	Kind  string `json:"kind"`
	Path  string `json:"path"`
}

type liveDoc struct {
	GeneratedAt string      `json:"generated_at"`
	Events      []liveEvent `json:"events"`
	// Pages: deep fetches per page path by window ("7d", "prev7d", "30d"); paths only.
	Pages map[string]map[string]int `json:"pages"`
}

// LiveFeed is live.json as read: Doc is nil when the file is missing or does not parse.
type LiveFeed struct {
	Doc *liveDoc
	At  time.Time // generated_at
}

func liveFeedPath(runsRoot, domain string) string {
	return filepath.Join(runsRoot, "companies", domain, liveFeedFile)
}

func hasLiveFeed(runsRoot, domain string) bool {
	if !domainRE.MatchString(domain) {
		return false
	}
	_, err := os.Stat(liveFeedPath(runsRoot, domain))
	return err == nil
}

func loadLiveFeed(runsRoot, domain string) LiveFeed {
	var f LiveFeed
	if !domainRE.MatchString(domain) {
		return f
	}
	b, err := os.ReadFile(liveFeedPath(runsRoot, domain))
	if err != nil {
		return f
	}
	var d liveDoc
	if json.Unmarshal(b, &d) != nil {
		return f
	}
	f.Doc = &d
	f.At, _ = time.Parse(time.RFC3339, d.GeneratedAt)
	return f
}

// liveRead is one deep fetch by an on-demand assistant.
type liveRead struct {
	At          time.Time
	Ago, Clock  string
	Agent, Path string
}

// liveCount is a name (a page path or an assistant) with how often it was read in the window.
type liveCount struct {
	Key   string
	Count int
}

// AIFeedView is the Live page's view-model, built by aiFeedModel.
//
// TODO(data): live.json carries no cap flag, so "all N reads" is only as complete as the collector's event list;
// if it is capped the headline undercounts. TODO(data): times are shown relative; a business time zone field
// is needed before any clock time is printed.
type AIFeedView struct {
	StatusLine string              // one line when the feed is missing or stale; empty when fresh
	Reads      []liveRead          // newest first, every read inside the 4-day window
	Total      int                 // len(Reads): the scale of every bar on the page
	Buckets    [liveWindowDays]int // reads per 24 h bucket, oldest first
	ByAgent    []liveCount         // assistants by reads, most first
	Most       []liveCount         // pages read more than once, most first, at most liveTopPages
	OnceCount  int                 // pages read exactly once
	Footer     string
}

// ago says how long before now: "just now", "4 min ago", "3 h ago", "2 days ago".
func ago(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	}
	return fmt.Sprintf("%d days ago", int(d.Hours()/24))
}

// aiFeedModel turns live.json into the page. Pure: the clock is a parameter.
func aiFeedModel(f LiveFeed, t Traffic, now time.Time) AIFeedView {
	v := AIFeedView{Footer: liveFooter}
	switch {
	case f.Doc == nil:
		v.StatusLine = liveNoneYet
	case f.At.IsZero() || now.Sub(f.At) > liveStaleAfter:
		v.StatusLine = "The live feed stopped updating " + staleSince(now, f.At) + "; these are the last known events."
	}
	if f.Doc == nil {
		return v
	}
	label := map[string]string{}
	onDemand := map[string]bool{}
	for _, a := range t.List.Agents {
		label[a.ID] = a.Label
		onDemand[a.ID] = a.OnDemand
	}
	window := time.Duration(liveWindowDays) * 24 * time.Hour
	for _, e := range f.Doc.Events {
		at, err := time.Parse(time.RFC3339, e.T)
		if err != nil || e.Kind != liveKindDeep || !onDemand[e.Agent] || at.After(now) || now.Sub(at) >= window {
			continue
		}
		v.Reads = append(v.Reads, liveRead{At: at, Ago: ago(now, at), Clock: at.UTC().Format(liveClockLayout), Agent: label[e.Agent], Path: e.Path})
		v.Buckets[liveWindowDays-1-int(now.Sub(at)/(24*time.Hour))]++
	}
	sort.SliceStable(v.Reads, func(i, j int) bool { return v.Reads[i].At.After(v.Reads[j].At) })
	v.Total = len(v.Reads)
	pages, agents := map[string]int{}, map[string]int{}
	for _, r := range v.Reads {
		pages[r.Path]++
		agents[assistantName(r.Agent)]++
	}
	v.ByAgent = rankReads(agents, len(agents))
	for _, p := range rankReads(pages, len(pages)) {
		switch {
		case p.Count == 1:
			v.OnceCount++
		case len(v.Most) < liveTopPages:
			v.Most = append(v.Most, p)
		}
	}
	return v
}

// rankReads sorts a count map most first (ties by key, so the page does not shuffle between polls) and keeps n.
func rankReads(m map[string]int, n int) []liveCount {
	out := make([]liveCount, 0, len(m))
	for k, c := range m {
		out = append(out, liveCount{k, c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Key < out[j].Key
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

func staleSince(now, at time.Time) string {
	if at.IsZero() {
		return "(its time is unreadable)"
	}
	return ago(now, at)
}

// agoWords is ago() spelled for a sentence: "1 hour ago", "3 hours ago".
func agoWords(now, t time.Time) string {
	if h := int(now.Sub(t).Hours()); h >= 1 && h < 48 {
		if h == 1 {
			return "1 hour ago"
		}
		return fmt.Sprintf("%d hours ago", h)
	}
	return ago(now, t)
}

// liveUpdated is the "Updated 2 min ago" line under the live block, from live.json's generated_at.
func liveUpdated(f LiveFeed, now time.Time) string {
	if f.At.IsZero() {
		return ""
	}
	return "Updated " + ago(now, f.At)
}

// liveHeadline answers the page in one sentence across the whole window.
func liveHeadline(v AIFeedView) string {
	if v.Total == 0 {
		return "No AI assistant has read your site in the last " + strconv.Itoa(liveWindowDays) + " days"
	}
	return "AI read your site " + plural(v.Total, "time", "times") + " in the last " + strconv.Itoa(liveWindowDays) + " days"
}

// liveSub is the line under the headline: who read, or what to expect while nothing did.
func liveSub(v AIFeedView) string {
	switch {
	case v.Total == 0:
		return "When one does, each read shows here with the assistant and the page."
	case len(v.ByAgent) == 1:
		return "All " + plural(v.Total, "read", "reads") + " came from " + v.ByAgent[0].Key + "."
	}
	var parts []string
	for _, a := range v.ByAgent {
		parts = append(parts, a.Key+" "+strconv.Itoa(a.Count))
	}
	return strings.Join(parts, ", ") + "."
}

// liveColumns is the hero chart: reads per 24 h bucket, one grey series, no current column (accent means you).
func liveColumns(v AIFeedView) components.Columns {
	c := components.Columns{Current: -1}
	for i, n := range v.Buckets {
		c.Series = append(c.Series, components.Column{Label: liveBucketLabels[i], Value: n})
	}
	return c
}

// liveMostBars scales every bar to ALL reads in the window (3 of 15 is a fifth of the track), never to the leader.
func liveMostBars(vm VM, v AIFeedView) components.BarList {
	b := components.BarList{Total: v.Total}
	for _, p := range v.Most {
		b.Rows = append(b.Rows, components.BarRow{Label: livePageTitle(vm, p.Key), Count: p.Count})
	}
	return b
}

// liveMostNote is the footer of the "read most" group.
func liveMostNote(v AIFeedView) string {
	s := "Bars show the share of all " + strconv.Itoa(v.Total) + " reads."
	if v.OnceCount > 0 {
		s = plural(v.OnceCount, "more page was", "more pages were") + " read once. " + s
	}
	return s
}

// liveReadRows lists reads[from:to]; the assistant is named only when it is not the same for every read.
func liveReadRows(vm VM, v AIFeedView, from, to int) []components.ListRow {
	to = min(to, len(v.Reads))
	var rows []components.ListRow
	for _, r := range v.Reads[from:to] {
		row := components.ListRow{Title: livePageTitle(vm, r.Path), Value: r.Ago}
		if len(v.ByAgent) > 1 {
			row.Secondary = assistantName(r.Agent)
		}
		rows = append(rows, row)
	}
	return rows
}

// liveHoleRows is the pages-that-miss list: the gap as the second line, a Fix link as the one action.
func liveHoleRows(in LiveInsights) []components.ListRow {
	var rows []components.ListRow
	for _, h := range in.Holes {
		rows = append(rows, components.ListRow{
			Title:     h.Label,
			Secondary: "Missing: " + h.Gap + " · read " + strconv.Itoa(h.Fetches30) + "× in 30 days",
			Action:    &components.RowAction{Label: "Fix", Variant: components.VariantGhost, Href: h.Href},
		})
	}
	return rows
}

func liveUnseenRows(in LiveInsights, from, to int) []components.ListRow {
	to = min(to, len(in.Unseen))
	var rows []components.ListRow
	for _, r := range in.Unseen[from:to] {
		rows = append(rows, components.ListRow{Title: r.Label})
	}
	return rows
}

func holeVerb(n int) string {
	if n == 1 {
		return "misses"
	}
	return "miss"
}
