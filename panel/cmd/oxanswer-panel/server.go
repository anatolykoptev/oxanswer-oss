package main

import (
	"context"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/a-h/templ"
	"github.com/anatolykoptev/go-panel/resource"
	"github.com/anatolykoptev/go-panel/shell"
	"github.com/anatolykoptev/go-panel/tenant"
)

type server struct {
	p     *resource.Panel
	store Store
	act   *Actions
	ops   *Operators
}

const (
	pageTitle    = "OxAnswer"
	recentSecs   = 10
	runCookie    = "oxa_run"
	httpInternal = "internal error"
)

// navJS submits the form of a switcher <select> on change (no inline handlers: CSP).
const navJS = `document.addEventListener("change",function(e){var t=e.target;if(t.matches&&t.matches("select[data-nav]")&&t.form){t.form.submit();}});`

// PageFunc is a page body: it renders from the loaded view-model (company run,
// CSRF token, URL bases). To add a page, write a templ `XPage(vm VM)` in its own
// file pair and add one row here.
type PageFunc func(vm VM) templ.Component

var pageRegistry = []struct {
	ID, Label, Group string
	Render           PageFunc
}{
	{"ai-live", "Live", "", AIFeedPage}, // listed only for a company whose host writes live.json (navVisible)
	{"overview", "Overview", "", Overview},
	{"traffic", "AI traffic", "", TrafficPage},
	{"queries", "Queries", "Measure", QueriesPage},
	{"visibility", "Competitors and sources", "Measure", VisibilityPage},
	{"why", "Gaps", "Improve", WhyPage},
	{"interview", "Expert interview", "Improve", InterviewPage},
	{"fixes", "Fixes", "Improve", FixesPage},
	{"workflow", "Workflow", "Audit", WorkflowPage},
	{"trace", "Agents", "Audit", TracePage},
	{"reliability", "Reliability", "Audit", ReliabilityPage},
}

func pageFor(id string) PageFunc {
	for _, p := range pageRegistry {
		if p.ID == id {
			return p.Render
		}
	}
	return TracePage
}

func (s *server) mount() {
	// Company = go-panel tenant. /admin/tenant/<slug>/<page>/ is stripped by the
	// panel's tenant resolver to /admin/<page>/ with the company on the context;
	// without a tenant the same URL redirects (cookie company, else the list).
	s.p.MountPage(resource.PageSpec{Path: "", Handler: s.companies})
	group := ""
	for _, pg := range pageRegistry {
		id := pg.ID
		if pg.Group != group && pg.Group != "" {
			group = pg.Group
			s.p.AddNav(shell.NavItem{Group: pg.Group, ID: "group:" + pg.Group})
		}
		s.p.MountPage(resource.PageSpec{Path: id, Aliases: []string{id}, Handler: func(w http.ResponseWriter, r *http.Request) { s.page(w, r, id) }})
		// Relative href: from /admin/tenant/<slug>/<page>/ it resolves to the same
		// company's page, so a click never leaves the tenant. Without a tenant (the
		// company list) the items are hidden.
		s.p.AddNav(shell.NavItem{ID: pg.ID, Label: pg.Label, URL: "../" + pg.ID + "/", Badge: s.badge(pg.ID), Visible: s.navVisible(pg.ID)})
	}
	for _, f := range []struct {
		path string
		h    http.HandlerFunc
	}{{"frag/strip", s.fragStrip}, {"frag/ai-live", s.fragAIFeed}, {"frag/trace", s.fragTrace}, {"frag/redraft", s.fragRedraft}, {"frag/draft", s.fragDraft}} {
		s.p.MountPage(resource.PageSpec{Path: f.path, Handler: f.h})
	}
	s.p.MountPage(resource.PageSpec{Path: "oxa-nav.js", Handler: func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write([]byte(navJS))
	}})
	// Every state-changing route goes through mountAction (approver only).
	for _, verb := range []string{"approve", "reject", "apply"} {
		s.mountAction("do/"+verb, s.decide(verb))
	}
	s.mountAction("do/run", s.startRun)
	s.p.MountPage(resource.PageSpec{Path: "frag/live", Handler: s.fragLive})
	s.p.MountPage(resource.PageSpec{Path: "frag/workflow", Handler: s.fragWorkflow})
	s.mountAction("do/answer", s.answer)
	s.mountAction("do/redraft", s.redraft)
	s.mountAction("do/query-add", s.queryAdd)
	s.mountAction("do/query-remove", s.queryRemove)
	s.mountPublish() // publish-check, publish-dry, publish-now (publish.go)
}

