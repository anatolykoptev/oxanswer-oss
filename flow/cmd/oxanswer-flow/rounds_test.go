package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestApprovalRoundIDs(t *testing.T) {
	root := t.TempDir()
	run := "20261204-1249-oxdrum"
	store := filepath.Join(root, "runs", run, "flow", "store")
	if err := os.MkdirAll(store, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := latestRound(root, run); got != 0 {
		t.Fatalf("no workflow yet: round %d", got)
	}
	for _, r := range []int{1, 2} {
		_ = os.WriteFile(filepath.Join(store, wfID(run, r)+".json"), []byte("{}"), 0o644)
	}
	if got := latestRound(root, run); got != 2 {
		t.Fatalf("latest round %d, want 2", got)
	}
	for id, want := range map[string]struct {
		run   string
		round int
	}{
		"oxflow-" + run:         {run, 0},
		"oxflow-" + run + "-r2": {run, 2},
		run:                     {run, 0},
	} {
		if r, n := splitWF(root, id); r != want.run || n != want.round {
			t.Errorf("splitWF(%q) = %s,%d", id, r, n)
		}
	}
	if _, wid := resolveWF(root, "oxflow-"+run); wid != "oxflow-"+run+"-r2" {
		t.Errorf("unsuffixed id must act on the latest round, got %s", wid)
	}
	if wfID(run, 1) != "oxflow-"+run {
		t.Error("round 1 keeps the original id")
	}
}

// Falsification: default to $USER or "human" when --by is empty -> RED.
func TestApproverNameIsRequired(t *testing.T) {
	t.Setenv("USER", "someone")
	for _, in := range []string{"", "  ", "-x"} {
		if n, err := approverName(in); err == nil {
			t.Errorf("approverName(%q) = %q, want an error", in, n)
		}
	}
	if n, err := approverName(" Anna "); err != nil || n != "Anna" {
		t.Errorf("approverName = %q, %v", n, err)
	}
}
