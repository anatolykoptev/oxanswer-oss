package main

import (
	"strings"
	"testing"
)

func insightVM() VM {
	run := &Run{ID: "r1"}
	run.Brief.Business.Domain = "acme-garage.test"
	run.Brief.Business.Name = "Acme"
	run.Diag.Gaps = []Gap{
		{Job: "ECU coding", TargetPageURL: "https://www.acme-garage.test/services/ecu-coding/", MissingOnTarget: []string{"Lead time"}},
		{Job: "Airbag", TargetPageURL: "https://acme-garage.test/services/airbag", MissingOnTarget: []string{"Price"}},
	}
	run.Diag.Actions = []Action{{ID: "act-01", TargetURL: "https://acme-garage.test/services/ecu-coding"}}
	doc := &liveDoc{Pages: map[string]map[string]int{
		"7d":     {"/services/ecu-coding": 5},
		"prev7d": {"/services/ecu-coding": 2, "/services/dme": 4},
		"30d":    {"/services/ecu-coding": 9, "/services/dme": 4},
	}}
	return VM{Run: run, AIFeed: LiveFeed{Doc: doc}, Latest: true, AIInv: []invPage{
		{URL: "https://acme-garage.test/services/ecu-coding", Status: 200, H1: []string{"Volvo ECU coding"}},
		{URL: "https://acme-garage.test/services/airbag", Status: 200, Title: "Airbag repair | Acme"},
		{URL: "https://acme-garage.test/", Status: 200, Title: "Home"},
	}}
}

func TestInsightsGapShownForFetchedPageAndUnfetchedPageListedUnseen(t *testing.T) {
	// Mutation: dropping the `w30[k] == 0` guard in liveInsights.add (list every gap page) turns this red (airbag shows as a hole).
	in := liveInsights(insightVM())
	if len(in.Holes) != 1 {
		t.Fatalf("holes = %+v, want only the fetched ecu-coding page", in.Holes)
	}
	h := in.Holes[0]
	if h.Label != "Volvo ECU coding" || h.Gap != "Lead time" || h.Fetches30 != 9 || !strings.HasSuffix(h.Href, "#fix-act-01") {
		t.Fatalf("hole = %+v", h)
	}
	// Mutation: matching unseen on raw URLs instead of pageKey (or dropping `w30[k] > 0`) turns this red.
	if in.UnseenCount != 1 || in.Unseen[0].Path != "/services/airbag" || in.Unseen[0].Label != "Airbag repair" {
		t.Fatalf("unseen = %d %+v", in.UnseenCount, in.Unseen)
	}
}

func TestInsightsAskedThisWeekVsLast(t *testing.T) {
	in := liveInsights(insightVM())
	if in.WeekTotal != 5 || in.PrevTotal != 6 {
		t.Fatalf("totals %d/%d", in.WeekTotal, in.PrevTotal)
	}
	got := in.Asked[0]
	if got.Path != "/services/ecu-coding" || got.Delta != "+3" {
		t.Fatalf("top row %+v", got)
	}
	if liveInsights(VM{Run: insightVM().Run}).Has {
		t.Fatal("no live.json pages must hide the blocks")
	}
}
