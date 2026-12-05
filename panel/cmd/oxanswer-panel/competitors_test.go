package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func rank(n int) *int { return &n }

// acmeRun is a small measurement worked out by hand. Answers (index: engine, question, names in order):
//
//	0 chatgpt Q1  Rival Co, Other Inc         cites rivalco.com/widgets/bay-area, yelp.com/biz/rival-co, rivalco.com/
//	1 claude  Q1  Other Inc, "Rival Co / Rival Company"   cites rivalco.com/widgets/bay-area
//	2 gemini  Q2  Acme (target, rank 1)
//	3 chatgpt Q2  Rival Co, Acme (target, rank 2)
//	4 perplexity Q2  nobody
//	5 chatgpt Q1  nobody
//
// Rival Co: named in 0, 1, 3 = 3 of 6, first in 0 and 3 = 2. Acme: named in 2, 3 = 2 of 6, first in 2 = 1.
func acmeRun() *Run {
	r := &Run{ID: "acme-1", HasVis: true}
	r.Brief.Business.Name, r.Brief.Business.Domain = "Acme", "acme.com"
	r.Brief.Queries = []BriefQuery{{ID: "Q1", Text: "best widget maker"}, {ID: "Q2", Text: "widget makers near me"}}
	r.Responses = []Response{
		{QueryID: "Q1", Engine: "chatgpt", Run: 1, Text: "Top picks:\n- **Rival Co** — builds widgets for Springfield area firms with fast turnaround and a large crew.\n- Other Inc is cheap and fine for small jobs overall.",
			Brands: []string{"Rival Co", "Other Inc"}, CitedURLs: []string{"https://rivalco.com/widgets/bay-area", "https://www.yelp.com/biz/rival-co", "https://rivalco.com/"}},
		{QueryID: "Q1", Engine: "claude", Run: 1, Text: "Consider Other Inc first, then Rival Co / Rival Company (also called RC) for volume work in the region.",
			Brands: []string{"Other Inc", "Rival Co / Rival Company"}, CitedURLs: []string{"https://rivalco.com/widgets/bay-area"}},
		{QueryID: "Q2", Engine: "gemini", Run: 1, Text: "Acme is a solid choice for widgets in the area, said reviewers.", Brands: []string{"Acme"}, TargetNamed: true, TargetRank: rank(1)},
		{QueryID: "Q2", Engine: "chatgpt", Run: 1, Text: "Rival Co leads this market with decades of experience building widgets.", Brands: []string{"Rival Co", "Acme"}, TargetNamed: true, TargetRank: rank(2)},
		{QueryID: "Q2", Engine: "perplexity", Run: 1, Text: "No specific recommendation."},
		{QueryID: "Q1", Engine: "chatgpt", Run: 2, Text: "Nobody stands out."},
	}
	r.Vis.Overall = Rate{Named: 2, Total: 6, Rate: 0.3333}
	r.Vis.PerEngine = map[string]Rate{"gemini": {Named: 1, Total: 1}, "chatgpt": {Named: 1, Total: 3}, "claude": {Named: 0, Total: 1}}
	r.Vis.Competitors = []Rate{
		{Name: "Other Inc", Key: "otherinc", Rate: 0.3333, Engines: []string{"chatgpt", "claude"}},
		{Name: "Rival Co", Key: "rivalco", Rate: 0.5, Engines: []string{"claude", "chatgpt"}},
	}
	r.Vis.PerQuery = []PerQuery{
		{QueryID: "Q1", Text: "best widget maker", Total: 3},
		{QueryID: "Q2", Text: "widget makers near me", Total: 3},
	}
	rival := []struct {
		Name string  `json:"name"`
		Rate float64 `json:"rate"`
	}{{"Rival Co", 0.6667}}
	r.Vis.PerQuery[0].TopCompetitors = rival
	r.Vis.PerQuery[1].TopCompetitors = []struct {
		Name string  `json:"name"`
		Rate float64 `json:"rate"`
	}{{"Rival Co", 0.3333}}
	r.Vis.CitedDomains = []struct {
		Domain string `json:"domain"`
		Count  int    `json:"count"`
	}{{"rivalco.com", 3}, {"yelp.com", 2}, {"acme.com", 1}, {"partyslate.com", 5}}
	return r
}

func TestScoreboardShareAndFirstFromAnswers(t *testing.T) {
	b := competitorBoard(acmeRun())
	if len(b.Rows) != 3 || b.Rows[1].Name != "Rival Co" || b.Rows[2].Name != "Other Inc" {
		t.Fatalf("rows = %+v", b.Rows)
	}
	rival := b.Rows[1]
	if rival.Named != 3 || rival.Total != 6 || rival.First != 2 {
		t.Errorf("Rival Co: %d of %d, first %d; want 3 of 6, first 2", rival.Named, rival.Total, rival.First)
	}
	if other := b.Rows[2]; other.Named != 2 || other.First != 1 {
		t.Errorf("Other Inc: %d named, first %d; want 2, 1", other.Named, other.First)
	}
	if !reflect.DeepEqual(rival.Engines, []string{"chatgpt", "claude"}) {
		t.Errorf("engines = %v", rival.Engines)
	}
}

