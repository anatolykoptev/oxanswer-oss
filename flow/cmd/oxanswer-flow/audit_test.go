package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditChainAcrossSegmentsAndTamper(t *testing.T) {
	dir := t.TempDir()
	AuditLog(dir, "u", "flow:measure", "ok", "r1", 1, 0)
	AuditLog(dir, "u", "flow:approve", "approved", "actions=[act-05]", 0, 0)
	// simulate a second process: drop the cached logger
	auditMu.Lock()
	delete(auditLoggers, auditPath(dir))
	auditMu.Unlock()
	AuditLog(dir, "u", "flow:apply", "ok", "r3", 1, 0)
	p := auditPath(dir)
	if n, err := VerifyAudit(p); err != nil || n != 4 {
		t.Fatalf("intact chain: n=%d err=%v", n, err)
	}
	b, _ := os.ReadFile(p)
	if err := os.WriteFile(filepath.Join(dir, "edited"), []byte(strings.Replace(string(b), "act-05", "act-99", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyAudit(filepath.Join(dir, "edited")); err == nil {
		t.Fatal("edit not detected")
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	cut := strings.Join(append(lines[:1:1], lines[2:]...), "\n") + "\n"
	os.WriteFile(filepath.Join(dir, "cut"), []byte(cut), 0o600)
	if _, err := VerifyAudit(filepath.Join(dir, "cut")); err == nil {
		t.Fatal("deleted record not detected")
	}
}
