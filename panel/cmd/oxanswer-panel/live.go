package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/anatolykoptev/go-panel/components"
)

// Live run: a button starts `oxanswer-flow start <run>` on a copy of a finished
// run's brief and raw/ cache; the ticker narrates trace.jsonl while it works.
//
// SPEND GUARD: a live run must cost $0. The flow's stages inherit this env:
//   OXANSWER_PROVIDER=local     every LLM role on the local server (the verifier too)
//   OXANSWER_CACHE_ONLY=1       measure answers only from the copied raw/ cache (see measure/engines.py)
//   OXANSWER_DAILY_CAP=0        the DataForSEO ledger refuses any paid call
// and the run refuses to start when the local server is unreachable.

const (
	livePIDFile  = "live.pid"
	liveMaxLines = 3 // new lines sent per poll: the ticker narrates, it does not replay
	liveShown    = 5 // lines in the frame on first paint
)

// liveRunsOffText is shown where the "Run check now" button would be when a host
// has no local model (OXANSWER_LIVE_RUNS=off): the hosted panel shows, approves and
// dry-runs; the replay runs on the operator's workstation.
const liveRunsOffText = "Live runs happen on the operator's workstation, where the local model runs"

// liveRunsEnabled is false when OXANSWER_LIVE_RUNS=off. Default on, as on the Mac.
func liveRunsEnabled() bool { return os.Getenv("OXANSWER_LIVE_RUNS") != "off" }

func localLLMURL() string {
	if u := os.Getenv("OXANSWER_LOCAL_URL"); u != "" {
		return u
	}
	return "http://127.0.0.1:8098/v1"
}

// checkLocalLLM is the visible reason a live run refuses to start.
func checkLocalLLM() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(localLLMURL(), "/")+"/models", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("the local model server at %s is not reachable, and a live run never falls back to a paid model", localLLMURL())
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 500 {
		return fmt.Errorf("the local model server at %s answered %d", localLLMURL(), resp.StatusCode)
	}
	return nil
}

// liveEnv is the guarded environment of a live run: no paid credentials leak in.
func liveEnv(root, runs string) []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch {
		case k == "OXANSWER_WOWA_URL", k == "OXANSWER_WOWA_AUTH_HELPER": // the ox-browser is a fetcher, not a paid credential
			env = append(env, kv)
		case strings.HasPrefix(k, "ANTHROPIC_"), strings.HasPrefix(k, "DATAFORSEO"), strings.HasPrefix(k, "OXANSWER_"):
		default:
			env = append(env, kv)
		}
	}
	return append(env, "OXANSWER_ROOT="+root, "OXANSWER_RUNS="+runs, "OXANSWER_PROVIDER=local",
		"OXANSWER_CACHE_ONLY=1", "OXANSWER_DAILY_CAP=0", "OXANSWER_LOCAL_URL="+localLLMURL())
}

func liveRoots() (root, runs string) {
	auditSrc.Lock()
	defer auditSrc.Unlock()
	runs = auditSrc.runs
	root = auditSrc.repo
	if filepath.Base(runs) == "runs" {
		root = filepath.Dir(runs)
	}
	return root, runs
}

// liveInfo is a run's live state, from its pid file.
type liveInfo struct {
	Has     bool // this run was started from the panel
	Running bool
	Started time.Time
}

func liveOf(runID string) liveInfo {
	_, runs := liveRoots()
	if runs == "" || !idRE.MatchString(runID) {
		return liveInfo{}
	}
	p := filepath.Join(runs, runID, livePIDFile)
	b, err := os.ReadFile(p)
	if err != nil {
		return liveInfo{}
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	fi, _ := os.Stat(p)
	info := liveInfo{Has: true, Started: fi.ModTime()}
	if pid > 0 && syscall.Kill(pid, 0) == nil {
		info.Running = true
	}
	return info
}

func newLiveID(runs, slug string) string {
	base := time.Now().Format("20060102-1504") + "-" + slug
	id := base
	for i := 2; ; i++ {
		if _, err := os.Stat(filepath.Join(runs, id)); err != nil {
			return id
		}
		id = base + "-" + strconv.Itoa(i)
	}
}

func copyDir(src, dst string) error {
	return filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		t := filepath.Join(dst, rel)
		if fi.IsDir() {
			return os.MkdirAll(t, 0o755)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.Create(t)
		if err != nil {
			return err
		}
		defer out.Close()
		_, err = io.Copy(out, in)
		return err
	})
}