func (s *server) companyBySlug(slug string) (Company, bool) {
	for _, c := range s.store.Companies(primaryRoot) {
		if slugOf(c.Name) == slug {
			return c, true
		}
	}
	return Company{}, false
}

func (s *server) companies(w http.ResponseWriter, r *http.Request) {
	var items []CompanyItem
	for _, c := range s.companiesFor(r) {
		run, err := s.store.Run(c.RunID)
		if err != nil {
			continue
		}
		items = append(items, s.companyItem(c, run))
	}
	if err := s.p.RenderPage(w, r, pageTitle, "", CompanyList(items)); err != nil {
		http.Error(w, httpInternal, http.StatusInternalServerError)
	}
}

// companyItem is one start-page card: the headline count, per-engine counts and the
// loop state, all read through the Overview's own functions.
func (s *server) companyItem(c Company, run *Run) CompanyItem {
	base := adminBase + "/tenant/" + slugOf(c.Name)
	it := CompanyItem{Name: c.Name, Domain: c.Domain, Href: base + "/overview/", HasVis: run.HasVis,
		Named: run.Vis.Overall.Named, Total: run.Vis.Overall.Total, Engines: engineRows(run)}
	if it.Total > 0 {
		it.Percent = it.Named * 100 / it.Total
	}
	if !run.MeasuredAt.IsZero() {
		it.Checked = run.MeasuredAt.Local().Format("Jan 2, 15:04")
	}
	steps, _ := overviewModel(VM{Run: run, Prev: s.store.Previous(run), Base: adminBase, CBase: base, Latest: true})
	it.Steps = steps
	return it
}

// vm loads the run named by ?run= (form value on a POST), else the primary
// company's run. An id that is not a run on disk falls back to the default.
func (s *server) vm(r *http.Request, runID string) (VM, bool) {
	cos := s.companiesFor(r) // only the companies this operator may open
	if runID == "" {
		if c, err := r.Cookie(runCookie); err == nil {
			runID = c.Value
		}
	}
	if _, err := s.store.Run(runID); err != nil {
		runID = ""
	}
	if runID == "" && len(cos) > 0 {
		runID = cos[0].RunID
	}
	run, err := s.store.Run(runID)
	if err != nil {
		return VM{}, false
	}
	if _, ok := companyOfRun(cos, run); !ok { // a run of a company outside the operator's list
		return VM{}, false
	}
	by := approverFrom(r)
	hist := s.store.Checks(run.Brief.Business.Domain)
	prev := s.store.Previous(run)
	var prevRun *Run
	if prev != nil {
		prevRun, _ = s.store.Run(prev.RunID)
	}
	vm := VM{History: hist, Prev: prev, PrevRun: prevRun, Run: run, Companies: cos, Token: s.p.CSRFToken(r), By: by, Role: roleFrom(r), Err: map[string]string{},
		Redraft: s.act.Redraft(run.ID), Base: adminBase, Page: "overview"}
	if co, ok := companyOfRun(cos, run); ok {
		vm.CBase = adminBase + "/tenant/" + slugOf(co.Name)
		vm.Latest = run.ID == co.RunID
	}
	return vm, true
}

func (s *server) render(w http.ResponseWriter, r *http.Request, cs ...templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	for _, c := range cs {
		if err := c.Render(r.Context(), w); err != nil {
			return
		}
	}
}