func TestTargetRowSitsFirstInTheSameFormat(t *testing.T) {
	b := competitorBoard(acmeRun())
	me := b.Rows[0]
	if !me.IsTarget || me.Name != "Acme" || me.Named != 2 || me.Total != 6 || me.First != 1 {
		t.Errorf("target row = %+v; want Acme 2 of 6, first 1", me)
	}
	if !reflect.DeepEqual(me.Engines, []string{"chatgpt", "gemini"}) {
		t.Errorf("target engines = %v, want the engines with a named answer", me.Engines)
	}
	zero := acmeRun()
	zero.Vis.Overall = Rate{Named: 0, Total: 6}
	zero.Vis.PerEngine = map[string]Rate{"chatgpt": {Named: 0, Total: 3}}
	zero.Responses = zero.Responses[:2]
	if z := competitorBoard(zero).Rows[0]; z.Named != 0 || z.First != 0 || len(z.Engines) != 0 {
		t.Errorf("a business that is never named: %+v", z)
	}
}

// Mutation: build the excerpt from the business name (fmt.Sprintf("%s is a strong pick", name)) or from
// anything but the answer text, and the Contains check against the answer goes RED.
func TestExcerptIsVerbatimFromTheAnswer(t *testing.T) {
	r := acmeRun()
	d := competitorBoard(r).Details[0] // Rival Co (the leader)
	want := []struct{ engine, text string }{
		{"chatgpt", "**Rival Co** — builds widgets for Springfield area firms with fast turnaround and a large crew."},
		{"claude", "Consider Other Inc first, then Rival Co / Rival Company (also called RC) for volume work in the region."},
	}
	if len(d.Excerpts) != len(want) {
		t.Fatalf("excerpts = %+v", d.Excerpts)
	}
	for i, w := range want {
		x := d.Excerpts[i]
		if x.Engine != w.engine || x.Text != w.text {
			t.Errorf("excerpt %d = %s %q; want %s %q", i, x.Engine, x.Text, w.engine, w.text)
		}
		found := false
		for _, a := range r.Responses {
			if a.Engine == x.Engine && strings.Contains(a.Text, x.Text) {
				found = true
			}
		}
		if !found {
			t.Errorf("excerpt %d is not text of any %s answer: %q", i, x.Engine, x.Text)
		}
	}
	if got := plainQuote(want[0].text); got != "Rival Co — builds widgets for Springfield area firms with fast turnaround and a large crew." {
		t.Errorf("display text = %q", got)
	}
}

func TestNameInsideAWebAddressIsNoQuote(t *testing.T) {
	text := "Contact: based out of Marlow, CA (Text: (415) 555-0102 / Website: *rivalco.com*) and open all week long."
	if q, _, ok := quoteOf(text, []string{"RivalCo"}); ok {
		t.Errorf("quoted a line that only holds the web address: %q", q)
	}
}

func TestLongLineIsCutToTheSentenceAndStaysAnExcerpt(t *testing.T) {
	long := "Intro words that go on and on. " + strings.Repeat("Filler sentence number one. ", 12) +
		"Rival Co has been building widgets for thirty years and serves the whole region. " + strings.Repeat("More filler follows here. ", 12)
	q, cut, ok := quoteOf(long, []string{"Rival Co"})
	if !ok || cut || q != "Rival Co has been building widgets for thirty years and serves the whole region." {
		t.Errorf("quote = %q cut=%v ok=%v", q, cut, ok)
	}
	one := "Rival Co " + strings.Repeat("word ", 80)
	q, cut, ok = quoteOf(one, []string{"Rival Co"})
	if !ok || !cut || len([]rune(q)) > excerptMax || !strings.Contains(one, q) {
		t.Errorf("long sentence: cut=%v len=%d", cut, len([]rune(q)))
	}
}

func TestOwnPagesSplitFromThirdParty(t *testing.T) {
	d := competitorBoard(acmeRun()).Details[0]
	wantOwn := []citedPage{{URL: "https://rivalco.com/widgets/bay-area", Label: "/widgets/bay-area", Count: 2}, {URL: "https://rivalco.com/", Label: "/ (home page)", Count: 1}}
	if !reflect.DeepEqual(d.OwnPages, wantOwn) {
		t.Errorf("own pages = %+v, want %+v", d.OwnPages, wantOwn)
	}
	wantOthers := []citedPage{{URL: "https://www.yelp.com/biz/rival-co", Label: "yelp.com/biz/rival-co", Count: 1}}
	if !reflect.DeepEqual(d.Others, wantOthers) {
		t.Errorf("third-party = %+v, want %+v", d.Others, wantOthers)
	}
}

func TestWinsAndWhereToGetListed(t *testing.T) {
	b := competitorBoard(acmeRun())
	wins := b.Details[0].Wins
	if len(wins) != 2 || wins[0].Query != "best widget maker" || wins[0].Of != "2 of 3" || wins[1].Of != "1 of 3" {
		t.Errorf("wins = %+v", wins)
	}
	// rivalco.com is a competitor's own site and acme.com is the business's own: neither is a place to get listed.
	got := []string{}
	for _, d := range b.Listed {
		got = append(got, d.Domain)
	}
	if !reflect.DeepEqual(got, []string{"partyslate.com", "yelp.com"}) {
		t.Errorf("listed = %v", got)
	}
}

