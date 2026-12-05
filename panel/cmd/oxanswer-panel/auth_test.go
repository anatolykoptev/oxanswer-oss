package main

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anatolykoptev/go-panel/auth"
)

// The panel behind real sign-in, end to end over a loopback server: the stack the
// owner's browser talks to (hostGuard, runScope, go-panel's session, role gate,
// CSRF, tenant authorizer), with a fake CLI runner so nothing is executed.

const testPassword = "correct horse battery"

type authEnv struct {
	t     *testing.T
	base  string
	store Store
	ops   *Operators
	mu    sync.Mutex
	calls [][]string
}

func (e *authEnv) execCalls() [][]string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([][]string(nil), e.calls...)
}

func newAuthEnv(t *testing.T, rate auth.RateRule) *authEnv {
	t.Helper()
	root := t.TempDir()
	runs := filepath.Join(root, "runs")
	for _, c := range []struct{ id, name, domain string }{{"run-1", "Xco", "x.com"}, {"run-2", "Yco", "y.com"}} {
		dir := filepath.Join(runs, c.id)
		_ = os.MkdirAll(filepath.Join(dir, "drafts"), 0o755)
		_ = os.WriteFile(filepath.Join(dir, "brief.json"), []byte(`{"business":{"name":"`+c.name+`","domain":"`+c.domain+`"}}`), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "fixes.json"), []byte(`{"drafts":[{"action_id":"act-01","status":"ready","approval":{"state":"pending"}}]}`), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "interview.json"), []byte(`{"questions":[{"id":"q-01","question":"?"}]}`), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "drafts", "act-01.md"), []byte("# T\n\nA sentence.\n"), 0o644)
	}
	hash, err := auth.HashPassword(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	opsPath := filepath.Join(root, "operators.json")
	b, _ := json.Marshal(operatorsDoc{Operators: []Operator{
		{Name: "Ada Approver", PasswordHash: hash, Role: roleApprover, Companies: []string{allCompanies}},
		{Name: "Vic Viewer", PasswordHash: hash, Role: roleViewer, Companies: []string{allCompanies}},
		{Name: "Rae Restricted", PasswordHash: hash, Role: roleApprover, Companies: []string{"yco"}},
	}})
	if err := os.WriteFile(opsPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
	e := &authEnv{t: t, store: Store{Root: runs}, ops: &Operators{Path: opsPath}}
	runner := Runner{Repo: root, RunsDir: runs, Exec: func(_ context.Context, argv []string, _ string, _ []string) (string, error) {
		e.mu.Lock()
		e.calls = append(e.calls, argv)
		e.mu.Unlock()
		return "", nil
	}}
	h, err := newServer(e.store, runner, "uv", authSetup{Ops: e.ops, Key: []byte(strings.Repeat("k", 32)), LoginRate: rate}, "light")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h) // listens on 127.0.0.1, so the Host check passes
	t.Cleanup(srv.Close)
	e.base = srv.URL
	return e
}

var noFollow = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Timeout: 20 * time.Second}

func (e *authEnv) do(method, path, cookie string, form url.Values, hdr map[string]string) *http.Response {
	e.t.Helper()
	var body *strings.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	} else {
		body = strings.NewReader("")
	}
	req, err := http.NewRequest(method, e.base+path, body)
	if err != nil {
		e.t.Fatal(err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: sessionName, Value: cookie})
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := noFollow.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	return resp
}

func readBody(r *http.Response) string {
	defer r.Body.Close()
	var sb strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := r.Body.Read(buf)
		sb.Write(buf[:n])
		if err != nil {
			return sb.String()
		}
	}
}

// login signs in through the real form and returns the session cookie ("" on a refusal).
func (e *authEnv) login(name, password string) (string, int) {
	e.t.Helper()
	resp := e.do("POST", adminBase+"/login", "", url.Values{"email": {name}, "password": {password}}, nil)
	defer resp.Body.Close()
	for _, c := range resp.Cookies() {
		if c.Name == sessionName && c.Value != "" {
			return c.Value, resp.StatusCode
		}
	}
	return "", resp.StatusCode
}

var csrfRE = regexp.MustCompile(`name="_csrf" value="([^"]+)"`)