func (s *server) page(w http.ResponseWriter, r *http.Request, id string) {
	if dom := r.URL.Query().Get("company"); dom != "" { // switcher: go to that company's same page
		for _, c := range s.companiesFor(r) {
			if slugOf(c.Name) == dom {
				http.Redirect(w, r, adminBase+"/tenant/"+dom+"/"+id+"/", http.StatusSeeOther)
				return
			}
		}
	}
	t := tenant.From(r.Context())
	if tenant.IsGlobal(t) { // no company in the URL
		http.Redirect(w, r, adminBase+"/", http.StatusFound) // the company is always in the URL, never a cookie
		return
	}
	co, ok := s.companyBySlug(t.CitySlug)
	if !ok {
		http.NotFound(w, r)
		return
	}
	runID := co.RunID
	if q := r.URL.Query().Get("run"); q != "" {
		if cand, err := s.store.Run(q); err == nil && cand.Brief.Business.Domain == co.Domain {
			runID = q
		}
	}
	vm, ok := s.vm(r, runID)
	if !ok {
		http.NotFound(w, r)
		return
	}
	vm.Page, vm.Latest = id, runID == co.RunID
	vm.CBase = adminBase + "/tenant/" + slugOf(co.Name)
	vm.Query = r.URL.Query().Get("q")
	if _, ok := vm.Run.Query(vm.Query); !ok {
		vm.Query = ""
	}
	vm.Params = r.URL.Query()
	if id == "traffic" {
		vm.Traffic = loadTraffic(s.store.Root, s.act.Runner.Repo, co.Domain)
	}
	if id == "queries" {
		s.loadCompanyQueries(&vm)
	}
	if id == "ai-live" {
		s.loadAIFeed(&vm, co.Domain)
	}
	vm.Filter = QueryFilter{Status: vm.Params.Get("f"), Set: vm.Params.Get("set"), Unnamed: vm.Params.Get("unnamed") == "1"}
	if err := s.p.RenderPage(w, r, pageTitle, id, Page(vm)); err != nil {
		http.Error(w, httpInternal, http.StatusInternalServerError)
	}
}

func (s *server) fragStrip(w http.ResponseWriter, r *http.Request) {
	if vm, ok := s.vm(r, r.URL.Query().Get("run")); ok {
		s.render(w, r, Loop(vm, false))
		return
	}
	http.NotFound(w, r)
}

// loadAIFeed fills what the Live page reads: live.json and the traffic snapshots (for the trend and call taps).
func (s *server) loadAIFeed(vm *VM, domain string) {
	vm.Traffic = loadTraffic(s.store.Root, s.act.Runner.Repo, domain)
	vm.AIFeed = loadLiveFeed(s.store.Root, domain)
	vm.AIInv = loadInventory(s.store.Root, vm.Run.ID)
}

// fragAIFeed is the Live page's 10-second refresh.
func (s *server) fragAIFeed(w http.ResponseWriter, r *http.Request) {
	if vm, ok := s.vm(r, r.URL.Query().Get("run")); ok {
		s.loadAIFeed(&vm, vm.Run.Brief.Business.Domain)
		s.render(w, r, AIFeedBody(vm))
		return
	}
	http.NotFound(w, r)
}

// navVisible says when a sidebar item shows: inside a company, and for Live only where the host writes live.json.
func (s *server) navVisible(page string) func(context.Context) bool {
	if page != "ai-live" {
		return inTenant
	}
	return func(ctx context.Context) bool {
		if !inTenant(ctx) {
			return false
		}
		co, ok := s.companyBySlug(tenant.From(ctx).CitySlug)
		return ok && hasLiveFeed(s.store.Root, co.Domain)
	}
}

func (s *server) fragTrace(w http.ResponseWriter, r *http.Request) {
	if vm, ok := s.vm(r, r.URL.Query().Get("run")); ok {
		vm.Params = r.URL.Query()
		vm.Page, vm.CBase = "trace", adminBase+"/tenant/"+slugOf(vm.Run.Brief.Business.Name)
		s.render(w, r, TracePanel(vm, false))
		return
	}
	http.NotFound(w, r)
}

