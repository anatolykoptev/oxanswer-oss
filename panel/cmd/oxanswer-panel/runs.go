package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// idRE is the shape of a run id and of an action id. The id is only ever
// accepted after it also matches an entry on disk (see Store.Run, Store.Draft).
var idRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,120}$`)

const (
	nameMax      = 60
	answerMax    = 4000
	stateRunning = "running"
	stateDone    = "done"
	stateFailed  = "failed"
)

var (
	errBadID    = errors.New("bad id")
	errNoRun    = errors.New("unknown run")
	errNoAction = errors.New("unknown action")
	errNoQ      = errors.New("unknown question")
	errName     = errors.New("Sign in to do this")
)

// CleanName normalises the human behind a click: one line, no control
// characters, never starting with '-' (it is passed to a CLI as a value).
func CleanName(raw string) (string, error) {
	name := strings.Join(strings.Fields(raw), " ")
	if r := []rune(name); len(r) > nameMax {
		name = string(r[:nameMax])
	}
	if name == "" || strings.HasPrefix(name, "-") {
		return "", errName
	}
	for _, c := range name {
		if c < 32 {
			return "", errName
		}
	}
	return name, nil
}

type Brief struct {
	Business struct {
		Name   string `json:"name"`
		Domain string `json:"domain"`
		City   string `json:"city"`
	} `json:"business"`
	Queries []BriefQuery `json:"queries"`
	Engines []string     `json:"engines"`
	Runs    int          `json:"runs_per_query"`
}

type BriefQuery struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	Intent string `json:"intent"`
	Set    string `json:"set"`
	Group  string `json:"group"`
	// TargetPage is carried so a seeded company list rebuilds the same brief.
	TargetPage string `json:"target_page"`
}

// SetName is the query set the owner filters by.
func (q BriefQuery) SetName() string {
	for _, v := range []string{q.Set, q.Group, q.Intent} {
		if v != "" {
			return v
		}
	}
	return "all"
}

// Response is one line of answers.jsonl: one engine answering one query once.
type Response struct {
	QueryID     string   `json:"query_id"`
	Engine      string   `json:"engine"`
	Model       string   `json:"model"`
	Run         int      `json:"run"`
	Text        string   `json:"text"`
	Brands      []string `json:"brands_named"`
	TargetNamed bool     `json:"target_named"`
	TargetRank  *int     `json:"target_rank"`
	CitedURLs   []string `json:"cited_urls"`
}

type Action struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	QueryIDs     []string `json:"query_ids"`
	Kind         string   `json:"kind"`
	Job          string   `json:"job"`
	SourceDomain string   `json:"source_domain"`
	TargetURL    string   `json:"target_url"`
}

type Rate struct {
	Named   int      `json:"named"`
	Total   int      `json:"total"`
	Rate    float64  `json:"rate"`
	CILow   float64  `json:"ci_low"`
	CIHigh  float64  `json:"ci_high"`
	Model   string   `json:"model"`
	Engines []string `json:"engines"`
	Name    string   `json:"name"`
	Key     string   `json:"key"`
}

type Visibility struct {
	Overall      Rate            `json:"overall"`
	PerEngine    map[string]Rate `json:"per_engine"`
	Competitors  []Rate          `json:"competitors"`
	PerQuery     []PerQuery      `json:"per_query"` // type lives in queries.go
	CostUSD      float64         `json:"cost_usd"`
	Note         string          `json:"note"`
	CitedDomains []struct {
		Domain string `json:"domain"`
		Count  int    `json:"count"`
	} `json:"cited_domains"`
}

// Comparison is runs/<id>/comparison.json, written by `python -m oxanswer.measure.compare`: the later
// run against a baseline run. The panel prints its verdicts and never recomputes them.
type Comparison struct {
	BaselineRun string                  `json:"baseline_run"`
	Overall     CompareBlock            `json:"overall"`
	PerEngine   map[string]CompareBlock `json:"per_engine"`
}

type CompareBlock struct {
	Verdict  string      `json:"verdict"`
	Baseline CompareSide `json:"baseline"`
	Later    CompareSide `json:"later"`
}

type CompareSide struct {
	Named int `json:"named"`
	Total int `json:"total"`
}

type Provenance struct {
	SourceKind string `json:"source_kind"`
	URL        string `json:"url"`
	Quote      string `json:"quote"`
	FetchedAt  string `json:"fetched_at"`
	Verified   bool   `json:"verified"`
	// Expert answers carry the interview question, who answered and when.
	QuestionID string `json:"question_id"`
	AnsweredAt string `json:"answered_at"`
	By         string `json:"by"`
}

type Gap struct {
	QueryIDs        []string     `json:"query_ids"`
	Job             string       `json:"job"`
	Why             string       `json:"why_competitor_wins"`
	EvidenceURLs    []string     `json:"evidence_urls"`
	TargetPageURL   string       `json:"target_page_url"`
	Coverage        string       `json:"coverage"`
	MissingOnTarget []string     `json:"missing_on_target"`
	Provenance      []Provenance `json:"provenance"`
}

type Diagnosis struct {
	Crawl struct {
		Bots        map[string]string `json:"robots_ai_bots"`
		LLMSTxt     bool              `json:"llms_txt"`
		Sitemap     bool              `json:"sitemap"`
		SchemaTypes []string          `json:"schema_types"`
	} `json:"crawlability"`
	Gaps    []Gap    `json:"gaps"`
	Actions []Action `json:"actions"`
	Sources []Source `json:"sources"`
}

type Question struct {
	ID         string   `json:"id"`
	Question   string   `json:"question"`
	Why        string   `json:"why"`
	WhyURLs    []string `json:"why_urls"`
	AnswerKind string   `json:"answer_kind"`
	Blocks     bool     `json:"blocks_draft"`
	QueryIDs   []string `json:"query_ids"`
	ActionIDs  []string `json:"action_ids"`
	// Provenance is where the question came from: cited_source (a page an
	// assistant cited), forum, owner_docs, live_page.
	Provenance []Provenance `json:"provenance"`
}

type Answer struct {
	QuestionID string `json:"question_id"`
	Answer     string `json:"answer"`
	By         string `json:"by"`
	At         string `json:"at"`
}

type Claim struct {
	Text        string      `json:"text"`
	SentenceIdx *int        `json:"sentence_idx"`
	SourceURL   string      `json:"source_url"`
	FactID      string      `json:"fact_id"`
	Verified    bool        `json:"verified"`
	CheckNote   string      `json:"check_note"`
	FactIDs     []string    `json:"fact_ids"`
	Provenance  *Provenance `json:"provenance"`
	// CheckedAt and Checker (provider, model) are stamped by the fact check; old drafts have neither.
	CheckedAt string `json:"checked_at"`
	// CheckedFromLog: CheckedAt/Checker were read from the run's trace.jsonl at load time, not stamped on the claim.
	CheckedFromLog bool `json:"-"`
	Checker        *struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
	} `json:"checker"`
}

type Removed struct {
	Text      string `json:"text"`
	Verdict   string `json:"verdict"`
	CheckNote string `json:"check_note"`
}

// Humanize: Before and After count AI-tell families per paragraph (slop-scan); After is the page the reviewer sees.
type Humanize struct {
	Status           string `json:"status"` // done | clean | skipped | failed
	Reason           string `json:"reason"`
	Before           int    `json:"before"`
	After            int    `json:"after"`
	Rewrites         int    `json:"rewrites"`
	RejectedRewrites int    `json:"rejected_rewrites"`
}

type Draft struct {
	ActionID  string    `json:"action_id"`
	Kind      string    `json:"kind"`
	Path      string    `json:"path"`
	Title     string    `json:"title"`
	Status    string    `json:"status"`
	Claims    []Claim   `json:"claims"`
	Removed   []Removed `json:"removed_claims"`
	Questions []string  `json:"questions"`
	// Humanize is the humanize sub-step's record (writer -> humanize -> fact-check); nil on drafts older than the step.
	Humanize *Humanize `json:"humanize"`
	Approval struct {
		State string `json:"state"`
		By    string `json:"by"`
		At    string `json:"at"`
	} `json:"approval"`
	// Apply is set by `fix apply`: status drafted | payload_only | failed | credential_missing.
	Apply *struct {
		Status string `json:"status"`
		At     string `json:"at"`
		Reason string `json:"reason"`
	} `json:"apply"`
}

// Counts is what the card prints: verified sentences-worth of claims, claims
// the fact-check removed, and open questions (needs facts).
func (d Draft) Counts() (verified, removed, needs int) {
	for _, c := range d.Claims {
		if c.Verified {
			verified++
		} else {
			removed++
		}
	}
	return verified, removed + len(d.Removed), len(d.Questions)
}

type Fixes struct {
	Drafts []Draft `json:"drafts"`
}

type Event struct {
	TS       string  `json:"ts"`
	Stage    string  `json:"stage"`
	Step     string  `json:"step"`
	Decision string  `json:"decision"`
	Reason   string  `json:"reason"`
	CostUSD  float64 `json:"cost_usd"`
	By       string  `json:"by"`
	// Optional: written by events that call a model or tool.
	Provider   string          `json:"provider"`
	Model      string          `json:"model"`
	Role       string          `json:"role"`
	Tokens     json.RawMessage `json:"tokens"`
	DurationMS float64         `json:"duration_ms"`
	TokensIn   int             `json:"tokens_in"`
	TokensOut  int             `json:"tokens_out"`
}

// Run is everything one run page shows, read fresh from runs/<id>/.
type Run struct {
	ID        string
	Brief     Brief
	Vis       Visibility
	HasVis    bool
	Diag      Diagnosis
	HasDiag   bool
	Questions []Question
	Answers   []Answer
	Responses []Response
	Fixes     Fixes
	Trace     []Event
	Applied   int
	// ApplyStatus: action id -> status of apply/<id>.json (drafted, payload_only, ...).
	ApplyStatus map[string]string
	// AppliedAt: action id (apply/<id>.json) -> applied_at, only for applied fixes.
	AppliedAt map[string]string
	CostUSD   float64
	// Cmp: comparison.json against a baseline run; nil when there is none, or when it no longer
	// describes this run's visibility.json (the measurement was re-aggregated after it was written).
	Cmp *Comparison
	// Baseline: a manual app check shown from baseline-*.json; a different
	// protocol, never the delta base of an API check.
	Baseline   bool
	BaselineAt time.Time
	MeasuredAt time.Time
}

// Store reads run directories under Root. It never writes outside a run dir.
type Store struct {
	Root         string
	ShowFixtures bool
}

// summaryRE marks trace events whose cost repeats the cost of events already in
// the trace (stage totals), skipped when the run total is added up.
var summarySteps = map[string]bool{
	"measure/aggregate": true, "diagnose/done": true, "fix/fix": true, "fix/gate": true,
	"orchestrator/stage_done": true,
}

func readJSON(path string, v any) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return json.Unmarshal(b, v) == nil
}

func readJSONL(path string) []Event {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []Event
	for _, ln := range strings.Split(string(b), "\n") {
		var e Event
		if strings.TrimSpace(ln) != "" && json.Unmarshal([]byte(ln), &e) == nil {
			out = append(out, e)
		}
	}
	return out
}

// RunDir resolves a run id to its directory, only if the id is well-formed AND
// is a directory that exists directly under Root.
func (s Store) RunDir(id string) (string, error) {
	if !idRE.MatchString(id) {
		return "", errBadID
	}
	dir := filepath.Join(s.Root, id)
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return "", errNoRun
	}
	if _, err := os.Stat(filepath.Join(dir, "brief.json")); err != nil {
		return "", errNoRun
	}
	return dir, nil
}

const baselinePrefix = "baseline."

func (s Store) Run(id string) (*Run, error) {
	if rest, ok := strings.CutPrefix(id, baselinePrefix); ok {
		return s.baselineRun(rest)
	}
	dir, err := s.RunDir(id)
	if err != nil {
		return nil, err
	}
	r := &Run{ID: id}
	readJSON(filepath.Join(dir, "brief.json"), &r.Brief)
	r.HasVis = readJSON(filepath.Join(dir, "visibility.json"), &r.Vis)
	var cmp Comparison
	if readJSON(filepath.Join(dir, "comparison.json"), &cmp) && r.HasVis && cmp.Overall.Later.Named == r.Vis.Overall.Named &&
		cmp.Overall.Later.Total == r.Vis.Overall.Total {
		r.Cmp = &cmp
	}
	r.HasDiag = readJSON(filepath.Join(dir, "diagnosis.json"), &r.Diag)
	var iv struct {
		Questions []Question `json:"questions"`
	}
	readJSON(filepath.Join(dir, "interview.json"), &iv)
	r.Questions = iv.Questions
	for i := range r.Questions {
		if r.Questions[i].ID == "" {
			r.Questions[i].ID = "q" + string(rune('1'+i))
		}
	}
	readJSON(filepath.Join(dir, "expert-answers.json"), &r.Answers)
	readJSON(filepath.Join(dir, "fixes.json"), &r.Fixes)
	r.Responses = readResponses(filepath.Join(dir, "answers.jsonl"))
	r.Trace = readJSONL(filepath.Join(dir, "trace.jsonl"))
	fillCheckStamps(r)
	for _, e := range r.Trace {
		if !summarySteps[e.Stage+"/"+StepKind(e.Step)] {
			r.CostUSD += e.CostUSD
		}
	}
	r.MeasuredAt = measuredAt(dir, r.Trace)
	files, _ := filepath.Glob(filepath.Join(dir, "apply", "*.json"))
	for _, f := range files {
		var a struct {
			AppliedAt string `json:"applied_at"`
			Status    string `json:"status"`
		}
		if readJSON(f, &a) && a.AppliedAt != "" {
			r.Applied++
			if r.AppliedAt == nil {
				r.AppliedAt, r.ApplyStatus = map[string]string{}, map[string]string{}
			}
			id := strings.TrimSuffix(filepath.Base(f), ".json")
			r.AppliedAt[id], r.ApplyStatus[id] = a.AppliedAt, a.Status
		}
	}
	return r, nil
}

// Draft validates an action id against fixes.json (not just its shape) and
// returns the draft with its markdown, which is read only from drafts/.
func (s Store) Draft(runID, actionID string) (*Draft, string, error) {
	r, err := s.Run(runID)
	if err != nil {
		return nil, "", err
	}
	if !idRE.MatchString(actionID) {
		return nil, "", errBadID
	}
	dir, _ := s.RunDir(runID)
	for i := range r.Fixes.Drafts {
		d := &r.Fixes.Drafts[i]
		if d.ActionID != actionID {
			continue
		}
		md, _ := os.ReadFile(filepath.Join(dir, "drafts", actionID+".md"))
		return d, string(md), nil
	}
	return nil, "", errNoAction
}

// Company is one switcher entry: a business and its newest check.
type Company struct{ Name, Domain, RunID string }

// Check is one entry of a company's history, newest first.
type Check struct {
	RunID, Label string
	At           time.Time
	Sig          string // the query set: sorted query ids
	Baseline     bool
	Named, Total int
	Rate         float64
}

func measuredAt(dir string, trace []Event) time.Time {
	var last string
	for _, e := range trace {
		if e.Stage == "measure" && e.Step == "aggregate" {
			last = e.TS
		}
	}
	if t, err := time.Parse(time.RFC3339, last); err == nil {
		return t
	}
	if fi, err := os.Stat(filepath.Join(dir, "visibility.json")); err == nil {
		return fi.ModTime()
	}
	return time.Time{}
}

func (s Store) runIDs() []string {
	ents, _ := os.ReadDir(s.Root)
	var ids []string
	for _, e := range ents {
		if !e.IsDir() || (!s.ShowFixtures && strings.HasPrefix(e.Name(), "fixture")) {
			continue
		}
		if _, err := s.RunDir(e.Name()); err == nil {
			ids = append(ids, e.Name())
		}
	}
	sort.Strings(ids)
	return ids
}

type baselineFile struct {
	Date    string `json:"date"`
	Overall Rate   `json:"overall"`
	PerEng  map[string]Rate
}

func (s Store) baselineRun(runID string) (*Run, error) {
	r, err := s.Run(runID)
	if err != nil {
		return nil, err
	}
	dir, _ := s.RunDir(runID)
	files, _ := filepath.Glob(filepath.Join(dir, "baseline-*.json"))
	if len(files) == 0 {
		return nil, errNoRun
	}
	var b baselineFile
	if !readJSON(files[0], &b) {
		return nil, errNoRun
	}
	at, _ := time.ParseInLocation("2006-01-02", b.Date, time.Local)
	b2 := &Run{ID: baselinePrefix + runID, Brief: r.Brief, Baseline: true, BaselineAt: at, MeasuredAt: at, HasVis: true}
	b2.Vis = Visibility{Overall: b.Overall, PerEngine: map[string]Rate{}}
	return b2, nil
}

// Checks lists every measurement of a business, newest first: API checks from
// runs/*/visibility.json, plus a manual baseline where a run holds one.
func (s Store) Checks(domain string) []Check {
	var out []Check
	for _, id := range s.runIDs() {
		r, err := s.Run(id)
		if err != nil || r.Brief.Business.Domain != domain || !r.HasVis {
			continue
		}
		out = append(out, Check{RunID: id, Label: r.CheckLabel(), At: r.MeasuredAt, Sig: r.QuerySig(),
			Named: r.Vis.Overall.Named, Total: r.Vis.Overall.Total, Rate: r.Vis.Overall.Rate})
		if b, err := s.baselineRun(id); err == nil {
			out = append(out, Check{RunID: b.ID, Label: b.CheckLabel(), At: b.MeasuredAt, Baseline: true,
				Named: b.Vis.Overall.Named, Total: b.Vis.Overall.Total, Rate: b.Vis.Overall.Rate})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}

// QuerySig identifies the query set of a check (same set = comparable).
func (r *Run) QuerySig() string {
	ids := make([]string, 0, len(r.Brief.Queries))
	for _, q := range r.Brief.Queries {
		ids = append(ids, q.ID)
	}
	sort.Strings(ids)
	return strings.Join(ids, ",")
}

// CheckLabel is "Dec 4, 12:49, vendor questions" (or "Nov 24, manual app check").
func (r *Run) CheckLabel() string {
	if r.Baseline {
		return r.BaselineAt.Format("Jan 2") + ", manual app check"
	}
	return r.MeasuredAt.Local().Format("Jan 2, 15:04") + ", " + strings.Join(r.QuerySets(), " + ") + " questions"
}

// Previous is the newest earlier API check of the SAME query set, if any.
func (s Store) Previous(r *Run) *Check {
	if r.Baseline {
		return nil
	}
	for _, c := range s.Checks(r.Brief.Business.Domain) {
		if !c.Baseline && c.RunID != r.ID && c.At.Before(r.MeasuredAt) && c.Sig == r.QuerySig() {
			c := c
			return &c
		}
	}
	return nil
}

// Companies lists one entry per business (its newest API check), primary first.
func (s Store) Companies(primary string) []Company {
	best := map[string]Company{}
	for _, id := range s.runIDs() { // oldest first; later runs overwrite, a run with fixes wins ties
		r, err := s.Run(id)
		if err != nil || r.Brief.Business.Domain == "" {
			continue
		}
		cur, ok := best[r.Brief.Business.Domain]
		if ok && len(r.Fixes.Drafts) == 0 {
			if old, _ := s.Run(cur.RunID); old != nil && len(old.Fixes.Drafts) > 0 {
				continue
			}
		}
		best[r.Brief.Business.Domain] = Company{r.Brief.Business.Name, r.Brief.Business.Domain, id}
	}
	out := make([]Company, 0, len(best))
	for _, c := range best {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i].Domain == primary) != (out[j].Domain == primary) {
			return out[i].Domain == primary
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// AppendHumanEvent records a person's act in trace.jsonl with by=<name>.
func AppendHumanEvent(dir, step, decision, reason, by string, now time.Time) error {
	if len(reason) > 300 {
		reason = reason[:300]
	}
	line, err := json.Marshal(map[string]any{
		"ts": now.UTC().Format("2006-01-02T15:04:05+00:00"), "stage": "human", "step": step,
		"decision": decision, "reason": reason, "inputs_ref": step, "cost_usd": 0.0, "duration_ms": 0, "by": by,
	})
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, "trace.jsonl"), os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(line, '\n'))
	return err
}

func readResponses(path string) []Response {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []Response
	for _, ln := range strings.Split(string(b), "\n") {
		var x Response
		if strings.TrimSpace(ln) != "" && json.Unmarshal([]byte(ln), &x) == nil {
			out = append(out, x)
		}
	}
	return out
}
