package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anatolykoptev/go-panel/auth"
)

const queryBrief = `{"business":{"name":"Xco","domain":"x.com"},"queries":[
 {"id":"A01","text":"Who fixes Volvo coding near me?","intent":"vendor"},
 {"id":"A02","text":"Best Volvo key programmer in town","intent":"vendor"},
 {"id":"B01","text":"My Volvo will not start after a battery swap","intent":"symptom"}]}`

// queryEnv is the auth env with a brief that has queries; it returns the brief's bytes for the frozen-record check.
func queryEnv(t *testing.T) (*authEnv, string, []byte) {
	t.Helper()
	e := newAuthEnv(t, auth.RateRule{Limit: 100, Window: time.Minute})
	bp := filepath.Join(e.store.Root, "run-1", "brief.json")
	if err := os.WriteFile(bp, []byte(queryBrief), 0o644); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(bp)
	return e, filepath.Join(e.store.Root, "companies", "x.com", "queries.json"), b
}

func readQueryFile(t *testing.T, path string) []CompanyQuery {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("queries.json not written: %v", err)
	}
	var c companyQueries
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c.Queries
}

func addForm(csrf, text, intent string) url.Values {
	return url.Values{"_csrf": {csrf}, "run": {"run-1"}, "text": {text}, "intent": {intent}, "by": {"Someone"}, "added_by": {"Someone"}}
}

func TestQueryAddWritesSessionName(t *testing.T) {
	e, path, brief := queryEnv(t)
	cookie, csrf := e.signedIn("Ada Approver")
	r := e.do("POST", adminBase+"/do/query-add", cookie, addForm(csrf, "  Who   programs Volvo  lighting modules? ", "vendor"), map[string]string{"HX-Request": "true"})
	if r.StatusCode != 200 {
		t.Fatalf("approver add: %d", r.StatusCode)
	}
	body := readBody(r)
	if !strings.Contains(body, "Who programs Volvo lighting modules?") || !strings.Contains(body, "measured at the next check") {
		t.Errorf("the region does not list the pending question: %s", body)
	}
	list := readQueryFile(t, path)
	if len(list) != 4 {
		t.Fatalf("want 3 seeded + 1 added, got %+v", list)
	}
	got := list[3]
	if got.ID != "A03" || got.Intent != "vendor" || got.Text != "Who programs Volvo lighting modules?" || got.AddedBy != "Ada Approver" {
		t.Errorf("added entry: %+v", got)
	}
	if _, err := time.Parse(time.RFC3339, got.AddedAt); err != nil {
		t.Errorf("added_at %q: %v", got.AddedAt, err)
	}
	if list[0].AddedBy != "" || list[0].ID != "A01" {
		t.Errorf("the seed must not claim an operator: %+v", list[0])
	}
	// A symptom continues the symptom prefix.
	if r := e.do("POST", adminBase+"/do/query-add", cookie, addForm(csrf, "Why does my head unit screen flicker?", "symptom"), nil); r.StatusCode >= 400 {
		t.Fatalf("second add: %d", r.StatusCode)
	}
	if list = readQueryFile(t, path); list[4].ID != "B02" {
		t.Errorf("symptom id: %+v", list[4])
	}
	// The audit line: the operator and the text, in the run's trace.
	run, _ := e.store.Run("run-1")
	var found bool
	for _, ev := range run.Trace {
		if ev.Step == queryAddStep && ev.By == "Ada Approver" && strings.Contains(ev.Reason, "Who programs Volvo lighting modules?") {
			found = true
		}
	}
	if !found {
		t.Errorf("no query-add trace line: %+v", run.Trace)
	}
	if after, _ := os.ReadFile(filepath.Join(e.store.Root, "run-1", "brief.json")); string(after) != string(brief) {
		t.Error("the run's brief.json changed")
	}
	// Atomic write leaves no temp file.
	if _, err := os.Stat(path + ".tmp"); err == nil {
		t.Error("temp file left behind")
	}
}

