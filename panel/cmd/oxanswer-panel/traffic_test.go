package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/anatolykoptev/go-panel/auth"
)

func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// acmeTraffic lays the Acme fixture (company record + one snapshot) out the way the collector
// writes it and loads it through loadTraffic.
func acmeTraffic(t *testing.T) Traffic {
	t.Helper()
	runs := t.TempDir()
	dir := filepath.Join(runs, "companies", "acme-garage.test")
	copyFile(t, "testdata/traffic/acme-company.json", filepath.Join(dir, "company.json"))
	copyFile(t, "testdata/traffic/acme-snapshot.json", filepath.Join(dir, "traffic", "20251204-183000.json"))
	tr := loadTraffic(runs, repoRoot(t), "acme-garage.test")
	if tr.ListErr != nil || tr.GA4 == nil || tr.Agents == nil {
		t.Fatalf("fixture did not load: %+v", tr)
	}
	return tr
}

func rowNamed(t *testing.T, rows []trafficRow, label string) trafficRow {
	t.Helper()
	for _, r := range rows {
		if r.Label == label {
			return r
		}
	}
	t.Fatalf("no row %q in %v", label, rows)
	return trafficRow{}
}

func labels(ps []period) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Label)
	}
	return out
}

// The oracle is Acme's GA4 for 2025-10-04 to 2025-12-04: chatgpt.com 40 sessions, google 68.
// Weeks are ISO (Monday first); google / cpc is in the snapshot raw but is not Google organic.
func TestPeopleSentByWeek(t *testing.T) {
	v := trafficModel(acmeTraffic(t), "week")
	if got, want := labels(v.Periods), []string{"Sep 29", "Oct 6", "Oct 13", "Oct 20", "Oct 27", "Nov 3", "Nov 10", "Nov 17", "Nov 24", "Dec 1"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("weeks %v want %v", got, want)
	}
	if !v.Periods[0].Partial || v.Periods[1].Partial {
		t.Errorf("only the week holding the window start is partial: %+v", v.Periods[:2])
	}
	chat, google := rowNamed(t, v.People, "ChatGPT"), rowNamed(t, v.People, "Google")
	if want := []int{0, 0, 1, 11, 4, 8, 3, 6, 4, 3}; !reflect.DeepEqual(chat.Vals, want) || chat.Total != 40 {
		t.Errorf("ChatGPT weekly %v total %d, want %v total 40", chat.Vals, chat.Total, want)
	}
	if want := []int{0, 12, 11, 5, 11, 9, 4, 3, 5, 8}; !reflect.DeepEqual(google.Vals, want) || google.Total != 68 {
		t.Errorf("Google weekly %v total %d, want %v total 68", google.Vals, google.Total, want)
	}
	if !google.Scale || chat.Scale {
		t.Error("Google is the scale row, ChatGPT is not")
	}
}

func TestPeopleSentByMonth(t *testing.T) {
	v := trafficModel(acmeTraffic(t), "month")
	if got, want := labels(v.Periods), []string{"Oct", "Nov", "Dec"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("months %v want %v", got, want)
	}
	if want := []int{16, 21, 3}; !reflect.DeepEqual(rowNamed(t, v.People, "ChatGPT").Vals, want) {
		t.Errorf("ChatGPT monthly %v want %v", rowNamed(t, v.People, "ChatGPT").Vals, want)
	}
	if want := []int{39, 21, 8}; !reflect.DeepEqual(rowNamed(t, v.People, "Google").Vals, want) {
		t.Errorf("Google monthly %v want %v", rowNamed(t, v.People, "Google").Vals, want)
	}
}

