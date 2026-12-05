package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The MCP server is unauthenticated, so its start tool runs cache-only: stages get
// OXANSWER_CACHE_ONLY=1 (measure answers from raw/, a miss is skipped, no DataForSEO client)
// and OXANSWER_PROVIDER=local (every LLM role local, no Anthropic client). The env is built
// here, not inherited: a role override such as OXANSWER_PROVIDER_PARSE=anthropic would
// otherwise win over the global setting.

// cacheOnlyEnv rewrites base so no stage can reach a paid provider.
func cacheOnlyEnv(base []string) []string {
	out := make([]string, 0, len(base)+2)
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "OXANSWER_PROVIDER") || k == "OXANSWER_CACHE_ONLY" ||
			strings.HasPrefix(k, "DATAFORSEO") || strings.HasPrefix(k, "ANTHROPIC_") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "OXANSWER_CACHE_ONLY=1", "OXANSWER_PROVIDER=local")
}

func execCacheOnly(ctx context.Context, dir string, argv []string) (string, error) {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = cacheOnlyEnv(os.Environ())
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	cmd.WaitDelay = 5 * time.Second
	err := cmd.Run()
	return buf.String(), err
}

var dryRunRe = regexp.MustCompile(`(\d+) calls, (\d+) uncached`)

// cacheCoverage refuses a run whose measurement is not fully in raw/. A run with
// visibility.json skips the measure stage, so it needs no cache.
func cacheCoverage(ctx context.Context, sr *StageRunner, runID string) error {
	if _, err := os.Stat(filepath.Join(sr.Root, "runs", runID, doneFile["measure"])); err == nil {
		return nil
	}
	cmds, err := BuildCommands("measure", map[string]any{"run_id": runID})
	if err != nil {
		return err
	}
	out, err := sr.Exec(ctx, sr.Root, append(cmds[0], "--dry-run"))
	m := dryRunRe.FindStringSubmatch(out)
	if err != nil || m == nil {
		return fmt.Errorf("cache-only start refused: cannot read the run's cache coverage: %s", tail(out))
	}
	calls, _ := strconv.Atoi(m[1])
	uncached, _ := strconv.Atoi(m[2])
	if calls == 0 || uncached > 0 {
		return fmt.Errorf("cache-only start refused: %d of %d measurements are not in the raw cache and would be paid calls", uncached, calls)
	}
	return nil
}

// openCacheOnly opens a run whose stages can only run cache-only with a local LLM.
func openCacheOnly(ctx context.Context, root, runID string) (*env, error) {
	sr := NewStageRunner(root)
	sr.Exec = execCacheOnly
	if !runIDRe.MatchString(runID) {
		return nil, fmt.Errorf("invalid run_id %q", runID)
	}
	if _, err := os.Stat(filepath.Join(root, "runs", runID)); err != nil {
		return nil, fmt.Errorf("no such run: %s", runID)
	}
	if err := cacheCoverage(ctx, sr, runID); err != nil {
		return nil, err
	}
	return openWith(root, runID, sr)
}