// Mutation: dropping RequiredRole from mountAction (or mounting do/query-add with MountAction directly) turns this red: the viewer's POST would write the file.
func TestQueryAddViewerRefused(t *testing.T) {
	e, path, _ := queryEnv(t)
	cookie, csrf := e.signedIn("Vic Viewer")
	for _, p := range []string{"do/query-add", "do/query-remove"} {
		f := addForm(csrf, "Who programs Volvo lighting modules?", "vendor")
		f.Set("id", "A01")
		if r := e.do("POST", adminBase+"/"+p, cookie, f, nil); r.StatusCode != http.StatusForbidden {
			t.Errorf("viewer POST %s: %d, want 403", p, r.StatusCode)
		}
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("a viewer's POST wrote queries.json")
	}
	page := readBody(e.do("GET", adminBase+"/tenant/xco/queries/", cookie, nil, nil))
	if strings.Contains(page, "do/query-add") || strings.Contains(page, `name="text"`) {
		t.Error("the add form is visible to a viewer")
	}
}

func TestQueryAddFormShownToApprover(t *testing.T) {
	e, _, _ := queryEnv(t)
	cookie, _ := e.signedIn("Ada Approver")
	page := readBody(e.do("GET", adminBase+"/tenant/xco/queries/", cookie, nil, nil))
	if !strings.Contains(page, "do/query-add") || !strings.Contains(page, "Added for the next check") || !strings.Contains(page, `<option value="symptom">`) {
		t.Error("approver does not see the form, the section or the intents")
	}
}

func TestQueryAddRejects(t *testing.T) {
	e, path, _ := queryEnv(t)
	cookie, csrf := e.signedIn("Ada Approver")
	hx := map[string]string{"HX-Request": "true"}
	for name, c := range map[string]struct{ text, intent, want string }{
		"duplicate of a seeded one, case and spaces": {"  who fixes  Volvo CODING near me?", "vendor", "already on the list"},
		"too short":      {"Volvo?", "vendor", "8 to 200"},
		"too long":       {strings.Repeat("x", 201), "vendor", "8 to 200"},
		"blank":          {"        ", "vendor", "8 to 200"},
		"unknown intent": {"Who programs Volvo lighting modules?", "navigational", "Pick vendor or symptom"},
	} {
		r := e.do("POST", adminBase+"/do/query-add", cookie, addForm(csrf, c.text, c.intent), hx)
		if body := readBody(r); !strings.Contains(body, c.want) {
			t.Errorf("%s: response lacks %q", name, c.want)
		}
		if _, err := os.Stat(path); err == nil {
			t.Fatalf("%s: queries.json written", name)
		}
	}
	// A duplicate of an added question is refused too, and the list keeps one copy.
	e.do("POST", adminBase+"/do/query-add", cookie, addForm(csrf, "Who programs Volvo lighting modules?", "vendor"), hx)
	r := e.do("POST", adminBase+"/do/query-add", cookie, addForm(csrf, "who programs volvo lighting modules?", "symptom"), hx)
	if !strings.Contains(readBody(r), "already on the list") || len(readQueryFile(t, path)) != 4 {
		t.Error("duplicate of an added question accepted")
	}
}

func TestQueryRemoveOnlyAdded(t *testing.T) {
	e, path, _ := queryEnv(t)
	cookie, csrf := e.signedIn("Ada Approver")
	hx := map[string]string{"HX-Request": "true"}
	e.do("POST", adminBase+"/do/query-add", cookie, addForm(csrf, "Who programs Volvo lighting modules?", "vendor"), hx)
	rm := func(id string) string {
		return readBody(e.do("POST", adminBase+"/do/query-remove", cookie, url.Values{"_csrf": {csrf}, "run": {"run-1"}, "id": {id}}, hx))
	}
	if !strings.Contains(rm("A01"), "No such added question") || len(readQueryFile(t, path)) != 4 {
		t.Error("a seeded question was removable")
	}
	rm("A03")
	if list := readQueryFile(t, path); len(list) != 3 || list[2].ID != "B01" {
		t.Errorf("after remove: %+v", list)
	}
}
