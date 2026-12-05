package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
)

// The company's question list for future checks lives in
// runs/companies/<domain>/queries.json: {"queries":[{id,text,intent,added_by,added_at}]}.
// It is seeded from the newest run's brief on first use and read by
// `oxanswer new-brief` (measure/brief.py company_queries), so the next check
// measures what is listed here. A run's own brief.json is never touched: it is
// the frozen record of what that check measured. Seeded entries carry no
// added_by; the Queries page lists only the entries a person added.

const (
	queryFile    = "queries.json"
	queryMin     = 8
	queryMax     = 200
	queryAddStep = "query-add"
	queryRmStep  = "query-remove"
)

var (
	errQueryLen    = fmt.Errorf("The question needs %d to %d characters", queryMin, queryMax)
	errQueryDup    = errors.New("That question is already on the list")
	errQueryIntent = errors.New("Pick vendor or symptom")
	errQueryGone   = errors.New("No such added question")
	errQueryCo     = errors.New("This run has no company folder")

	queryIDRE = regexp.MustCompile(`^([A-Z])(\d+)$`)
)

type CompanyQuery struct {
	ID         string `json:"id"`
	Text       string `json:"text"`
	Intent     string `json:"intent"`
	TargetPage string `json:"target_page,omitempty"`
	AddedBy    string `json:"added_by,omitempty"`
	AddedAt    string `json:"added_at,omitempty"`
}

type companyQueries struct {
	Queries []CompanyQuery `json:"queries"`
}

func queriesPath(root, domain string) (string, error) {
	if !domainRE.MatchString(domain) {
		return "", errQueryCo
	}
	return filepath.Join(root, "companies", domain, queryFile), nil
}

// newestRunOf is the newest run of a company by id (ids start with a timestamp).
func (s Store) newestRunOf(domain string) (string, *Run) {
	ids := s.runIDs()
	for i := len(ids) - 1; i >= 0; i-- {
		if r, err := s.Run(ids[i]); err == nil && r.Brief.Business.Domain == domain {
			return ids[i], r
		}
	}
	return "", nil
}

// companyQueryList is the list future checks use: the file when it exists, else
// what the file would be seeded with (the newest run's brief queries).
func (s Store) companyQueryList(domain string) []CompanyQuery {
	if p, err := queriesPath(s.Root, domain); err == nil {
		if b, err := os.ReadFile(p); err == nil {
			var c companyQueries
			if json.Unmarshal(b, &c) == nil {
				return c.Queries
			}
		}
	}
	_, r := s.newestRunOf(domain)
	if r == nil {
		return nil
	}
	out := make([]CompanyQuery, 0, len(r.Brief.Queries))
	for _, q := range r.Brief.Queries {
		out = append(out, CompanyQuery{ID: q.ID, Text: q.Text, Intent: q.Intent, TargetPage: q.TargetPage})
	}
	return out
}

// addedQueries are the entries a person added, in list order.
func addedQueries(list []CompanyQuery) []CompanyQuery {
	var out []CompanyQuery
	for _, q := range list {
		if q.AddedBy != "" {
			out = append(out, q)
		}
	}
	return out
}

// queryIntents are the intents the list already uses (the form's choices);
// vendor and symptom when there is no list yet.
func queryIntents(list []CompanyQuery) []string {
	seen := map[string]bool{}
	var out []string
	for _, q := range list {
		if q.Intent != "" && !seen[q.Intent] {
			seen[q.Intent] = true
			out = append(out, q.Intent)
		}
	}
	if len(out) == 0 {
		return []string{"symptom", "vendor"}
	}
	sort.Strings(out)
	return out
}