// Contacts are counted per source and per action; the four actions are never summed into one number.
func TestContactsPerSourceAndHeadline(t *testing.T) {
	v := trafficModel(acmeTraffic(t), "week")
	for _, w := range []struct {
		label         string
		total, last30 int
	}{
		{"ChatGPT call taps", 6, 4}, {"ChatGPT text taps", 4, 3}, {"ChatGPT lead forms", 2, 2},
		{"Google call taps", 3, 1}, {"Google text taps", 2, 2}, {"Google lead forms", 1, 0},
	} {
		r := rowNamed(t, v.Contacts, w.label)
		if r.Total != w.total || r.Last30 != w.last30 {
			t.Errorf("%s: total %d last30 %d, want %d and %d", w.label, r.Total, r.Last30, w.total, w.last30)
		}
	}
	for _, r := range v.Contacts {
		if strings.Contains(r.Label, "booking") {
			t.Errorf("an action with no sessions must not get a row: %q", r.Label)
		}
	}
	// The window ends 2025-12-04, so "last 30 days" is Nov 5 to Dec 4, whatever the clock says today.
	if want := "Last 30 days: ChatGPT 4 call taps, 3 text taps, 2 lead forms; Google 1 call tap, 2 text taps."; v.Headline != want {
		t.Errorf("headline %q want %q", v.Headline, want)
	}
	if v.HeadlineMeta != "The 30 days ending Dec 4, the last day of the analytics pull" {
		t.Errorf("meta %q", v.HeadlineMeta)
	}
}

// ChatGPT-User fetching deep pages is a person's question; home-page polling and robots are kept apart.
func TestAgentsByWeekAndMonthKeepChatGPTUserApart(t *testing.T) {
	tr := acmeTraffic(t)
	w := trafficModel(tr, "week")
	if got, want := labels(w.AgentPeriods), []string{"Oct 6", "Oct 13", "Oct 20", "Oct 27", "Nov 3", "Nov 10"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("agent weeks %v want %v", got, want)
	}
	for label, want := range map[string][]int{
		"ChatGPT-User, deep pages": {2, 18, 15, 3, 11, 6},
		"ChatGPT-User, home page":  {27, 204, 330, 235, 269, 127},
		"OAI-SearchBot":            {412, 474, 476, 232, 3428, 2704},
		"Googlebot":                {20, 61, 58, 196, 144, 117},
	} {
		if got := rowNamed(t, w.AgentRows, label).Vals; !reflect.DeepEqual(got, want) {
			t.Errorf("%s weekly %v want %v", label, got, want)
		}
	}
	if f := rowNamed(t, w.AgentRows, "ChatGPT-User, robots, sitemaps, assets"); f.Total != 3 {
		t.Errorf("machine files total %d want 3", f.Total)
	}
	m := trafficModel(tr, "month")
	if got, want := rowNamed(t, m.AgentRows, "OAI-SearchBot").Vals, []int{1481, 6245}; !reflect.DeepEqual(got[len(got)-2:], want) {
		t.Errorf("OAI-SearchBot monthly %v want ...%v (the week of Oct 27 straddles the month boundary)", got, want)
	}
	if got := rowNamed(t, m.AgentRows, "ChatGPT-User, deep pages").Vals; !reflect.DeepEqual(got[len(got)-2:], []int{37, 18}) {
		t.Errorf("ChatGPT-User deep monthly %v want ...[37 18]", got)
	}
	// "Last 30 days" counts back from the log's last day (Nov 15), not from today.
	if got := rowNamed(t, w.AgentRows, "ChatGPT-User, deep pages").Last30; got != 35 {
		t.Errorf("deep last30 %d want 35", got)
	}
}