// fragRedraft is the re-draft status line; for a few seconds after the job
// finishes it also swaps in the refreshed drafts.
func (s *server) fragRedraft(w http.ResponseWriter, r *http.Request) {
	vm, ok := s.vm(r, r.URL.Query().Get("run"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	cs := []templ.Component{RedraftLine(vm)}
	if vm.Redraft.State == stateDone && time.Since(vm.Redraft.Finished) < recentSecs*time.Second {
		cs = append(cs, FixesPanel(vm, true), Loop(vm, true))
	}
	s.render(w, r, cs...)
}

func (s *server) fragDraft(w http.ResponseWriter, r *http.Request) {
	d, md, err := s.store.Draft(r.URL.Query().Get("run"), r.URL.Query().Get("act"))
	if err != nil {
		http.Error(w, "no such draft", http.StatusNotFound)
		return
	}
	vm, ok := s.vm(r, r.URL.Query().Get("run"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	s.render(w, r, DraftViewFor(vm, *d, md))
}

// respond re-renders the panel an action touched plus the strip and trace
// (out of band). On a non-htmx POST it redirects back to the page.
func (s *server) respond(w http.ResponseWriter, r *http.Request, runID, errKey string, err error, panel func(VM) templ.Component) {
	vm, ok := s.vm(r, runID)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		vm.Err[errKey] = err.Error()
	}
	if r.Header.Get("HX-Request") != "true" {
		http.Redirect(w, r, adminBase+"/?run="+runID, http.StatusSeeOther)
		return
	}
	s.render(w, r, panel(vm), Loop(vm, true), TracePanel(vm, true))
}

func (s *server) decide(verb string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		run, act, by := r.FormValue("run"), r.FormValue("act"), approverFrom(r)
		var err error
		if verb == "apply" {
			err = s.act.Apply(run, act, by)
		} else {
			err = s.act.Decide(run, act, verb, by, true)
		}
		s.respond(w, r, run, verb+":"+act, err, func(vm VM) templ.Component { return FixesPanel(vm, false) })
	}
}

func (s *server) answer(w http.ResponseWriter, r *http.Request) {
	run, q := r.FormValue("run"), r.FormValue("q")
	err := s.act.SaveAnswer(run, q, r.FormValue("answer"), approverFrom(r))
	s.respond(w, r, run, "answer:"+q, err, func(vm VM) templ.Component { return InterviewPanel(vm) })
}

func (s *server) redraft(w http.ResponseWriter, r *http.Request) {
	run := r.FormValue("run")
	err := s.act.StartRedraft(run, approverFrom(r))
	s.respond(w, r, run, "redraft", err, func(vm VM) templ.Component { return InterviewPanel(vm) })
}

// badge is the sidebar count for a page: blocking questions open, drafts ready
// and not approved. The company comes from the tenant on the context.
func (s *server) badge(page string) func(context.Context) string {
	if page != "interview" && page != "fixes" {
		return nil
	}
	// One cache per company: a single shared cache showed one company's count in another's sidebar.
	var mu sync.Mutex
	per := map[string]func(context.Context) string{}
	return func(ctx context.Context) string {
		slug := tenant.From(ctx).CitySlug
		mu.Lock()
		f, ok := per[slug]
		if !ok {
			f = shell.CachedBadge(5*time.Second, func(context.Context) string {
				co, ok := s.companyBySlug(slug)
				if !ok {
					return ""
				}
				run, err := s.store.Run(co.RunID)
				if err != nil {
					return ""
				}
				c := countsOf(run)
				n := c.BlockingOpen
				if page == "fixes" {
					n = c.ReadyUnapproved
				}
				if n == 0 {
					return ""
				}
				return strconv.Itoa(n)
			})
			per[slug] = f
		}
		mu.Unlock()
		return f(ctx)
	}
}

// inTenant is the nav visibility rule: page entries show only under a company.
func inTenant(ctx context.Context) bool { return !tenant.IsGlobal(tenant.From(ctx)) }

// companyOfRun is the company a run belongs to (by domain).
func companyOfRun(cos []Company, run *Run) (Company, bool) {
	for _, c := range cos {
		if c.Domain == run.Brief.Business.Domain {
			return c, true
		}
	}
	return Company{}, false
}
