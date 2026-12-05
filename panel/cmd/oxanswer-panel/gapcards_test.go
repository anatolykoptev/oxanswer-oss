package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func gapCardRun() *Run {
	r := &Run{ID: "r1", HasDiag: true}
	r.Brief.Business.Name = "Acme"
	r.Brief.Queries = []BriefQuery{{ID: "A01", Text: "Who does mobile Volvo coding nearby?"}, {ID: "B01", Text: "Who programs a Polestar key?"}}
	r.Vis.PerQuery = []PerQuery{{QueryID: "A01", Text: "Who does mobile Volvo coding nearby?"}}
	r.Vis.PerQuery[0].TopCompetitors = append(r.Vis.PerQuery[0].TopCompetitors, struct {
		Name string  `json:"name"`
		Rate float64 `json:"rate"`
	}{"Northgate Euro Garage", 0.6})
	r.Diag.Gaps = []Gap{
		{Job: "Mobile Volvo coding in the Springfield area, including Polestar", QueryIDs: []string{"A01"}, TargetPageURL: "https://acme.example/coding",
			EvidenceURLs: []string{"https://northgate-euro.test/"}, MissingOnTarget: []string{"Service area on the page"},
			Provenance: []Provenance{{SourceKind: "cited_source", URL: "https://northgate-euro.test/", Quote: "in your driveway", Verified: true}}},
		{Job: "Polestar key programming", QueryIDs: []string{"B01"}, Why: "Competitors list keys. Acme has no key page."},
	}
	r.Diag.Actions = []Action{{ID: "act-1", Kind: "extend", Job: "Mobile Volvo coding in the Springfield area, including Polestar", QueryIDs: []string{"A01"}},
		{ID: "act-2", Kind: "new", Job: "Polestar key programming", QueryIDs: []string{"B01"}}}
	r.Fixes.Drafts = []Draft{{ActionID: "act-1", Status: "ready"}, {ActionID: "act-2", Status: "needs_facts"}}
	r.Questions = []Question{{ID: "q1", Question: "Key price?", Blocks: true, ActionIDs: []string{"act-2"}}}
	return r
}

func renderGaps(t *testing.T) string {
	t.Helper()
	var b bytes.Buffer
	if err := GapList(VM{Run: gapCardRun(), CBase: "/c", Latest: true}).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// Mutation: in buildGapCard, replace the `case st == "ready" || st == "approved":` branch with `case false:`
// (or drop the `c.Open > 0` interview branch) -> this test goes red. Checked red, then restored.
func TestGapCardsNextStep(t *testing.T) {
	out := renderGaps(t)
	for _, want := range []string{
		"Northgate Euro Garage", `href="https://northgate-euro.test/"`, // competitor with its cited page
		"acme.example/coding",        // our page
		"Open draft",                 // draft-ready gap
		"Answer 1 question",          // interview-blocked gap
		"Service area on the page",   // You don't (structured)
		"Competitors list keys.",     // They say (split from prose)
		"Acme has no key page.",      // You don't (split from prose)
		"Who does mobile Volvo coding", // expandable question
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in gap cards", want)
		}
	}
	if strings.Count(out, "Open draft") != 1 || strings.Count(out, "Answer 1 question") != 1 {
		t.Errorf("each next step must appear once")
	}
}