func TestNotConnectedNamesWhatIsMissing(t *testing.T) {
	list, err := loadAIList(repoRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	v := trafficModel(Traffic{Domain: "oxdrum.com", List: list}, "week")
	if v.GA4.OK || !strings.Contains(v.GA4.Message, "Not connected. Missing: the GA4 property id") {
		t.Errorf("GA4 state %+v", v.GA4)
	}
	if v.Log.OK || !strings.Contains(v.Log.Message, "Not connected. Missing: where the access log is") {
		t.Errorf("log state %+v", v.Log)
	}
	if len(v.People)+len(v.Contacts)+len(v.AgentRows) != 0 {
		t.Error("a company with no data shows no rows")
	}
}

// Connection is per section: GA4 pulled but no log yet must not read as "not connected".
func TestSectionsAreIndependent(t *testing.T) {
	tr := acmeTraffic(t)
	tr.Agents = nil
	v := trafficModel(tr, "week")
	if !v.GA4.OK || v.Log.OK || !strings.Contains(v.Log.Message, "Access log not pulled yet") {
		t.Errorf("ga4 %+v log %+v", v.GA4, v.Log)
	}
	tr = acmeTraffic(t)
	tr.GA4 = nil
	if v := trafficModel(tr, "week"); v.GA4.OK || !strings.Contains(v.GA4.Message, "nothing pulled yet") || !v.Log.OK {
		t.Errorf("ga4 %+v log %+v", v.GA4, v.Log)
	}
}

func TestNewestSnapshotWinsAndIsNotMerged(t *testing.T) {
	runs := t.TempDir()
	dir := filepath.Join(runs, "companies", "acme-garage.test", "traffic")
	copyFile(t, "testdata/traffic/acme-snapshot.json", filepath.Join(dir, "20251204-183000.json"))
	newer := `{"schema":1,"pulled_at":"2026-12-05T09:00:00Z","ga4":{"start":"2026-12-01","end":"2026-12-04","sessions":[{"date":"2026-12-02","ref":"chatgpt","sessions":9}],"events":[]},"agents":null}`
	if err := os.WriteFile(filepath.Join(dir, "20261205-090000.json"), []byte(newer), 0o644); err != nil {
		t.Fatal(err)
	}
	tr := loadTraffic(runs, repoRoot(t), "acme-garage.test")
	if tr.GA4.End != "2026-12-04" || len(tr.GA4.Sessions) != 1 {
		t.Errorf("GA4 must come from the newest snapshot alone: %+v", tr.GA4)
	}
	if tr.Agents == nil || tr.Agents.End != "2025-11-15" {
		t.Error("the log section falls back to the newest snapshot that has one")
	}
}

func TestADomainThatIsAPathLoadsNothing(t *testing.T) {
	tr := loadTraffic(t.TempDir(), repoRoot(t), "../../etc")
	if tr.GA4 != nil || tr.HasRecord {
		t.Error("a path-shaped domain must not be read")
	}
}

// trafficEnv signs in and lays a snapshot under the named company's domain (x.com = Xco).
func trafficEnv(t *testing.T, list string) (*authEnv, string) {
	t.Helper()
	e := newAuthEnv(t, auth.RateRule{Limit: 100, Window: time.Minute})
	root := filepath.Dir(e.store.Root)
	if list == "" {
		copyFile(t, filepath.Join(repoRoot(t), aiListRel), filepath.Join(root, aiListRel))
	} else if err := os.MkdirAll(filepath.Join(root, "oxanswer", "traffic"), 0o755); err != nil || os.WriteFile(filepath.Join(root, aiListRel), []byte(list), 0o644) != nil {
		t.Fatal("cannot write the list")
	}
	dir := filepath.Join(e.store.Root, "companies", "x.com")
	copyFile(t, "testdata/traffic/acme-company.json", filepath.Join(dir, "company.json"))
	copyFile(t, "testdata/traffic/acme-snapshot.json", filepath.Join(dir, "traffic", "20251204-183000.json"))
	cookie, _ := e.login("Vic Viewer", testPassword)
	return e, cookie
}

func TestTrafficPageRendersThroughTheServer(t *testing.T) {
	e, cookie := trafficEnv(t, "")
	r := e.do("GET", adminBase+"/tenant/xco/traffic/", cookie, nil, nil)
	body := readBody(r)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("status %d", r.StatusCode)
	}
	for _, s := range []string{
		`<div class="kpi-label">ChatGPT call taps</div><div class="kpi-value"><span>4</span>`, `<div class="kpi-label">Google text taps</div>`, "30 days to Dec 4",
		"ChatGPT sessions per week", "ChatGPT-User deep-page fetches per week", `class="filter-chip active"`,
		"People sent by AI assistants", "Contact taps from them", "AI agents reading the site",
		"ChatGPT-User, deep pages", "ChatGPT-User, home page",
		"Analytics counts only visitors who accepted cookies, so the real numbers are at least these.",
		"By month", `href="/admin/tenant/xco/traffic/?by=month"`,
	} {
		if !strings.Contains(body, s) {
			t.Errorf("page lacks %q", s)
		}
	}
	m := readBody(e.do("GET", adminBase+"/tenant/xco/traffic/?by=month", cookie, nil, nil))
	if !strings.Contains(m, ">Oct") || !strings.Contains(m, "By week") {
		t.Error("?by=month must render month columns")
	}
	// y.com has no record and no snapshot: it says what is missing instead of showing zeros.
	y := readBody(e.do("GET", adminBase+"/tenant/yco/traffic/", cookie, nil, nil))
	for _, s := range []string{"Not connected. Missing: the GA4 property id", "Not connected. Missing: where the access log is"} {
		if !strings.Contains(y, s) {
			t.Errorf("unconnected company page lacks %q", s)
		}
	}
}

