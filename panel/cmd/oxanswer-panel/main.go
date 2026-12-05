// Command oxanswer-panel is the OxAnswer demo screen on go-panel: one run page
// with the five panels (visibility, why, expert interview, fixes, agent trace).
package main

import (
	"crypto/rand"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/anatolykoptev/go-panel/resource"
	"github.com/anatolykoptev/go-panel/shell"
	"github.com/anatolykoptev/go-panel/tenant"
)

const (
	adminBase    = "/admin"
	sessionName  = "panel_admin" // go-panel's session cookie
	primaryRoot  = "oxdrum.com"
	readTimeout  = 10 * time.Second
	csrfKeyBytes = 32
)

// hostGuard rejects any Host that is not loopback: the screen binds to 127.0.0.1
// only, and a rebound DNS name must not reach it.
func hostGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		switch strings.ToLower(strings.Trim(host, "[]")) {
		case "127.0.0.1", "localhost", "::1":
		default:
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "add-operator" {
		if err := addOperator(os.Args[2:], os.Stdin, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, "add-operator:", err)
			os.Exit(1)
		}
		return
	}
	repo, _ := os.Getwd()
	repo = filepath.Dir(repo) // run from panel/
	addr := flag.String("addr", "127.0.0.1:8792", "listen address (loopback only)")
	repoF := flag.String("repo", envOr("OXANSWER_REPO", repo), "OxAnswer repo root (cwd of the CLI calls)")
	runsF := flag.String("runs", os.Getenv("OXANSWER_RUNS"), "runs directory (default <repo>/runs)")
	theme := flag.String("theme", shell.ThemeLight, "default theme: light or dark")
	opsF := flag.String("operators", envOr("OXANSWER_OPERATORS", ""), "operators file (default <runs>/../operators.json)")
	showFix := flag.Bool("show-fixtures", false, "include fixture-* runs in the history")
	skinF := flag.String("skin", os.Getenv("OXANSWER_SKIN"), "visual skin: empty = today's look, \"oxfoundry\" = the redesign (preview; becomes the default after sign-off)")
	flag.Parse()
	if *skinF != "" && *skinF != shell.SkinOxfoundry {
		slog.Error("unknown skin", "skin", *skinF, "allowed", shell.SkinOxfoundry)
		os.Exit(1)
	}
	runs := resolveRuns(*runsF, *repoF)
	opsPath := operatorsPathFor(*opsF, runs)
	key, err := loadOrCreateKey(keyPathFor(opsPath))
	if err != nil {
		slog.Error("session key", "err", err)
		os.Exit(1)
	}
	ops := &Operators{Path: opsPath}
	if ops.Count() == 0 {
		slog.Warn("no operators: nobody can sign in. Create one with: oxanswer-panel add-operator --name \"Your Name\" --role approver", "operators", opsPath)
	}
	uv, err := exec.LookPath("uv")
	if err != nil {
		slog.Error("uv not found in PATH; approve/apply/re-draft need it")
		os.Exit(1)
	}
	h, err := newServer(Store{Root: runs, ShowFixtures: *showFix}, Runner{Repo: *repoF, RunsDir: runs}, uv, authSetup{Ops: ops, Key: key, Skin: *skinF}, *theme)
	if err != nil {
		slog.Error("setup failed", "err", err)
		os.Exit(1)
	}
	host, _, _ := net.SplitHostPort(*addr)
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		slog.Error("refusing a non-loopback address", "addr", *addr)
		os.Exit(1)
	}
	slog.Info("OxAnswer panel", "url", "http://"+*addr+adminBase+"/", "runs", runs)
	srv := &http.Server{Addr: *addr, Handler: h, ReadHeaderTimeout: readTimeout}
	if err := srv.ListenAndServe(); err != nil {
		slog.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func newServer(store Store, runner Runner, uv string, as authSetup, theme string) (http.Handler, error) {
	key := make([]byte, csrfKeyBytes)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	authn := as.build(theme)
	p := resource.New(resource.Config{
		Title: "OxAnswer", BasePath: adminBase, Auth: authn, CSRFKey: key, DefaultTheme: theme,
		Skin: as.Skin, Brand: oxBrand(),
		Resolver: tenant.PathResolver{Segment: 2}, TenantAuthorizer: operatorAuthz{ops: as.Ops},
	})
	s := &server{p: p, store: store, act: NewActions(store, runner, uv), ops: as.Ops}
	s.mount()
	mux := http.NewServeMux()
	mux.Handle(adminBase+"/", p.Handler())
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, adminBase+"/", http.StatusFound)
	})
	return securityHeaders(hostGuard(s.runScope(authn, mux))), nil
}

// securityHeaders gives every response, the sign-in page included, the baseline headers.
// The panel is public over HTTPS behind Caddy. go-panel sets its own CSP and frame rules on the
// admin pages it renders with the same call; HSTS has no other writer.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		shell.SecurityHeaders(w) // go-panel's own set; its admin renders set the same again
		// The sign-in page carries an inline script, so go-panel's admin CSP would break it here.
		// This one only forbids framing, base and foreign form targets; admin renders replace it.
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		next.ServeHTTP(w, r)
	})
}

// oxBrand is the OxAnswer mark and name for the sidebar header and the sign-in page.
func oxBrand() shell.Brand { return shell.Brand{Mark: brandMark(), Name: "OxAnswer"} }
