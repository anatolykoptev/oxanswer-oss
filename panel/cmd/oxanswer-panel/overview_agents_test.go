package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// Mutation: drop the claims Group (`fmt.Sprintf("%d claims confirmed, %d removed", ...)`) in
// overview.templ -> the title vanishes -> RED.
// Second mutation: restore `height:calc(100dvh - 64px)` (or overflow:hidden on
// .oxa-ov>*) in the Overview style block -> the fixed-height assertion -> RED.
func TestOverviewAgentsCardShowsCounts(t *testing.T) {
	claim := func(ok bool) Claim { return Claim{Text: "c", Verified: ok} }
	r := &Run{ID: "20261204-1200-fixture", HasVis: true}
	r.Brief.Business.Name = "Fixture Co"
	r.Fixes.Drafts = []Draft{
		{ActionID: "act-1", Status: "ready", Claims: []Claim{claim(true), claim(true), claim(true), claim(false)}},
		{ActionID: "act-2", Status: "ready", Claims: []Claim{claim(true), claim(true), claim(true), claim(true), claim(false)}},
	}
	r.Trace = make([]Event, 6)
	vm := VM{Run: r, Page: "overview", Base: adminBase, CBase: adminBase + "/tenant/fixture"}
	var b bytes.Buffer
	if err := Overview(vm).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	h := b.String()
	// the Agents page prints countsOf(r): 7 verified, 2 removed
	if !strings.Contains(h, "7 claims confirmed, 2 removed") {
		t.Error("claims card lacks the counts the Agents page prints")
	}
	if strings.Contains(h, ";height:calc(100dvh") {
		t.Error("overview grid has a fixed height: cards clip their content")
	}
	if strings.Contains(h, ".oxa-ov>*{min-height:0;overflow:hidden}") {
		t.Error("overview cards clip overflow")
	}
}
