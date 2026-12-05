package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// Mutation: render @pageFor(vm.Page)(vm) for a baseline overview in pageBody
// (layout.templ) -> two company bars and the loop strip -> RED.
func TestBaselineOverviewHasOneHeadAndNoLoop(t *testing.T) {
	r := &Run{ID: baselinePrefix + "20261204-1242-vendor", Baseline: true, HasVis: true}
	r.Brief.Business.Name = "Acme Garage"
	vm := VM{Run: r, Page: "overview", Base: adminBase, CBase: adminBase + "/tenant/acme",
		History: []Check{{RunID: r.ID, Label: "Nov 24, manual app check", Baseline: true}}}
	var b bytes.Buffer
	if err := pageBody(vm).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	h := b.String()
	if n := strings.Count(h, `class="oxa-head"`); n != 1 {
		t.Errorf("baseline overview renders %d company bars, want 1", n)
	}
	if strings.Contains(h, `id="oxa-strip"`) {
		t.Error("baseline overview polls the loop strip of an API run")
	}
	if !strings.Contains(h, "Different protocol") {
		t.Error("baseline overview lost its protocol notice")
	}
}
