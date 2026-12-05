package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/anatolykoptev/go-scanner-core/audit"
)

// go-scanner-core's audit.Logger starts a fresh hash chain on every New() (it does not read
// the existing file), and this tool is one process per command. Workaround: each process
// opens its segment with a "flow:chain_link" record whose Profile carries the previous
// segment's last self_hash, and verify-audit checks those anchors.
const linkTool = "flow:chain_link"

var (
	auditMu      sync.Mutex
	auditLoggers = map[string]*audit.Logger{}
)

func auditPath(runDir string) string { return filepath.Join(runDir, "flow", "audit.jsonl") }

func lastSelfHash(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	var last string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		last = sc.Text()
	}
	var ev audit.AuditEvent
	if json.Unmarshal([]byte(last), &ev) != nil {
		return ""
	}
	return ev.SelfHash
}

// AuditLog appends one chained record; failures are reported on stderr, never fatal.
func AuditLog(runDir, caller, tool, decision, reason string, durMs int64, exit int) {
	auditMu.Lock()
	defer auditMu.Unlock()
	p := auditPath(runDir)
	l := auditLoggers[p]
	if l == nil {
		prev := lastSelfHash(p)
		var err error
		if l, err = audit.New(p, 0); err != nil {
			fmt.Fprintln(os.Stderr, "audit:", err)
			return
		}
		auditLoggers[p] = l
		if prev != "" {
			_ = l.Log(audit.AuditEvent{CallerID: "oxanswer-flow", Tool: linkTool, Target: filepath.Base(runDir), Profile: prev})
		}
	}
	if len(reason) > 300 {
		reason = reason[:300]
	}
	sum := sha256.Sum256([]byte(reason))
	err := l.Log(audit.AuditEvent{CallerID: caller, Tool: tool, Target: filepath.Base(runDir),
		Profile: decision + ": " + reason, ResultDigest: fmt.Sprintf("%x", sum), DurationMs: durMs, ExitCode: exit})
	if err != nil {
		fmt.Fprintln(os.Stderr, "audit:", err)
	}
}

// VerifyAudit re-derives every self_hash and checks prev_hash links inside each segment and
// the chain_link anchors between segments. Returns the number of records checked.
func VerifyAudit(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	n, wantPrev, lastHash := 0, "", ""
	for sc.Scan() {
		n++
		var ev audit.AuditEvent
		if err := json.Unmarshal(sc.Bytes(), &ev); err != nil {
			return n, fmt.Errorf("record %d: unparseable: %w", n, err)
		}
		if ev.Seq == 1 { // new segment: must be anchored to the previous segment's last hash
			if lastHash != "" && (ev.Tool != linkTool || ev.Profile != lastHash) {
				return n, fmt.Errorf("record %d: new segment is not anchored to previous hash (history removed or reordered)", n)
			}
		} else if ev.PrevHash != wantPrev {
			return n, fmt.Errorf("record %d (seq %d): prev_hash mismatch", n, ev.Seq)
		}
		got := ev.SelfHash
		ev.SelfHash = ""
		b, _ := json.Marshal(ev)
		sum := sha256.Sum256(append([]byte(ev.PrevHash), b...))
		if fmt.Sprintf("%x", sum) != got {
			return n, fmt.Errorf("record %d (seq %d): self_hash mismatch (record edited)", n, ev.Seq)
		}
		wantPrev, lastHash = got, got
	}
	return n, sc.Err()
}

// roundTool is the audit record that opens an approval round.
const roundTool = "flow:round_opened"

// roundOpen is who opens a new approval round and why; it lands in the audit chain.
type roundOpen struct{ By, Reason string }

func (r *roundOpen) validate() (who, reason string, err error) {
	if r == nil {
		return "", "", fmt.Errorf("--by and --reason are required")
	}
	if who, err = approverName(r.By); err != nil {
		return "", "", err
	}
	if reason = strings.TrimSpace(r.Reason); reason == "" || strings.HasPrefix(reason, "-") {
		return "", "", fmt.Errorf("--reason is required: why is a new round opened?")
	}
	return who, reason, nil
}