// token reads the CSRF token the way a browser does: from a form on the page.
func (e *authEnv) token(cookie, company string) string {
	e.t.Helper()
	resp := e.do("GET", adminBase+"/tenant/"+company+"/interview/", cookie, nil, nil)
	body := readBody(resp)
	m := csrfRE.FindStringSubmatch(body)
	if resp.StatusCode != 200 || m == nil {
		e.t.Fatalf("no CSRF token on the %s interview page (status %d)", company, resp.StatusCode)
	}
	return m[1]
}

func (e *authEnv) signedIn(name string) (cookie, csrf string) {
	e.t.Helper()
	c, code := e.login(name, testPassword)
	if c == "" {
		e.t.Fatalf("sign-in as %q refused (%d)", name, code)
	}
	return c, e.token(c, "xco")
}

func TestActionWithoutSession(t *testing.T) {
	e := newAuthEnv(t, auth.RateRule{Limit: 100, Window: time.Minute})
	form := url.Values{"run": {"run-1"}, "act": {"act-01"}, "by": {"Someone"}}
	if r := e.do("POST", adminBase+"/do/approve", "", form, nil); r.StatusCode != http.StatusSeeOther || !strings.HasSuffix(r.Header.Get("Location"), "/login") {
		t.Errorf("no session, plain POST: status %d location %q, want a redirect to the login page", r.StatusCode, r.Header.Get("Location"))
	}
	if r := e.do("POST", adminBase+"/do/approve", "", form, map[string]string{"HX-Request": "true"}); r.StatusCode != http.StatusUnauthorized {
		t.Errorf("no session, htmx POST: status %d, want 401", r.StatusCode)
	}
	if r := e.do("POST", adminBase+"/do/approve", "forged-cookie-value", form, nil); r.StatusCode != http.StatusSeeOther {
		t.Errorf("forged session cookie: status %d, want a redirect to the login page", r.StatusCode)
	}
	if r := e.do("GET", adminBase+"/", "", nil, nil); r.StatusCode != http.StatusSeeOther {
		t.Errorf("the company list without a session: status %d, want a redirect", r.StatusCode)
	}
	if n := len(e.execCalls()); n != 0 {
		t.Errorf("the CLI ran %d times for unauthenticated requests", n)
	}
}

func TestViewerReadsButCannotAct(t *testing.T) {
	e := newAuthEnv(t, auth.RateRule{Limit: 100, Window: time.Minute})
	cookie, csrf := e.signedIn("Vic Viewer")
	resp := e.do("GET", adminBase+"/tenant/xco/fixes/", cookie, nil, nil)
	body := readBody(resp)
	if resp.StatusCode != 200 || !strings.Contains(body, "Vic Viewer") {
		t.Fatalf("viewer cannot read the fixes page, or the header lacks their name: %d", resp.StatusCode)
	}
	// A valid CSRF token, so a 403 can only be the role gate.
	for _, path := range []string{"do/approve", "do/reject", "do/apply", "do/answer", "do/redraft", "do/run"} {
		form := url.Values{"_csrf": {csrf}, "run": {"run-1"}, "act": {"act-01"}, "q": {"q-01"}, "answer": {"x"}}
		if r := e.do("POST", adminBase+"/"+path, cookie, form, nil); r.StatusCode != http.StatusForbidden {
			t.Errorf("viewer POST %s: status %d, want 403", path, r.StatusCode)
		}
	}
	if n := len(e.execCalls()); n != 0 {
		t.Errorf("the CLI ran %d times for a viewer", n)
	}
	if run, _ := e.store.Run("run-1"); len(run.Answers) != 0 {
		t.Errorf("a viewer's answer was saved: %+v", run.Answers)
	}
}