// The panel's name identity is the Python one: every competitor key the measure step wrote is
// reproduced from its display name, in every real run folder that has a visibility.json (the OxDrum run
// ships with the repo; a checkout that also holds client runs checks those too).
func TestNameKeyMatchesPythonKeysInRealRuns(t *testing.T) {
	s := Store{Root: "../../../runs"}
	n := 0
	entries, err := os.ReadDir(s.Root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		id := e.Name()
		if _, err := os.Stat(filepath.Join(s.Root, id, "visibility.json")); err != nil {
			continue // companies/, fixtures
		}
		r, err := s.Run(id)
		if err != nil || !r.HasVis {
			t.Fatalf("%s: %v", id, err)
		}
		for _, c := range r.Vis.Competitors {
			if c.Key == "" || nameKey(c.Name) != c.Key {
				t.Errorf("%s: nameKey(%q) = %q, visibility.json key %q", id, c.Name, nameKey(c.Name), c.Key)
			}
			n++
		}
	}
	if n < 20 {
		t.Errorf("only %d competitors checked", n)
	}
}

// OxDrum run: numbers worked out from answers.jsonl with an independent script (Python, the same
// name rule): Stage Lights and Sound is first in 8 answers, Entire Productions in 10; OxDrum is named in none.
func TestRealOxDrumRun(t *testing.T) {
	r, err := Store{Root: "../../../runs"}.Run("20261204-1249-oxdrum")
	if err != nil {
		t.Fatal(err)
	}
	b := competitorBoard(r)
	if me := b.Rows[0]; me.Name != "OxDrum" || me.Named != 0 || me.Total != 120 || me.First != 0 {
		t.Errorf("target row = %+v", me)
	}
	first := map[string]int{}
	for _, row := range b.Rows[1:] {
		first[row.Key] = row.First
	}
	if first["stagelightsandsound"] != 8 || first["entireproductions"] != 10 {
		t.Errorf("first-place counts = %v", first)
	}
	if b.Rows[1].Named != 20 || len(b.Rows) != 1+boardTop || len(b.Details) != boardTop {
		t.Errorf("leader %d, rows %d", b.Rows[1].Named, len(b.Rows))
	}
	for _, d := range b.Details {
		for _, x := range d.Excerpts {
			ok := false
			for _, a := range r.Responses {
				ok = ok || (a.Engine == x.Engine && strings.Contains(a.Text, x.Text))
			}
			if !ok {
				t.Errorf("%s: excerpt not in any %s answer: %q", d.Name, x.Engine, x.Text)
			}
		}
	}
}

func renderVis(t *testing.T, r *Run) string {
	t.Helper()
	var buf bytes.Buffer
	if err := VisibilityPage(VM{Run: r, CBase: "/c", Latest: true}).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// Mutation: in visibility.templ turn the engine chip back into plain visEngine text and the oxa-mark assertion fails.
func TestPageRendersForEveryShapeOfRun(t *testing.T) {
	html := renderVis(t, acmeRun())
	for _, want := range []string{"Acme named in", "Leader: Rival Co", "2 of 6", "3 of 6", "Questions they win", "Where to get listed", "crm-table crm-table--static", `class="oxa-mark" aria-hidden="true">GPT<`, "<title>you</title>"} {
		if !strings.Contains(html, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	noAnswers := acmeRun()
	noAnswers.Responses = nil
	if h := renderVis(t, noAnswers); !strings.Contains(h, "did not keep the answer text") || strings.Contains(h, "Named first") {
		t.Errorf("a run without answers must say so and drop the first-place column")
	}
	if h := renderVis(t, &Run{ID: "baseline.x", Baseline: true, HasVis: true}); !strings.Contains(h, "hand check") {
		t.Errorf("baseline page lacks its one line")
	}
	empty := acmeRun()
	empty.Vis.Competitors, empty.Responses = nil, nil
	renderVis(t, empty)
	renderVis(t, &Run{})
}

// Mutation: in citedPagesOf replace `k := pageKey(u)` with `k := u` (the dedup key) and this test
// goes red. The variants mirror spellings seen in real runs (http:// and https:// of one rival host, www. and
// bare host), which otherwise render as two "/ (home page)" rows.
func TestSpellingsOfOnePageAreOneRow(t *testing.T) {
	r := acmeRun()
	r.Responses[0].CitedURLs = []string{"https://www.rivalco.com/", "http://rivalco.com?utm=x#top"}
	r.Responses[1].CitedURLs = []string{"https://rivalco.com"}
	d := competitorBoard(r).Details[0]
	want := []citedPage{{URL: "http://rivalco.com", Label: "/ (home page)", Count: 2}}
	if !reflect.DeepEqual(d.OwnPages, want) {
		t.Errorf("own pages = %+v, want %+v", d.OwnPages, want)
	}
}