// startLive creates the new run dir (brief.json and raw/ copied from src, so
// measurement is a cache hit) and starts the flow on it. It returns the new id.
func (s *server) startLive(srcID string) (string, error) {
	if !liveRunsEnabled() {
		return "", fmt.Errorf("%s", liveRunsOffText)
	}
	root, runs := liveRoots()
	if runs == "" {
		return "", fmt.Errorf("the panel does not know where the runs live")
	}
	src, err := s.store.Run(srcID)
	if err != nil || src.Baseline {
		return "", fmt.Errorf("pick a measured check to run again")
	}
	if err := checkLocalLLM(); err != nil {
		return "", err
	}
	bin := filepath.Join(root, "flow", "bin", "oxanswer-flow")
	if _, err := os.Stat(bin); err != nil {
		return "", fmt.Errorf("the flow binary is missing: build it with `cd flow && go build -o bin/oxanswer-flow ./cmd/oxanswer-flow`")
	}
	for _, c := range s.store.Checks(src.Brief.Business.Domain) { // one live run per company
		if liveOf(c.RunID).Running {
			return "", fmt.Errorf("a check is already running (%s)", c.RunID)
		}
	}
	srcDir := filepath.Join(runs, srcID)
	id := newLiveID(runs, slugOf(src.Brief.Business.Name))
	dir := filepath.Join(runs, id)
	if err := os.MkdirAll(filepath.Join(dir, "logs"), 0o755); err != nil {
		return "", err
	}
	b, err := os.ReadFile(filepath.Join(srcDir, "brief.json"))
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "brief.json"), b, 0o644); err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(srcDir, "raw")); err == nil {
		if err := copyDir(filepath.Join(srcDir, "raw"), filepath.Join(dir, "raw")); err != nil {
			return "", err
		}
	}
	logf, err := os.Create(filepath.Join(dir, "logs", "flow.log"))
	if err != nil {
		return "", err
	}
	cmd := exec.Command(bin, "start", id) // #nosec G204 -- fixed binary, id generated here
	cmd.Dir, cmd.Env = root, liveEnv(root, runs)
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	_ = os.WriteFile(filepath.Join(dir, livePIDFile), []byte(strconv.Itoa(cmd.Process.Pid)), 0o644)
	go func() { _ = cmd.Wait(); _ = logf.Close() }()
	return id, nil
}