// The identity written on an action is the signed-in operator's, whatever the form says.
func TestApproverIdentityComesFromTheSession(t *testing.T) {
	e := newAuthEnv(t, auth.RateRule{Limit: 100, Window: time.Minute})
	cookie, csrf := e.signedIn("Ada Approver")

	forged := url.Values{"_csrf": {csrf}, "run": {"run-1"}, "act": {"act-01"}, "by": {"Someone"}, "reviewer": {"Someone"}}
	if r := e.do("POST", adminBase+"/do/approve", cookie, forged, nil); r.StatusCode >= 400 {
		t.Fatalf("approver POST refused: %d", r.StatusCode)
	}
	calls := e.execCalls()
	if len(calls) != 1 {
		t.Fatalf("approve ran the CLI %d times, want 1: %v", len(calls), calls)
	}
	argv := strings.Join(calls[0], "\x00")
	if !strings.Contains(argv, "--by\x00Ada Approver") || strings.Contains(argv, "Someone") {
		t.Errorf("approval attributed wrongly: %q", calls[0])
	}

	answer := url.Values{"_csrf": {csrf}, "run": {"run-1"}, "q": {"q-01"}, "answer": {"15%"}, "by": {"Someone"}}
	if r := e.do("POST", adminBase+"/do/answer", cookie, answer, nil); r.StatusCode >= 400 {
		t.Fatalf("answer POST refused: %d", r.StatusCode)
	}
	run, err := e.store.Run("run-1")
	if err != nil || len(run.Answers) != 1 || run.Answers[0].By != "Ada Approver" {
		t.Fatalf("answer recorded under the wrong name: %+v (%v)", run.Answers, err)
	}
	var human *Event
	for i := range run.Trace {
		if run.Trace[i].Stage == "human" {
			human = &run.Trace[i]
		}
	}
	if human == nil || human.By != "Ada Approver" {
		t.Errorf("trace event for the answer: %+v", human)
	}
}

func TestOperatorSeesOnlyTheirCompanies(t *testing.T) {
	e := newAuthEnv(t, auth.RateRule{Limit: 100, Window: time.Minute})
	cookie, _ := e.login("Rae Restricted", testPassword)
	if cookie == "" {
		t.Fatal("sign-in refused")
	}
	if r := e.do("GET", adminBase+"/tenant/xco/fixes/", cookie, nil, nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("another company's page: status %d, want 403", r.StatusCode)
	}
	own := e.do("GET", adminBase+"/tenant/yco/fixes/", cookie, nil, nil)
	if body := readBody(own); own.StatusCode != 200 || strings.Contains(body, "Xco") {
		t.Errorf("own company's page: status %d, or it names the other company", own.StatusCode)
	}
	list := readBody(e.do("GET", adminBase+"/", cookie, nil, nil))
	if !strings.Contains(list, "Yco") || strings.Contains(list, "Xco") {
		t.Errorf("the company list is not filtered to the operator's companies")
	}
	// Fragments and actions are addressed by run id, not by company path.
	if r := e.do("GET", adminBase+"/frag/draft/?run=run-1&act=act-01", cookie, nil, nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("another company's draft fragment: status %d, want 403", r.StatusCode)
	}
	csrf := e.token(cookie, "yco")
	form := url.Values{"_csrf": {csrf}, "run": {"run-1"}, "act": {"act-01"}}
	if r := e.do("POST", adminBase+"/do/approve", cookie, form, nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("approve on another company's run: status %d, want 403", r.StatusCode)
	}
	twoRuns := url.Values{"_csrf": {csrf}, "run": {"run-2", "run-1"}, "act": {"act-01"}}
	if r := e.do("POST", adminBase+"/do/approve", cookie, twoRuns, nil); r.StatusCode != http.StatusForbidden {
		t.Errorf("a second run value slipped through: status %d, want 403", r.StatusCode)
	}
	// The handlers read the run with r.FormValue, which also parses multipart bodies.
	var mp bytes.Buffer
	w := multipart.NewWriter(&mp)
	for k, v := range map[string]string{"_csrf": csrf, "run": "run-1", "act": "act-01"} {
		_ = w.WriteField(k, v)
	}
	_ = w.Close()
	req, _ := http.NewRequest("POST", e.base+adminBase+"/do/approve", &mp)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.AddCookie(&http.Cookie{Name: sessionName, Value: cookie})
	if r, err := noFollow.Do(req); err != nil || r.StatusCode != http.StatusForbidden {
		t.Errorf("multipart POST for another company's run: %v, want 403", r)
	}
	if n := len(e.execCalls()); n != 0 {
		t.Errorf("the CLI ran %d times for an out-of-scope run", n)
	}
	own2 := url.Values{"_csrf": {csrf}, "run": {"run-2"}, "act": {"act-01"}}
	if r := e.do("POST", adminBase+"/do/approve", cookie, own2, nil); r.StatusCode >= 400 {
		t.Errorf("approve on their own company's run: status %d", r.StatusCode)
	}
}