// normQuery is the duplicate key: case and whitespace folded.
func normQuery(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// nextQueryID continues the company's own prefix scheme: the prefix most used by
// entries of this intent (A..Z, first letter on a tie), else the most used one
// overall, numbered after the highest number under that prefix.
func nextQueryID(list []CompanyQuery, intent string) string {
	byIntent, overall, maxN := map[string]int{}, map[string]int{}, map[string]int{}
	for _, q := range list {
		m := queryIDRE.FindStringSubmatch(q.ID)
		if m == nil {
			continue
		}
		overall[m[1]]++
		if q.Intent == intent {
			byIntent[m[1]]++
		}
		if n, _ := strconv.Atoi(m[2]); n > maxN[m[1]] {
			maxN[m[1]] = n
		}
	}
	pick := func(counts map[string]int) string {
		best := ""
		for p, n := range counts {
			if best == "" || n > counts[best] || (n == counts[best] && p < best) {
				best = p
			}
		}
		return best
	}
	p := pick(byIntent)
	if p == "" {
		p = pick(overall)
	}
	if p == "" {
		p = "Q"
	}
	return fmt.Sprintf("%s%02d", p, maxN[p]+1)
}

func writeQueriesFile(path string, list []CompanyQuery) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(companyQueries{Queries: list}, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// AddQuery appends one question to the company's list. The company is the one
// the run belongs to; who added it is the signed-in operator (by), never a form field.
func (a *Actions) AddQuery(runID, text, intent, by string) error {
	r, err := a.Store.Run(runID)
	if err != nil {
		return err
	}
	name, err := CleanName(by)
	if err != nil {
		return err
	}
	text = strings.Join(strings.Fields(text), " ")
	if n := len([]rune(text)); n < queryMin || n > queryMax {
		return errQueryLen
	}
	domain := r.Brief.Business.Domain
	path, err := queriesPath(a.Store.Root, domain)
	if err != nil {
		return err
	}
	a.qmu.Lock()
	defer a.qmu.Unlock()
	list := a.Store.companyQueryList(domain)
	if !qHas(queryIntents(list), intent) {
		return errQueryIntent
	}
	key := normQuery(text)
	for _, q := range list {
		if normQuery(q.Text) == key {
			return errQueryDup
		}
	}
	now := a.Now().UTC()
	q := CompanyQuery{ID: nextQueryID(list, intent), Text: text, Intent: intent, AddedBy: name, AddedAt: now.Format(time.RFC3339)}
	if err := writeQueriesFile(path, append(list, q)); err != nil {
		return err
	}
	return a.queryTrace(domain, queryAddStep, "Question added by "+name, q.ID+": "+text, name)
}

// RemoveQuery drops one person-added question; seeded ones are not removable here.
func (a *Actions) RemoveQuery(runID, id, by string) error {
	r, err := a.Store.Run(runID)
	if err != nil {
		return err
	}
	name, err := CleanName(by)
	if err != nil {
		return err
	}
	domain := r.Brief.Business.Domain
	path, err := queriesPath(a.Store.Root, domain)
	if err != nil {
		return err
	}
	a.qmu.Lock()
	defer a.qmu.Unlock()
	list := a.Store.companyQueryList(domain)
	var kept []CompanyQuery
	var gone *CompanyQuery
	for i, q := range list {
		if q.ID == id && q.AddedBy != "" {
			gone = &list[i]
			continue
		}
		kept = append(kept, q)
	}
	if gone == nil {
		return errQueryGone
	}
	if err := writeQueriesFile(path, kept); err != nil {
		return err
	}
	return a.queryTrace(domain, queryRmStep, "Question removed by "+name, gone.ID+": "+gone.Text, name)
}

// queryTrace is the audit line. No company-level audit trail exists (the hash
// chain is per run), so the operator and the text go to the company's newest
// run trace.jsonl as a human event, like every other act in the panel.
func (a *Actions) queryTrace(domain, step, decision, reason, by string) error {
	id, _ := a.Store.newestRunOf(domain)
	dir, err := a.Store.RunDir(id)
	if err != nil {
		return err
	}
	return AppendHumanEvent(dir, step, decision, reason, by, a.Now())
}

// ---- routes ----

func (s *server) queryAdd(w http.ResponseWriter, r *http.Request) {
	run := r.FormValue("run")
	err := s.act.AddQuery(run, r.FormValue("text"), r.FormValue("intent"), approverFrom(r))
	s.respondQueries(w, r, run, "query-add", err)
}

func (s *server) queryRemove(w http.ResponseWriter, r *http.Request) {
	run := r.FormValue("run")
	err := s.act.RemoveQuery(run, r.FormValue("id"), approverFrom(r))
	s.respondQueries(w, r, run, "query-remove", err)
}

// respondQueries re-renders the Queries region (htmx) or goes back to the page.
func (s *server) respondQueries(w http.ResponseWriter, r *http.Request, runID, errKey string, err error) {
	vm, ok := s.vm(r, runID)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if r.Header.Get("HX-Request") != "true" {
		http.Redirect(w, r, withRun(vm, vm.CBase+"/queries/"), http.StatusSeeOther)
		return
	}
	if err != nil {
		vm.Err[errKey] = err.Error()
	}
	vm.Page = "queries"
	s.loadCompanyQueries(&vm)
	s.render(w, r, QueriesRegion(vm))
}

func (s *server) loadCompanyQueries(vm *VM) {
	list := s.store.companyQueryList(vm.Run.Brief.Business.Domain)
	vm.Added, vm.Intents = addedQueries(list), queryIntents(list)
}

func queryAddURL(vm VM) templ.SafeURL { return templ.URL(vm.Base + "/do/query-add") }

// qAddedAt is " · Dec 4" after the operator's name.
func qAddedAt(at string) string {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return ""
	}
	return " · " + t.Local().Format("Jan 2, 15:04")
}
