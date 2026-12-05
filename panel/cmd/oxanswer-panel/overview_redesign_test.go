package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func ovFixtureRun() *Run {
	r := &Run{ID: "20261204-1200-fixture", HasVis: true, HasDiag: true}
	r.Brief.Business.Name = "Fixture Co"
	r.Vis.Overall = Rate{Named: 43, Total: 120}
	r.Vis.Competitors = []Rate{
		{Name: "Tied Rival", Rate: 43.0 / 120},
		{Name: "Big Rival", Rate: 36.0 / 120},
		{Name: "Small Rival", Rate: 12.0 / 120},
	}
	return r
}

func renderOverview(t *testing.T, vm VM) string {
	t.Helper()
	var b bytes.Buffer
	if err := Overview(vm).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// Bars are drawn on the scale of all answers (120), never relative to the largest row: 36 of 120 is a
// bar 30% wide, not a full one.
// Mutation: in ovBarList set `Total: r.Vis.Overall.Total` to the largest row's count (the old
// `Count*100/top` scaling) -> the 36-row renders width:100.0% -> RED.
func TestOverviewBarsScaleToTheTotal(t *testing.T) {
	r := ovFixtureRun()
	bl := ovBarList(r, 5)
	if bl.Total != 120 {
		t.Fatalf("bar list total = %d, want 120 (all answers)", bl.Total)
	}
	vm := VM{Run: r, Page: "overview", Base: adminBase, CBase: adminBase + "/tenant/fixture"}
	h := renderOverview(t, vm)
	for _, want := range []string{"width:35.8%", "width:30.0%", "width:10.0%"} { // you and the tied rival, Big Rival, Small Rival
		if !strings.Contains(h, want) {
			t.Errorf("page lacks bar %s", want)
		}
	}
	if strings.Contains(h, "width:100.0%") {
		t.Error("a bar is drawn full: scaled to the leader instead of the total")
	}
}

// The tie is marked on the rival row and the card title says so.
func TestOverviewRivalTitleAndTie(t *testing.T) {
	r := ovFixtureRun()
	if got := ovRivalTitle(r); got != "One rival is named as often as you" {
		t.Errorf("title = %q", got)
	}
	rows := ovBarList(r, 5).Rows
	if rows[0].Label != "Fixture Co" || !rows[0].Highlight {
		t.Errorf("first row must be you, highlighted: %+v", rows[0])
	}
	if rows[1].Note != "tied with you" || rows[2].Note != "" {
		t.Errorf("tie note: %+v %+v", rows[1], rows[2])
	}
	r.Vis.Overall.Named = 0
	if got := ovRivalTitle(r); got != "Tied Rival is named most, in 43" {
		t.Errorf("title with 0 named = %q", got)
	}
}

func TestOverviewHeroSentenceAndSubtitle(t *testing.T) {
	r := ovFixtureRun()
	r.Brief.Queries = make([]BriefQuery, 15)
	r.Vis.PerEngine = map[string]Rate{"a": {}, "b": {}, "c": {}, "d": {}}
	if got := ovHeroSentence(r); got != "AI names you in about 1 answer in 3" {
		t.Errorf("hero = %q", got)
	}
	if got := ovSubtitle(r); got != "15 buyer questions, each asked twice to 4 assistants: 120 answers" {
		t.Errorf("subtitle = %q", got)
	}
	r.Vis.Overall.Total = 100 // not an even multiple: no invented "twice"
	if got := ovSubtitle(r); strings.Contains(got, "twice") {
		t.Errorf("subtitle invented a repeat count: %q", got)
	}
	r.Vis.Overall.Named = 0
	if got := ovHeroSentence(r); got != "AI does not name Fixture Co yet" {
		t.Errorf("zero hero = %q", got)
	}
}

// Exactly one step is the current ring, the one the move belongs to; a second waiting step reads as upcoming.
// Mutation: drop the demotion loop in overviewModel -> both Fix and Your answers stay current -> RED.
func TestOverviewHasOneCurrentStep(t *testing.T) {
	r := ovFixtureRun()
	r.Questions = []Question{{ID: "q1", Blocks: true}}
	r.Fixes.Drafts = []Draft{{ActionID: "a1", Status: "ready"}}
	steps, mv := overviewModel(VM{Run: r, CBase: adminBase + "/tenant/fixture"})
	if mv.Step != "fix" {
		t.Fatalf("move step = %q, want fix (drafts ready outrank open questions)", mv.Step)
	}
	cur := 0
	for _, s := range steps {
		if s.State == stWait || s.State == stRun {
			cur++
			if s.Key != "fix" {
				t.Errorf("current step = %s", s.Key)
			}
		}
		if s.Key == "interview" && s.Value != "1 still open" {
			t.Errorf("demoted step status = %q", s.Value)
		}
	}
	if cur != 1 {
		t.Errorf("%d current steps, want 1", cur)
	}
}