// Operators are data: disabling one in the file ends their session on the next request, no restart.
func TestDisabledOperatorLosesTheSession(t *testing.T) {
	e := newAuthEnv(t, auth.RateRule{Limit: 100, Window: time.Minute})
	cookie, _ := e.signedIn("Ada Approver")
	b, _ := os.ReadFile(e.ops.Path)
	var d operatorsDoc
	_ = json.Unmarshal(b, &d)
	d.Operators[0].Disabled = true
	b, _ = json.Marshal(d)
	_ = os.WriteFile(e.ops.Path, b, 0o600)
	if r := e.do("GET", adminBase+"/tenant/xco/fixes/", cookie, nil, nil); r.StatusCode != http.StatusSeeOther {
		t.Errorf("disabled operator, existing session: status %d, want a redirect to login", r.StatusCode)
	}
	if c, _ := e.login("Ada Approver", testPassword); c != "" {
		t.Error("a disabled operator signed in")
	}
}

func TestWrongPasswordAndThrottle(t *testing.T) {
	e := newAuthEnv(t, auth.RateRule{Limit: 3, Window: time.Minute})
	for i := 0; i < 3; i++ {
		if c, code := e.login("Ada Approver", "wrong password here"); c != "" || code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: cookie %q status %d, want 401 and no session", i+1, c, code)
		}
	}
	if c, code := e.login("Ada Approver", testPassword); c != "" || code != http.StatusTooManyRequests {
		t.Errorf("past the limit even the right password is refused: cookie %q status %d, want 429", c, code)
	}
}

func TestLoginFindsNameWhateverTheCase(t *testing.T) {
	e := newAuthEnv(t, auth.RateRule{Limit: 100, Window: time.Minute})
	if c, _ := e.login("  ada   APPROVER ", testPassword); c == "" {
		t.Error("sign-in by name should ignore case and spacing")
	}
}

// Every state-changing route must be mounted through server.mountAction, which makes it approver-only.
func TestNoActionBypassesTheRoleGate(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	re := regexp.MustCompile(`\.MountAction\(`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || strings.HasSuffix(f, "_templ.go") || f == "auth.go" {
			continue
		}
		b, _ := os.ReadFile(f)
		if re.Match(b) {
			t.Errorf("%s mounts an action with MountAction directly; use s.mountAction so it is approver-only", f)
		}
	}
}

func TestAddOperatorWritesOnlyAHash(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "operators.json")
	run := func(extra []string, pw string) (string, error) {
		pr, pwr, _ := os.Pipe()
		_, _ = pwr.WriteString(pw + "\n")
		_ = pwr.Close()
		var out strings.Builder
		err := addOperator(append([]string{"--operators", path, "--password-stdin"}, extra...), pr, &out)
		return out.String(), err
	}
	out, err := run([]string{"--name", "Anatoly Koptev", "--role", "approver"}, "a long enough secret")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b)+out, "a long enough secret") || strings.Contains(out, "$2") {
		t.Error("the password or the hash was printed or stored in the clear")
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("operators file mode %v, want 0600", fi.Mode().Perm())
	}
	op, err := (&Operators{Path: path}).ByName("Anatoly Koptev")
	if err != nil || op.Role != roleApprover || !auth.VerifyPassword("a long enough secret", op.PasswordHash) || !op.Allows("anything") {
		t.Errorf("stored operator: %+v err %v", op, err)
	}
	if _, err := run([]string{"--name", "anatoly koptev", "--role", "viewer"}, "another long secret"); err == nil {
		t.Error("a second operator with the same name was accepted")
	}
	if _, err := run([]string{"--name", "Short Pw", "--role", "viewer"}, "short"); err == nil {
		t.Error("a short password was accepted")
	}
	if _, err := run([]string{"--name", "Bad Role", "--role", "owner"}, "a long enough secret"); err == nil {
		t.Error("the owner super-role must not be assignable here")
	}
	if _, err := run([]string{"--name", "Anatoly Koptev", "--role", "approver", "--reset"}, "a different secret!"); err != nil {
		t.Errorf("--reset: %v", err)
	}
	if op, _ = (&Operators{Path: path}).ByName("Anatoly Koptev"); !auth.VerifyPassword("a different secret!", op.PasswordHash) {
		t.Error("--reset did not set the new password")
	}
}

