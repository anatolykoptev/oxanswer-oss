package main

// Publish: the second human step after "Add draft". The preflight checklist, "Publish draft" (dry run, shows the
// diff and the digest) and "Publish now" (a named reviewer's confirmation) all go through oxanswer-flow, so every
// step is in the workflow and the audit chain. The panel decides nothing about the rows: it shows what
// `oxanswer.fix preflight` wrote to runs/<id>/preflight/<action>.json.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/a-h/templ"
)

// PubRow is one preflight row, as written by the Python preflight.
type PubRow struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Short  string `json:"short"`
	OK     bool   `json:"ok"`
	Word   string `json:"word"`
	Reason string `json:"reason"`
}

type pubPreflight struct {
	Rows              []PubRow `json:"rows"`
	AllGreen          bool     `json:"all_green"`
	Red               []string `json:"red"`
	CheckedAt         string   `json:"checked_at"`
	ProvenanceSummary string   `json:"provenance_summary"`
	SuggestedBasis    string   `json:"suggested_basis"`
}

type pubRecord struct {
	Status      string `json:"status"`
	Reason      string `json:"reason"`
	Digest      string `json:"digest"`
	Diff        string `json:"diff"`
	Basis       string `json:"basis"`
	Note        string `json:"note"`
	DryRunAt    string `json:"dry_run_at"`
	PublishedBy string `json:"published_by"`
	PublishAt   string `json:"publish_at"`
	LiveURL     string `json:"live_url"`
	Published   bool   `json:"published"`
	Answer      string `json:"answer"`
}

type PubChange struct{ Field, Before, After string }

// PubState is everything the publish block of one draft renders.
type PubState struct {
	Show      bool
	Act       string
	Rows      []PubRow
	Checked   string
	Rec       pubRecord
	Basis     string
	Note      string
	Summary   string
	Changes   []PubChange
	RawDiff   string
	DryReady  bool // a dry run of the current draft is on screen: the confirm step
	Published bool
}

var pubBases = []string{"own-experience", "linked-job", "documented-source"}

var pubBasisWords = map[string]string{
	"own-experience":    "The owner's own experience",
	"linked-job":        "A specific job the shop did",
	"documented-source": "A documented source (bulletin, manual, measurement)",
}

func readJSONFile(path string, v any) bool {
	b, err := os.ReadFile(path)
	return err == nil && json.Unmarshal(b, v) == nil
}

// cmsWritesState says whether Apply may write a CMS draft for this run, and why in plain words. It mirrors
// oxanswer.fix.apply.cms_writes_allowed: the process env OXANSWER_CMS_WRITES=on, or a loopback target (the mock MCP).
func cmsWritesState(runID string) (on bool, text string) {
	_, runs := workflowRoots()
	var f struct {
		BaseURL string `json:"base_url"`
	}
	readJSONFile(filepath.Join(runs, runID, "facts.json"), &f)
	if strings.EqualFold(strings.TrimSpace(os.Getenv("OXANSWER_CMS_WRITES")), "on") {
		return true, "CMS writes are on: Apply saves a CMS draft on " + hostLabel(f.BaseURL) + "."
	}
	if u, err := url.Parse(f.BaseURL); err == nil {
		switch strings.ToLower(u.Hostname()) {
		case "127.0.0.1", "localhost", "::1":
			return true, "CMS writes go to a local test site (" + u.Host + "), not a real one."
		}
	}
	return false, "CMS writes are off on this instance: Apply prepares the payload and sends nothing to " + hostLabel(f.BaseURL) + "."
}

func hostLabel(base string) string {
	if u, err := url.Parse(base); err == nil && u.Host != "" {
		return u.Host
	}
	return "the site"
}

// pubShows says whether a draft has a CMS draft to publish: Apply wrote one and it is not a hand-off.
func pubShows(d Draft) bool {
	return d.Approval.State == "approved" && d.Apply != nil && (d.Apply.Status == "drafted" || d.Apply.Status == "drafted_no_digest")
}