// startRun is POST /admin/do/run: start a live run, then go to its Workflow page.
func (s *server) startRun(w http.ResponseWriter, r *http.Request) {
	id, err := s.startLive(r.FormValue("run"))
	htmx := r.Header.Get("HX-Request") == "true"
	if err != nil {
		if htmx { // 200 so htmx swaps the reason in next to the button
			s.render(w, r, components.NoticeView(components.Notice{Level: components.NoticeDanger, Title: "Not started.", Text: err.Error()}))
			return
		}
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	run, _ := s.store.Run(id)
	dest := adminBase + "/tenant/" + slugOf(run.Brief.Business.Name) + "/workflow/?run=" + url.QueryEscape(id) + "&live=1"
	if htmx {
		w.Header().Set("HX-Redirect", dest)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, dest, http.StatusSeeOther)
}

// ---- ticker ----

type liveLine struct{ Text string }

// liveSentence narrates one trace event; "" = not worth a line (model-call noise).
func liveSentence(r *Run, e Event) string { return scrubPaths(liveSentenceRaw(r, e)) }

func liveSentenceRaw(r *Run, e Event) string {
	if strings.HasPrefix(e.Step, "llm:") {
		return ""
	}
	first := strings.Fields(e.Step + " ")[0]
	first, rest, _ := strings.Cut(first, ":")
	switch e.Stage + "/" + first {
	case "measure/call":
		f := strings.Fields(e.Step)
		if len(f) >= 3 {
			q := queryText(r, f[2])
			s := "Asking " + visEngine(f[1]) + ": " + clampWords(q, 110)
			if r.Brief.RunsPerQuery() > 1 && len(f) > 3 {
				s += " (" + strings.Replace(f[3], "run", "run ", 1) + ")"
			}
			if strings.Contains(e.Decision, "skip") || e.Decision == "skip" {
				return "No cached answer from " + visEngine(f[1]) + " for: " + clampWords(q, 80)
			}
			return s
		}
	case "diagnose/source":
		return "Reading " + rest + "…"
	case "diagnose/gap":
		return "Working out why competitors win: " + clampWords(queryText(r, rest), 110)
	case "diagnose/fetch":
		return "Fetching a page the assistants cite…"
	case "fix/writer":
		return "Writing a draft: " + liveDraft(r, e.Reason)
	case "fix/factcheck":
		act, _, _ := strings.Cut(e.Reason, ":")
		return "Checking " + liveDraft(r, act) + " against the site's facts…"
	case "fix/gate":
		act, _, _ := strings.Cut(e.Reason, ":")
		if e.Decision == "ready" {
			return liveDraft(r, act) + " passed the check and is ready for approval."
		}
		return liveDraft(r, act) + " needs facts from the expert."
	case "flow/workflow":
		switch e.Decision {
		case "started":
			return "Run started."
		case "waiting_approval", "paused":
			return "Waiting for your approval."
		case "completed":
			return "Run finished."
		case "failed":
			return "The run failed: " + errTail(e.Reason)
		}
		return ""
	case "flow/measure", "flow/diagnose", "flow/fix":
		switch e.Decision {
		case "ok", "skipped":
			return stageLabel(first) + " stage finished."
		case "failed":
			return stageLabel(first) + " stage failed: " + errTail(e.Reason)
		}
		return ""
	}
	if a := actor(e); a != "" {
		return humanBody(r, e)
	}
	return strings.TrimSuffix(systemBody(r, []Event{e}), "")
}

func queryText(r *Run, id string) string {
	if q, ok := r.Query(id); ok {
		return q.Text
	}
	return id
}

func liveDraft(r *Run, act string) string {
	act = strings.TrimSpace(reActID.FindString(act))
	for _, a := range r.Diag.Actions {
		if a.ID == act {
			return "\"" + clampWords(a.Title, 80) + "\""
		}
	}
	for _, d := range r.Fixes.Drafts {
		if d.ActionID == act {
			return "\"" + clampWords(d.Title, 80) + "\""
		}
	}
	return "a fix"
}

// liveLinesAfter narrates the events from index `after` on: the newest few.
func liveLinesAfter(r *Run, after int) ([]liveLine, int) {
	n := len(r.Trace)
	if after > n {
		after = 0
	}
	var out []liveLine
	for _, e := range r.Trace[after:] {
		if t := liveSentence(r, e); t != "" {
			out = append(out, liveLine{t})
		}
	}
	if len(out) > liveMaxLines {
		out = out[len(out)-liveMaxLines:]
	}
	return out, n
}

func liveLinesTail(r *Run, k int) []liveLine {
	var out []liveLine
	for _, e := range r.Trace {
		if t := liveSentence(r, e); t != "" {
			out = append(out, liveLine{t})
		}
	}
	if len(out) > k {
		out = out[len(out)-k:]
	}
	return out
}

// liveStage is the stepper position: 0 measure, 1 diagnose, 2 fix, 3 approval, 4 finished; failed marks a stop.
func liveStage(r *Run) (idx int, failed bool, waiting bool) {
	done := map[string]bool{}
	seen := map[string]bool{}
	for _, e := range r.Trace {
		switch {
		case e.Stage == "flow" && (e.Step == "measure" || e.Step == "diagnose" || e.Step == "fix"):
			switch e.Decision {
			case "ok", "skipped":
				done[e.Step] = true
			case "failed":
				failed = true
			}
		case e.Stage == "flow" && e.Step == "workflow":
			switch e.Decision {
			case "waiting_approval", "paused":
				waiting = true
			case "failed":
				failed = true
			}
		case e.Stage == "measure" || e.Stage == "diagnose" || e.Stage == "fix":
			seen[e.Stage] = true
		}
	}
	switch {
	case waiting || done["fix"]:
		idx = 3
	case done["diagnose"] || seen["fix"]:
		idx = 2
	case done["measure"] || seen["diagnose"]:
		idx = 1
	}
	return idx, failed, waiting
}

func liveStepper(r *Run, running bool) components.Stepper {
	idx, _, _ := liveStage(r)
	names := []string{"Measure", "Diagnose", "Fix", "Your approval"}
	steps := make([]components.Step, len(names))
	for i, n := range names {
		st := components.StepUpcoming
		switch {
		case i < idx:
			st = components.StepDone
		case i == idx:
			st = components.StepCurrent
		}
		steps[i] = components.Step{Label: n, State: st} // neutral; the accent marks the current step only
		if i == idx {
			steps[i].Tone = components.ToneBlue
		}
	}
	return components.Stepper{Label: "Run stages", Steps: steps}
}

// ---- counters (they highlight when a value changes) ----

type liveCounter struct{ Label, Value, Key string }

var flashes = struct {
	sync.Mutex
	m map[string]flashEntry
}{m: map[string]flashEntry{}}

type flashEntry struct {
	val string
	at  time.Time
}

// flashClass is "live-flash" for about 1.5 s after a value last changed.
func flashClass(runID, key, val string) string {
	flashes.Lock()
	defer flashes.Unlock()
	k := runID + "/" + key
	e, ok := flashes.m[k]
	if !ok || e.val != val {
		e = flashEntry{val: val, at: time.Now()}
		if !ok {
			e.at = time.Time{} // first sight is not a change
		}
		flashes.m[k] = e
	}
	if time.Since(e.at) < 1500*time.Millisecond {
		return "live-flash"
	}
	return ""
}

func liveCounters(r *Run) []liveCounter {
	calls := map[string]bool{}
	named := 0
	namedSeen := map[string]bool{}
	sources, gaps := map[string]bool{}, map[string]bool{}
	drafts, claims := map[string]bool{}, map[string]int{}
	tools := map[string]bool{}
	for _, e := range r.Trace {
		first := strings.Fields(e.Step + " ")[0]
		switch {
		case e.Stage == "measure" && first == "call":
			calls[e.Step] = true
			if strings.Contains(e.Reason, "target_named=True") && !namedSeen[e.Step] {
				namedSeen[e.Step] = true
				named++
			}
		case strings.HasPrefix(e.Step, "source:"):
			sources[e.Step] = true
		case strings.HasPrefix(e.Step, "gap:"):
			gaps[e.Step] = true
		case e.Stage == "fix" && e.Step == "writer":
			drafts[strings.SplitN(e.Reason, ":", 2)[0]] = true
		case e.Stage == "fix" && e.Step == "gate":
			if m := reClaims.FindStringSubmatch(e.Reason); m != nil {
				claims[strings.SplitN(e.Reason, ":", 2)[0]] = atoi(m[1])
			}
		}
		if t := eventTool(e); t != "" {
			tools[t] = true
		}
	}
	total := 0
	for _, q := range r.Brief.Queries {
		_ = q
		total += len(r.Brief.Engines) * r.Brief.RunsPerQuery()
	}
	nClaims := 0
	for _, n := range claims {
		nClaims += n
	}
	out := []liveCounter{{"Answers", fmt.Sprintf("%d of %d", len(calls), total), "answers"}}
	if r.HasVis {
		out = append(out, liveCounter{r.Brief.Business.Name + " named", fmt.Sprintf("%d of %d", r.Vis.Overall.Named, r.Vis.Overall.Total), "named"})
	} else {
		out = append(out, liveCounter{r.Brief.Business.Name + " named", fmt.Sprintf("%d so far", named), "named"})
	}
	out = append(out,
		liveCounter{"Sources read", strconv.Itoa(len(sources)), "sources"},
		liveCounter{"Gaps found", strconv.Itoa(len(gaps)), "gaps"},
		liveCounter{"Drafts written", strconv.Itoa(len(drafts)), "drafts"},
		liveCounter{"Claims checked", strconv.Itoa(nClaims), "claims"})
	if len(tools) > 0 {
		var ts []string
		for t := range tools {
			ts = append(ts, t)
		}
		sortStrings(ts)
		out = append(out, liveCounter{"Model", strings.Join(ts, ", "), "model"})
	}
	return out
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// liveElapsed runs from the pid file's write to now (or to the last event).
func liveElapsed(r *Run, info liveInfo) string {
	end := time.Now()
	if !info.Running && len(r.Trace) > 0 {
		if t, err := time.Parse(time.RFC3339, r.Trace[len(r.Trace)-1].TS); err == nil {
			end = t
		}
	}
	d := end.Sub(info.Started)
	if d < 0 {
		d = 0
	}
	return fmt.Sprintf("%d:%02d", int(d.Minutes()), int(d.Seconds())%60)
}

// liveResult is the one-line outcome once the run has parked or stopped.
func liveResult(r *Run) string {
	_, failed, waiting := liveStage(r)
	if failed {
		for i := len(r.Trace) - 1; i >= 0; i-- {
			if e := r.Trace[i]; e.Decision == "failed" || e.Step == "stage_failed" {
				return "Stopped: " + clampWords(e.Reason, 140)
			}
		}
		return "Stopped: a stage failed."
	}
	drafts, ready := len(r.Fixes.Drafts), 0
	for _, d := range r.Fixes.Drafts {
		if d.Status == "ready" {
			ready++
		}
	}
	s := fmt.Sprintf("Done: %s named in %d of %d answers, %d gaps, %d drafts (%d ready).", r.Brief.Business.Name,
		r.Vis.Overall.Named, r.Vis.Overall.Total, len(r.Diag.Gaps), drafts, ready)
	if waiting {
		s += " Waiting for your approval."
	}
	return s
}

// RunsPerQuery is how many times each engine answers each question (default 1).
func (b Brief) RunsPerQuery() int {
	if b.Runs > 0 {
		return b.Runs
	}
	return 1
}

// fragLive is GET /admin/frag/live/?run=&after=N: the lines since N appended to
// the ticker, the counters and stepper refreshed, and the next poller. When the
// run stops, the poller is replaced by one with no trigger (polling ends).
func (s *server) fragLive(w http.ResponseWriter, r *http.Request) {
	vm, ok := s.vm(r, r.URL.Query().Get("run"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	info := liveOf(vm.Run.ID)
	if !r.URL.Query().Has("after") { // no cursor: the whole standalone ticker (embed with hx-get, hx-trigger=load)
		vm.CBase = adminBase + "/tenant/" + slugOf(vm.Run.Brief.Business.Name)
		s.render(w, r, LiveTicker(vm, false))
		return
	}
	after, _ := strconv.Atoi(r.URL.Query().Get("after"))
	lines, n := liveLinesAfter(vm.Run, after)
	done := info.Has && !info.Running
	if done {
		lines = append(lines, liveLine{liveResult(vm.Run)})
	}
	s.render(w, r, LiveFragment(vm, info, lines, n, done))
}

// errTail is the last line of an error ("exit status 1: ...traceback..." keeps only
// the exception line), cut at a word near 160 characters, so a stack trace never
// reaches the page.
func errTail(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, "\n"); i >= 0 {
		s = strings.TrimSpace(s[i+1:])
	}
	if len(s) > 160 {
		s = s[:160]
		if i := strings.LastIndex(s, " "); i > 100 {
			s = s[:i]
		}
		s += "..."
	}
	return scrubPaths(s)
}