// Mutation: make the page or loadTraffic keep its own referrer or agent list and a source added only
// to ai_sources.json stops showing up here, so this goes RED.
func TestPageShowsASourceAddedOnlyToTheSharedList(t *testing.T) {
	var l map[string]any
	b, err := os.ReadFile(filepath.Join(repoRoot(t), aiListRel))
	if err != nil || json.Unmarshal(b, &l) != nil {
		t.Fatal("cannot read the real list", err)
	}
	l["referrers"] = append(l["referrers"].([]any), map[string]any{"id": "sentinel", "label": "Sentinel AI", "group": "ai", "ga4": []any{map[string]any{"source": "sentinel.example"}}})
	l["agents"] = append(l["agents"].([]any), map[string]any{"id": "sentinelbot", "label": "SentinelBot", "role": "test", "ua": []any{"SentinelBot"}})
	mod, _ := json.Marshal(l)
	e, cookie := trafficEnv(t, string(mod))
	snap := filepath.Join(e.store.Root, "companies", "x.com", "traffic", "20261206-100000.json")
	extra := `{"schema":1,"pulled_at":"2026-12-06T10:00:00Z",
	 "ga4":{"start":"2026-12-01","end":"2026-12-05","sessions":[{"date":"2026-12-02","source":"sentinel.example","medium":"referral","ref":"sentinel","sessions":7}],"events":[]},
	 "agents":{"start":"2026-12-01","end":"2026-12-05","days":[{"date":"2026-12-02","agent":"sentinelbot","total":5,"home":5,"deep":0,"files":0}]}}`
	if err := os.WriteFile(snap, []byte(extra), 0o644); err != nil {
		t.Fatal(err)
	}
	body := readBody(e.do("GET", adminBase+"/tenant/xco/traffic/", cookie, nil, nil))
	for _, s := range []string{"Sentinel AI", "SentinelBot"} {
		if !strings.Contains(body, s) {
			t.Errorf("a source in the shared list must reach the page: %q missing", s)
		}
	}
}

// Every referrer and agent of the real list gets a row: the check is derived from the file, not a copy.
func TestEveryListedSourceHasARow(t *testing.T) {
	tr := acmeTraffic(t)
	v := trafficModel(tr, "week")
	for _, r := range tr.List.Referrers {
		rowNamed(t, v.People, r.Label)
	}
	for _, a := range tr.List.Agents {
		if !a.SplitHome {
			rowNamed(t, v.AgentRows, a.Label)
		}
	}
	if len(tr.List.Referrers) < 6 || len(tr.List.Agents) < 10 {
		t.Errorf("the list shrank: %d referrers, %d agents", len(tr.List.Referrers), len(tr.List.Agents))
	}
}

func TestAViewerOfAnotherCompanyCannotOpenThePage(t *testing.T) {
	e, _ := trafficEnv(t, "")
	cookie, _ := e.login("Rae Restricted", testPassword)
	if r := e.do("GET", adminBase+"/tenant/xco/traffic/", cookie, nil, nil); r.StatusCode == http.StatusOK {
		t.Error("an operator limited to yco opened xco's AI traffic")
	}
}