// loadPub reads the preflight and publish records of one draft.
func loadPub(vm VM, d Draft) PubState {
	ps := PubState{Act: d.ActionID, Show: pubShows(d)}
	if vm.Run == nil || !ps.Show {
		return ps
	}
	_, runs := workflowRoots()
	dir := filepath.Join(runs, vm.Run.ID)
	var pf pubPreflight
	if readJSONFile(filepath.Join(dir, "preflight", d.ActionID+".json"), &pf) {
		ps.Rows, ps.Summary, ps.Basis = pf.Rows, pf.ProvenanceSummary, pf.SuggestedBasis
		ps.Checked = stamp(pf.CheckedAt)
	}
	readJSONFile(filepath.Join(dir, "publish", d.ActionID+".json"), &ps.Rec)
	ps.Published = ps.Rec.Published
	if ps.Rec.Basis != "" {
		ps.Basis, ps.Note = ps.Rec.Basis, ps.Rec.Note
	}
	if ps.Basis == "" {
		ps.Basis = "own-experience"
	}
	if ps.Note == "" {
		ps.Note = ps.Summary
	}
	// The confirm step shows only the dry run of a draft whose preflight is still all green and that is not
	// older than the preflight: after a re-check, the dry run is stale and has to be taken again.
	ps.DryReady = !ps.Published && ps.Rec.Status == "dry_run_ok" && ps.Rec.Digest != "" && ps.Rec.DryRunAt >= pf.CheckedAt && pubGreen(ps.Rows)
	if ps.DryReady {
		ps.Changes, ps.RawDiff = parseDiff(ps.Rec.Diff)
	}
	return ps
}

func pubGreen(rows []PubRow) bool {
	if len(rows) == 0 {
		return false
	}
	for _, r := range rows {
		if !r.OK {
			return false
		}
	}
	return true
}

// pubButton is the one rule for the "Publish draft" button: enabled only when every row is green. The
// reason is what the disabled button says. Nothing renders the button enabled except this.
func pubButton(rows []PubRow) (enabled bool, reason string) {
	if len(rows) == 0 {
		return false, "Run the checks first: there is no checklist for this draft yet."
	}
	var red []string
	for _, r := range rows {
		if !r.OK {
			red = append(red, r.Short)
		}
	}
	if len(red) > 0 {
		return false, "Fix the red fields first: " + strings.Join(red, ", ")
	}
	return true, ""
}

func parseDiff(raw string) ([]PubChange, string) {
	var d struct {
		Changes []struct {
			Field  string `json:"field"`
			Before any    `json:"before"`
			After  any    `json:"after"`
		} `json:"changes"`
	}
	if json.Unmarshal([]byte(raw), &d) != nil || len(d.Changes) == 0 {
		return nil, raw
	}
	show := func(v any) string {
		switch t := v.(type) {
		case nil:
			return "(empty)"
		case string:
			return clip(t, 6000)
		}
		b, _ := json.MarshalIndent(v, "", "  ")
		return clip(string(b), 6000)
	}
	var out []PubChange
	for _, c := range d.Changes {
		out = append(out, PubChange{c.Field, show(c.Before), show(c.After)})
	}
	return out, ""
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + " (shortened)"
	}
	return s
}

func rowStateClass(ok bool) string {
	if ok {
		return "pub-ok"
	}
	return "pub-bad"
}

func pubID(where, act string) string { return "pub-" + where + "-" + act }

// ---- actions ----

const (
	timeoutPublish  = 180 * time.Second
	stepApprove     = "approve"
	stepPublishGate = "publish_approve"
)

// stepStates reads `oxanswer-flow status` output: "  <step> <state>" lines.
func stepStates(out string) map[string]string {
	m := map[string]string{}
	for _, ln := range strings.Split(out, "\n") {
		if strings.HasPrefix(ln, "  ") {
			if f := strings.Fields(ln); len(f) >= 2 {
				m[f[0]] = f[1]
			}
		}
	}
	return m
}

// gateAt is the approval gate the run's latest workflow is parked at ("" = not parked at one).
func gateAt(out string) string {
	if !strings.Contains(out, "state=waiting_approval") {
		return ""
	}
	st := stepStates(out)
	for _, g := range []string{stepApprove, stepPublishGate} {
		if st[g] == "pending" || st[g] == "waiting_approval" {
			return g
		}
	}
	return ""
}

func (a *Actions) flowStatus(runID string) string {
	out, err := a.Runner.run(flowArgv(a.Runner.Repo, "status", flowPrefix+runID), timeoutDecide)
	if err != nil {
		return ""
	}
	return out
}