// A script (the controller, with a generated secret) creates an operator with
// --login and --password-stdin; the secret must not appear in anything printed,
// on success or on any refusal, and the new login must work on the real login page.
func TestAddOperatorScriptedLoginNeverEchoesThePassword(t *testing.T) {
	e := newAuthEnv(t, auth.RateRule{Limit: 100, Window: time.Minute})
	const secret = "Zq7-generated-secret-not-for-output"
	feed := func(args []string, pw string, stdinFlag bool) (string, error) {
		pr, pwr, _ := os.Pipe()
		_, _ = pwr.WriteString(pw + "\n")
		_ = pwr.Close()
		var out strings.Builder
		a := append([]string{"--operators", e.ops.Path}, args...)
		if stdinFlag {
			a = append(a, "--password-stdin")
		}
		err := addOperator(a, pr, &out)
		all := out.String()
		if err != nil {
			all += err.Error()
		}
		return all, err
	}
	say, err := feed([]string{"--name", "Anatoly Koptev", "--login", "anatoly", "--role", "approver"}, secret, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(say, `signs in as "anatoly"`) {
		t.Errorf("the command should say what to type on the login page: %q", say)
	}
	for name, args := range map[string][]string{
		"short password":      {"--name", "A B", "--role", "viewer"},
		"bad role":            {"--name", "A B", "--role", "owner"},
		"duplicate name":      {"--name", "anatoly koptev", "--role", "viewer"},
		"duplicate login":     {"--name", "Other Person", "--login", "ANATOLY", "--role", "viewer"},
		"bad login":           {"--name", "Other Person", "--login", "a b", "--role", "viewer"},
		"missing name":        {"--role", "viewer"},
		"unknown flag":        {"--role", "viewer", "--password", secret},
		"no --password-stdin": nil,
	} {
		pw := secret
		if name == "short password" {
			pw = "short"
		}
		out, err := feed(args, pw, name != "no --password-stdin")
		if name == "no --password-stdin" {
			out, err = feed([]string{"--name", "Third Person", "--role", "viewer"}, secret, false)
		}
		if err == nil {
			t.Errorf("%s: accepted", name)
		}
		if strings.Contains(out, secret) {
			t.Errorf("%s: the password was printed: %q", name, out)
		}
	}
	if b, _ := os.ReadFile(e.ops.Path); strings.Contains(string(b), secret) {
		t.Error("the password is in the operators file")
	}
	if c, code := e.login("anatoly", secret); c == "" {
		t.Errorf("the new operator cannot sign in with their login (%d)", code)
	}
	if c, _ := e.login("Anatoly Koptev", secret); c != "" {
		t.Error("an operator with a login must sign in with it, not with the name")
	}
}

// Mutation: set Secure: false in authSetup.build (auth.go) -> RED. The panel is
// public over HTTPS, so the session cookie must never travel over plain http.
func TestSessionCookieIsSecureAndHTTPOnly(t *testing.T) {
	e := newAuthEnv(t, auth.RateRule{Limit: 100, Window: time.Minute})
	resp := e.do("POST", adminBase+"/login", "", url.Values{"email": {"Vic Viewer"}, "password": {testPassword}}, nil)
	defer resp.Body.Close()
	for _, c := range resp.Cookies() {
		if c.Name == sessionName && c.Value != "" {
			if !c.Secure || !c.HttpOnly {
				t.Fatalf("session cookie Secure=%v HttpOnly=%v, want both", c.Secure, c.HttpOnly)
			}
			return
		}
	}
	t.Fatalf("sign-in set no session cookie (%d)", resp.StatusCode)
}

// Mutation: return hostGuard(...) without securityHeaders in newServer (main.go) -> RED. The
// sign-in page is go-panel's and sets no security header of its own.
func TestSignInPageCarriesSecurityHeaders(t *testing.T) {
	e := newAuthEnv(t, auth.RateRule{Limit: 100, Window: time.Minute})
	resp := e.do("GET", adminBase+"/login", "", nil, nil)
	resp.Body.Close()
	for k, want := range map[string]string{
		"Strict-Transport-Security": "max-age=",
		"X-Frame-Options":           "DENY",
		"X-Content-Type-Options":    "nosniff",
		"Content-Security-Policy":   "frame-ancestors 'none'",
	} {
		if got := resp.Header.Get(k); !strings.Contains(got, want) {
			t.Errorf("sign-in page %s = %q, want it to contain %q", k, got, want)
		}
	}
}
