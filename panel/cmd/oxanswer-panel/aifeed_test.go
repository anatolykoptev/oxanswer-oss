package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

var liveNow = time.Date(2026, 12, 4, 20, 0, 0, 0, time.UTC)

func liveFixture(t *testing.T, gen time.Time, events string) LiveFeed {
	t.Helper()
	runs := t.TempDir()
	dir := filepath.Join(runs, "companies", "acme-garage.test")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	doc := `{"schema":1,"generated_at":"` + gen.Format(time.RFC3339) + `","events":` + events + `,"counts":{}}`
	if err := os.WriteFile(filepath.Join(dir, "live.json"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	if !hasLiveFeed(runs, "acme-garage.test") || hasLiveFeed(runs, "other.example") {
		t.Fatal("hasLiveFeed must be true only for a company with live.json")
	}
	f := loadLiveFeed(runs, "acme-garage.test")
	if f.Doc == nil {
		t.Fatal("live.json did not load")
	}
	return f
}

const liveEvents = `[
 {"t":"2026-12-04T19:20:00Z","agent":"chatgpt-user","kind":"deep","path":"/services/old"},
 {"t":"2026-12-04T19:56:00Z","agent":"chatgpt-user","kind":"deep","path":"/services/dme-unlock"},
 {"t":"2026-12-04T19:58:00Z","agent":"chatgpt-user","kind":"home","path":"/"},
 {"t":"2026-12-04T19:59:00Z","agent":"chatgpt-user","kind":"files","path":"/robots.txt"},
 {"t":"2026-12-04T19:50:00Z","agent":"gptbot","kind":"deep","path":"/crawled"},
 {"t":"2026-12-04T19:40:00Z","agent":"claude-user","kind":"deep","path":"/models/e90"}]`

func TestReadsAreOnDemandDeepFetchesNewestFirst(t *testing.T) {
	v := aiFeedModel(liveFixture(t, liveNow.Add(-time.Minute), liveEvents), acmeTraffic(t), liveNow)
	if v.StatusLine != "" {
		t.Errorf("a feed one minute old is fresh, got %q", v.StatusLine)
	}
	var got []string
	for _, r := range v.Reads {
		got = append(got, r.Agent+" "+r.Path+" "+r.Ago)
	}
	// Newest first; only a person's questions (on-demand agents, deep pages): no home, files or crawlers.
	want := []string{"ChatGPT-User /services/dme-unlock 4 min ago", "Claude-User /models/e90 20 min ago", "ChatGPT-User /services/old 40 min ago"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("reads %v want %v", got, want)
	}
}

func TestStaleAndMissingFeedSayOnceAndKeepLastEvents(t *testing.T) {
	old := liveFixture(t, liveNow.Add(-11*time.Minute), liveEvents)
	v := aiFeedModel(old, acmeTraffic(t), liveNow)
	if !strings.Contains(v.StatusLine, "stopped updating 11 min ago") || v.Total != 3 {
		t.Errorf("stale feed: status %q, %d reads", v.StatusLine, v.Total)
	}
	edge := aiFeedModel(liveFixture(t, liveNow.Add(-10*time.Minute), liveEvents), acmeTraffic(t), liveNow)
	if edge.StatusLine != "" {
		t.Errorf("exactly 10 minutes old is still fresh, got %q", edge.StatusLine)
	}
	missing := aiFeedModel(LiveFeed{}, acmeTraffic(t), liveNow)
	if missing.StatusLine != liveNoneYet || missing.Total != 0 {
		t.Errorf("missing feed: %+v", missing)
	}
}

// liveReadsFixture: 15 reads in the window as the Live mock shows them (3, 1, 6, 5 per 24 h bucket; one page
// read 3 times, two read twice, eight read once) plus events the page must not count.
func liveReadsFixture(t *testing.T, now time.Time) LiveFeed {
	t.Helper()
	type r struct {
		h    int
		path string
	}
	reads := []r{
		{1, "/dme"}, {2, "/f25"}, {3, "/svc"}, {7, "/dme"}, {9, "/call"},
		{26, "/dme"}, {28, "/svc"}, {30, "/call"}, {33, "/a"}, {40, "/b"}, {47, "/c"},
		{50, "/d"},
		{80, "/e"}, {85, "/f"}, {90, "/g"},
	}
	var ev []string
	add := func(h int, agent, kind, path string) {
		at := now.Add(-time.Duration(h) * time.Hour).Format(time.RFC3339)
		ev = append(ev, `{"t":"`+at+`","agent":"`+agent+`","kind":"`+kind+`","path":"`+path+`"}`)
	}
	for _, x := range reads {
		add(x.h, "chatgpt-user", "deep", x.path)
	}
	add(100, "chatgpt-user", "deep", "/outside-the-window")
	add(2, "chatgpt-user", "home", "/")
	add(3, "gptbot", "deep", "/crawled")
	return liveFixture(t, now, "["+strings.Join(ev, ",")+"]")
}

func TestHeroColumnsAndBarsScaleAgainstAllReads(t *testing.T) {
	// Mutation: scaling liveMostBars to its leader (Total = Most[0].Count) or counting the 100 h event turns this red.
	now := time.Now()
	v := aiFeedModel(liveReadsFixture(t, now), acmeTraffic(t), now)
	if v.Total != 15 || v.Buckets != [liveWindowDays]int{3, 1, 6, 5} {
		t.Fatalf("total %d buckets %v, want 15 and [3 1 6 5] (the 100 h read, the home poll and the crawler are not reads)", v.Total, v.Buckets)
	}
	if len(v.Most) != 3 || v.Most[0] != (liveCount{"/dme", 3}) || v.OnceCount != 8 {
		t.Fatalf("most %+v once %d", v.Most, v.OnceCount)
	}
	vm := VM{Run: &Run{ID: "r"}, Base: "/admin", AIFeed: liveReadsFixture(t, now), Traffic: acmeTraffic(t)}
	vm.Run.Brief.Business.Domain = "acme-garage.test"
	var buf bytes.Buffer
	if err := AIFeedBody(vm).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	// 3 of 15 reads is 20 % of the track, 2 of 15 is 13.3 %; a leader-scaled bar would print 100.0 / 66.7.
	for _, want := range []string{"width:20.0%", "width:13.3%", "AI read your site 15 times in the last 4 days", "Show all 15 reads", "Last read 1 hour ago"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(out, "width:100.0%") {
		t.Errorf("no bar may fill the track: a bar scaled to the leader lies")
	}
	// Columns scale to the series max (6): the 6-read bucket is full, the 1-read bucket a sixth.
	for _, want := range []string{"height:100.0%", "height:16.7%"} {
		if !strings.Contains(out, want) {
			t.Errorf("columns missing %q", want)
		}
	}
}

func TestEmptyFeedOwnsTheEmptyState(t *testing.T) {
	v := aiFeedModel(liveFixture(t, liveNow, "[]"), acmeTraffic(t), liveNow)
	if v.Total != 0 || liveHeadline(v) != "No AI assistant has read your site in the last 4 days" {
		t.Errorf("headline %q total %d", liveHeadline(v), v.Total)
	}
	vm := VM{Run: &Run{ID: "r"}, Base: "/admin", AIFeed: liveFixture(t, liveNow, "[]"), Traffic: acmeTraffic(t)}
	vm.Run.Brief.Business.Domain = "acme-garage.test"
	var buf bytes.Buffer
	if err := AIFeedBody(vm).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "Last read") || strings.Contains(buf.String(), "is read most") {
		t.Errorf("an empty feed shows no read lists: %s", buf.String())
	}
}

func TestChartGeometryAndEscaping(t *testing.T) {
	c := Chart{Title: "t", Unit: "taps", Bars: []ChartBar{{Label: "<b>x</b>", Value: 35, Note: "partial week"}, {Label: "y", Value: 0}}}
	g := chartLayout(c)
	if g.Ticks[len(g.Ticks)-1].Label != "50" || g.Bars[0].Hover != "<b>x</b>: 35 taps (partial week)" || g.Bars[1].H != "0.0" {
		t.Errorf("geometry %+v", g)
	}
	var buf bytes.Buffer
	if err := BarChart(c).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "<b>x</b>") || !strings.Contains(buf.String(), "&lt;b&gt;x&lt;/b&gt;") {
		t.Errorf("a bar label must be escaped in the SVG: %s", buf.String())
	}
}

func TestPageIsListedFirstAndPollsEveryTenSeconds(t *testing.T) {
	if pageRegistry[0].ID != "ai-live" || pageRegistry[1].ID != "overview" {
		t.Errorf("Live goes before Overview: %s, %s", pageRegistry[0].ID, pageRegistry[1].ID)
	}
	vm := VM{Run: &Run{ID: "run-1"}, Base: "/admin", AIFeed: liveFixture(t, time.Now().UTC(), liveEvents), Traffic: acmeTraffic(t)}
	var buf bytes.Buffer
	if err := AIFeedBody(vm).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`hx-get="/admin/frag/ai-live/?run=run-1"`, `hx-trigger="every 10s"`, "No visitor data"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestInsightBlocksListGapPagesWithFixLink(t *testing.T) {
	// Mutation: dropping liveHoleRows' Action (or the 30-day read count in Secondary) turns this red.
	vm := insightVM()
	vm.Base = "/admin"
	pages := vm.AIFeed.Doc.Pages
	vm.AIFeed = liveFixture(t, time.Now().UTC(), liveEvents)
	vm.AIFeed.Doc.Pages = pages
	vm.Traffic = acmeTraffic(t)
	var buf bytes.Buffer
	if err := AIFeedBody(vm).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"1 page AI read in 30 days still misses what buyers ask", "Missing: Lead time · read 9× in 30 days", "#fix-act-01"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %.2000s", want, out)
		}
	}
	if strings.Contains(out, "↗") || strings.Contains(out, "arrow-up-right") {
		t.Errorf("no external-link glyph on rows")
	}
}