// openApproveGate parks the run's workflow at the fixes approval gate: a publish gate left open by an earlier
// batch is closed on the record first (it names the person), then a new round starts.
func (a *Actions) openApproveGate(runID, name string) error {
	repo := a.Runner.Repo
	at := gateAt(a.flowStatus(runID))
	if at == stepApprove {
		return nil
	}
	if at == stepPublishGate {
		if out, err := a.Runner.run(flowArgv(repo, "reject", flowPrefix+runID, "--gate", "publish", "--by", name,
			"--reason", "closed because new drafts were approved and added"), timeoutDecide); err != nil {
			return fmt.Errorf("the open publish gate could not be closed: %s", lastLine(out))
		}
	}
	out, err := a.Runner.run(flowArgv(repo, "start", runID, "--by", name, "--reason", "Approval round opened from the panel to apply approved drafts"), timeoutApply)
	if err != nil || !strings.Contains(out, "state=waiting_approval") {
		return fmt.Errorf("the workflow did not reach its approval gate: %s", lastLine(out))
	}
	return nil
}

// openPublishGate parks the workflow at publish_approve for one drafted action. From the approve gate it passes
// that action (Apply skips a draft that is already in the CMS, then preflight runs); from nothing it opens a round first.
func (a *Actions) openPublishGate(runID, actionID, name string) error {
	repo := a.Runner.Repo
	at := gateAt(a.flowStatus(runID))
	if at == stepPublishGate {
		return nil
	}
	if at == "" {
		out, err := a.Runner.run(flowArgv(repo, "start", runID, "--by", name, "--reason", "Round opened from the panel to publish a CMS draft"), timeoutApply)
		if err != nil || !strings.Contains(out, "state=waiting_approval") {
			return fmt.Errorf("the workflow did not reach its approval gate: %s", lastLine(out))
		}
	}
	out, err := a.Runner.run(flowApplyArgv(repo, runID, []string{actionID}, name), timeoutApply)
	if err != nil {
		return fmt.Errorf("the approval gate failed: %s", lastLine(out))
	}
	if gateAt(a.flowStatus(runID)) != stepPublishGate {
		return fmt.Errorf("the workflow did not reach the publish gate: %s", lastLine(out))
	}
	return nil
}

func (a *Actions) pubDraft(runID, actionID string) (Draft, string, error) {
	d, _, err := a.Store.Draft(runID, actionID)
	if err != nil {
		return Draft{}, "", err
	}
	dir, err := a.Store.RunDir(runID)
	if err != nil {
		return Draft{}, "", err
	}
	if !pubShows(*d) {
		return Draft{}, "", fmt.Errorf("this draft is not in the CMS as a draft: press Add draft first")
	}
	return *d, dir, nil
}

func (a *Actions) readPub(dir, actionID string) pubRecord {
	var r pubRecord
	readJSONFile(filepath.Join(dir, "publish", actionID+".json"), &r)
	return r
}

// Recheck runs the preflight again (read-only on the site).
func (a *Actions) Recheck(runID, actionID, by string) error {
	_, dir, err := a.pubDraft(runID, actionID)
	if err != nil {
		return err
	}
	name, err := CleanName(by)
	if err != nil {
		return err
	}
	out, err := a.Runner.run(flowArgv(a.Runner.Repo, "recheck", flowPrefix+runID, "--action", actionID, "--by", name), timeoutPublish)
	_ = AppendHumanEvent(dir, "publish check", "Preflight run by "+name, actionID+": "+lastLine(out), name, a.Now())
	if err != nil {
		return fmt.Errorf("the check failed: %s", lastLine(out))
	}
	return nil
}

func validBasis(b string) bool {
	for _, x := range pubBases {
		if x == b {
			return true
		}
	}
	return false
}

// PublishDry is the first click: a fresh preflight, then publishDraft with dryRun. The diff and the digest are
// stored for the confirm step. It refuses while any row is red, and says which.
func (a *Actions) PublishDry(runID, actionID, by, basis, note string) error {
	_, dir, err := a.pubDraft(runID, actionID)
	if err != nil {
		return err
	}
	name, err := CleanName(by)
	if err != nil {
		return err
	}
	if !validBasis(basis) {
		return fmt.Errorf("Choose what this page is based on")
	}
	if err := a.openPublishGate(runID, actionID, name); err != nil {
		return err
	}
	out, err := a.Runner.run(flowArgv(a.Runner.Repo, "publish-dry", flowPrefix+runID, "--action", actionID, "--basis", basis, "--note", strings.TrimSpace(note), "--by", name), timeoutPublish)
	rec := a.readPub(dir, actionID)
	_ = AppendHumanEvent(dir, "publish dry run", "Publish draft pressed by "+name, actionID+": "+lastLine(out), name, a.Now())
	if rec.Status == "dry_run_refused" {
		return fmt.Errorf("%s", rec.Reason)
	}
	if err != nil || rec.Status != "dry_run_ok" {
		why := rec.Reason
		if why == "" {
			why = lastLine(out)
		}
		return fmt.Errorf("the dry run failed: %s", why)
	}
	return nil
}

// PublishNow is the second click. The name comes from the signed-in session and must be typed again; the dry-run
// digest the reviewer saw is what is approved at the workflow's publish_approve gate.
func (a *Actions) PublishNow(runID, actionID, by, typed, digest, basis, note string) error {
	d, dir, err := a.pubDraft(runID, actionID)
	if err != nil {
		return err
	}
	name, err := CleanName(by)
	if err != nil {
		return err
	}
	if t, e := CleanName(typed); e != nil || !strings.EqualFold(t, name) {
		return fmt.Errorf("Type your own name to confirm: %s", name)
	}
	if !validBasis(basis) {
		return fmt.Errorf("Choose what this page is based on")
	}
	rec := a.readPub(dir, actionID)
	if rec.Status != "dry_run_ok" || rec.Digest == "" || rec.Digest != digest {
		return fmt.Errorf("The dry run on screen is out of date: press Publish draft again")
	}
	if basis != rec.Basis {
		return fmt.Errorf("The basis changed after the dry run: press Publish draft again")
	}
	var pf pubPreflight
	readJSONFile(filepath.Join(dir, "preflight", actionID+".json"), &pf)
	if ok, why := pubButton(pf.Rows); !ok {
		return fmt.Errorf("%s", why)
	}
	out, err := a.Runner.run(flowArgv(a.Runner.Repo, "approve", flowPrefix+runID, "--gate", "publish", "--actions", actionID, "--by", name,
		"--digest", digest, "--basis", basis, "--note", strings.TrimSpace(note)), timeoutPublish)
	after := a.readPub(dir, actionID)
	verdict := "Published"
	if err != nil || !after.Published {
		verdict = "Publish failed"
	}
	_ = AppendHumanEvent(dir, "publish", verdict+" by "+name, d.ActionID+": "+lastLine(out), name, a.Now())
	if err != nil || !after.Published {
		why := after.Reason
		if why == "" {
			why = lastLine(out)
		}
		return fmt.Errorf("Publish failed: %s", why)
	}
	return nil
}

// ---- routes ----

// mountPublish adds the three approver-only POST routes; each re-renders the publish block it came from.
func (s *server) mountPublish() {
	s.mountAction("do/publish-check", s.pubAct("check"))
	s.mountAction("do/publish-dry", s.pubAct("dry"))
	s.mountAction("do/publish-now", s.pubAct("now"))
}

func (s *server) pubAct(verb string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		run, act, by, where := r.FormValue("run"), r.FormValue("act"), approverFrom(r), r.FormValue("where")
		if where != "draft" {
			where = "row"
		}
		var err error
		switch verb {
		case "check":
			err = s.act.Recheck(run, act, by)
		case "dry":
			err = s.act.PublishDry(run, act, by, r.FormValue("basis"), r.FormValue("note"))
		case "now":
			err = s.act.PublishNow(run, act, by, r.FormValue("typed"), r.FormValue("digest"), r.FormValue("basis"), r.FormValue("note"))
		}
		s.respondPub(w, r, run, act, where, verb+":"+act, err)
	}
}

func (s *server) respondPub(w http.ResponseWriter, r *http.Request, run, act, where, errKey string, err error) {
	vm, ok := s.vm(r, run)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		vm.Err[errKey] = err.Error()
	}
	if r.Header.Get("HX-Request") != "true" {
		http.Redirect(w, r, adminBase+"/?run="+run, http.StatusSeeOther)
		return
	}
	var d *Draft
	for i := range vm.Run.Fixes.Drafts {
		if vm.Run.Fixes.Drafts[i].ActionID == act {
			d = &vm.Run.Fixes.Drafts[i]
		}
	}
	if d == nil {
		http.NotFound(w, r)
		return
	}
	cs := []templ.Component{PublishPanel(vm, *d, where)}
	if err == nil && where == "row" {
		cs = append(cs, Loop(vm, true), TracePanel(vm, true))
	}
	s.render(w, r, cs...)
}

// pubError is the failure text of the pressed publish control.
func pubError(vm VM, act string) string {
	for _, k := range []string{"check", "dry", "now"} {
		if m := vm.Err[k+":"+act]; m != "" {
			return m
		}
	}
	return ""
}

func shortDigest(d string) string {
	if len(d) > 12 {
		return d[:12]
	}
	return d
}
