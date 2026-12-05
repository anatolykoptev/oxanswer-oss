package main

// Operator sign-in. The login, the signed session cookie, the throttle, the
// role gate and CSRF are go-panel's (auth.BcryptTOTPAuth); this file only
// supplies the account store, which is the operators data file, and the one
// place the rest of the panel reads "who is acting" (approverFrom).
//
// Operators are data: <runs>/../operators.json, created and extended by
// `oxanswer-panel add-operator`, never committed. It is re-read on every
// lookup, so a new operator can sign in, and a "disabled": true one is cut off,
// without a restart.
//
// Second factor: go-panel's TOTP is not a config flag. It needs the store to
// implement auth.TOTPStore (encrypted secret, replay guard, recovery codes), a
// separate encryption key and the enrollment pages. This store does not, so
// sign-in is password only (bcrypt, throttled per client address).

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/anatolykoptev/go-panel/auth"
	"github.com/anatolykoptev/go-panel/resource"
	"github.com/anatolykoptev/go-panel/shell"
	"github.com/anatolykoptev/go-panel/tenant"
)

const (
	roleApprover = "approver" // reads everything, and may press Approve, Reject, Apply, answer, publish
	roleViewer   = "viewer"   // reads everything
	allCompanies = "*"

	operatorsFile = "operators.json"
	minPasswordLn = 10
	hmacKeyBytes  = 32
)

// Operator is one person who may sign in. Name is the identity: it is the
// session's user id and the name written on every approval.
type Operator struct {
	Name         string   `json:"name"`
	Login        string   `json:"login,omitempty"` // what they type to sign in; the name when empty
	PasswordHash string   `json:"password_hash"`
	Role         string   `json:"role"`
	Companies    []string `json:"companies"` // company slugs, or "*" for all; empty = none
	Disabled     bool     `json:"disabled,omitempty"`
	AddedAt      string   `json:"added_at,omitempty"`
}

type operatorsDoc struct {
	Operators []Operator `json:"operators"`
}

// LoginID is what the operator types in the sign-in field.
func (o Operator) LoginID() string {
	if o.Login != "" {
		return o.Login
	}
	return o.Name
}

// Allows reports whether the operator may open the company with this slug.
func (o Operator) Allows(slug string) bool {
	for _, c := range o.Companies {
		if c == allCompanies || c == slug {
			return true
		}
	}
	return false
}

// Operators is the file-backed account store. It implements auth.AccountStore.
type Operators struct{ Path string }

var _ auth.AccountStore = (*Operators)(nil)

// operatorsPathFor is the one place the data file's location is decided, for
// the server and for add-operator alike: the flag, else <runs>/../operators.json.
func operatorsPathFor(override, runs string) string {
	if override != "" {
		p, _ := filepath.Abs(override)
		return p
	}
	return filepath.Join(filepath.Dir(runs), operatorsFile)
}

func keyPathFor(operatorsPath string) string {
	return strings.TrimSuffix(operatorsPath, ".json") + ".key"
}

// normName folds case and spacing so "anatoly  KOPTEV" finds "Anatoly Koptev".
func normName(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

func validRole(r string) bool { return r == roleApprover || r == roleViewer }

// load reads the file. A missing file is no operators (nobody can sign in); an
// unreadable one is an error, which go-panel treats as a denial.
func (o *Operators) load() (operatorsDoc, error) {
	var d operatorsDoc
	b, err := os.ReadFile(o.Path)
	if errors.Is(err, os.ErrNotExist) {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	if err := json.Unmarshal(b, &d); err != nil {
		return d, fmt.Errorf("operators file: %w", err)
	}
	kept := d.Operators[:0]
	for _, op := range d.Operators {
		if !validRole(op.Role) || op.Name == "" || op.PasswordHash == "" {
			slog.Warn("operators file: entry skipped (bad role, name or hash)", "name", op.Name)
			continue
		}
		kept = append(kept, op)
	}
	d.Operators = kept
	return d, nil
}

// Count is the number of usable operators (for the startup notice).
func (o *Operators) Count() int {
	d, _ := o.load()
	n := 0
	for _, op := range d.Operators {
		if !op.Disabled {
			n++
		}
	}
	return n
}

// ByName finds an enabled operator by exact name (the session's user id).
func (o *Operators) ByName(name string) (Operator, error) {
	d, err := o.load()
	if err != nil {
		return Operator{}, err
	}
	for _, op := range d.Operators {
		if op.Name == name && !op.Disabled {
			return op, nil
		}
	}
	return Operator{}, auth.ErrAccountNotFound
}

func (o *Operators) account(op Operator, withHash bool) *auth.Account {
	a := &auth.Account{ID: op.Name, Email: op.Name, Name: op.Name, Role: op.Role, Active: !op.Disabled}
	if withHash {
		a.PasswordHash = op.PasswordHash
	}
	return a
}

// GetByEmail is the login lookup. The sign-in field is the operator's name;
// go-panel passes it lower-cased and trimmed.
func (o *Operators) GetByEmail(_ context.Context, login string) (*auth.Account, error) {
	d, err := o.load()
	if err != nil {
		return nil, err
	}
	want := normName(login)
	for _, op := range d.Operators {
		if !op.Disabled && normName(op.LoginID()) == want {
			return o.account(op, true), nil
		}
	}
	return nil, auth.ErrAccountNotFound
}

// GetByID re-checks a live session: a disabled or removed operator, or one whose
// role changed, loses access on the next request.
func (o *Operators) GetByID(_ context.Context, id string) (*auth.Account, error) {
	d, err := o.load()
	if err != nil {
		return nil, err
	}
	for _, op := range d.Operators {
		if op.Name == id {
			return o.account(op, false), nil
		}
	}
	return nil, auth.ErrAccountNotFound
}

func (*Operators) UpdateLastLogin(context.Context, string) error { return nil }

var errOperatorsCLI = errors.New("operators are managed with `oxanswer-panel add-operator`")

func (*Operators) UpdatePasswordHash(context.Context, string, string) error { return errOperatorsCLI }
func (*Operators) CreateAccount(context.Context, string, string, string, string) (string, bool, error) {
	return "", false, errOperatorsCLI
}

// Save adds an operator (or, with reset, replaces the password hash of an
// existing one) and rewrites the file atomically, owner-readable only.
func (o *Operators) Save(op Operator, reset bool) error {
	d, err := o.load()
	if err != nil {
		return err
	}
	found := false
	for i, e := range d.Operators {
		switch {
		case normName(e.Name) == normName(op.Name):
			if !reset {
				return fmt.Errorf("operator %q already exists; pass --reset to set a new password", e.Name)
			}
			d.Operators[i].PasswordHash, found = op.PasswordHash, true
		case normName(e.LoginID()) == normName(op.LoginID()):
			return fmt.Errorf("the login %q is already taken by another operator", op.LoginID())
		}
	}
	if !found {
		d.Operators = append(d.Operators, op)
	}
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(o.Path)
	tmp, err := os.CreateTemp(dir, ".operators-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), o.Path)
}

// loadOrCreateKey is the session signing key: 32 random bytes in a 0600 file
// next to the operators file, created on first start so sessions survive a
// restart. Rotating it (delete the file) signs everyone out.
func loadOrCreateKey(path string) ([]byte, error) {
	if b, err := os.ReadFile(path); err == nil {
		k, err := hex.DecodeString(strings.TrimSpace(string(b)))
		if err != nil || len(k) < hmacKeyBytes {
			return nil, fmt.Errorf("session key file %s is damaged; delete it to issue a new key", filepath.Base(path))
		}
		return k, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	k := make([]byte, hmacKeyBytes)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, []byte(hex.EncodeToString(k)+"\n"), 0o600); err != nil {
		return nil, err
	}
	return k, nil
}

// authSetup is everything newServer needs to put go-panel's sign-in in front of the panel.
type authSetup struct {
	Ops       *Operators
	Key       []byte
	LoginRate auth.RateRule // per client address; zero = the default
	Skin      string        // visual skin for the sign-in page and the panel ("" = graphite, shell.SkinOxfoundry)
}

var defaultLoginRate = auth.RateRule{Limit: 8, Window: 5 * time.Minute}

func (a authSetup) build(theme string) *auth.BcryptTOTPAuth {
	rate := a.LoginRate
	if rate.Limit <= 0 || rate.Window <= 0 {
		rate = defaultLoginRate
	}
	return auth.NewBcryptTOTPAuth(auth.BcryptConfig{
		Store: a.Ops, HMACKey: a.Key, BasePath: adminBase, CookieName: sessionName,
		SessionTTL: 12 * time.Hour,
		// Secure: the public panel is served over HTTPS (Caddy terminates TLS), and
		// browsers still store a Secure cookie on http://127.0.0.1 and localhost.
		Secure:      true,
		RateLimiter: auth.NewMemoryLimiter(), LoginRate: rate,
		LoginTempl: loginPage(theme, a.Skin),
	})
}

// loginPage is go-panel's login page with a plain-text identifier: operators sign
// in by name, and the stock page's e-mail field would refuse "Anatoly Koptev".
// go-panel calls it without a request, so it renders from a fresh context.
func loginPage(theme, skin string) func(string) http.Handler {
	return func(errMsg string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			ident := shell.LoginIdentifier{Label: "Login", Name: "email", Type: "text", Autocomplete: "username"}
			ctx := shell.ContextWithChrome(context.Background(), shell.ChromeState{Theme: theme, Skin: skin, Brand: oxBrand()})
			_ = shell.LoginPage(adminBase, ident, errMsg, nil).Render(ctx, w)
		})
	}
}

// approverFrom is who is acting: the name in the signed-in session, never a form
// field. go-panel puts the session on the request context for every route it
// guards (pages and actions alike), so a handler mounted on the panel always has
// one; "" means there is none and the caller must refuse.
func approverFrom(r *http.Request) string {
	if s, ok := auth.SessionFrom(r.Context()); ok {
		return s.UserID
	}
	return ""
}

// roleFrom is the signed-in operator's role ("" when there is no session).
func roleFrom(r *http.Request) string {
	if s, ok := auth.SessionFrom(r.Context()); ok {
		return s.Role
	}
	return ""
}

// operatorAuthz admits the company list (the global tenant) to any signed-in
// operator and a company page only to an operator whose list names that company.
type operatorAuthz struct{ ops *Operators }

var _ tenant.Authorizer = operatorAuthz{}

func (a operatorAuthz) Authorized(ctx context.Context, t tenant.Tenant) (bool, error) {
	s, ok := auth.SessionFrom(ctx)
	if !ok {
		return false, nil
	}
	if tenant.IsGlobal(t) {
		return true, nil
	}
	op, err := a.ops.ByName(s.UserID)
	if err != nil {
		return false, err
	}
	return op.Allows(t.CitySlug), nil
}

// operatorOf is the signed-in operator, or false.
func (s *server) operatorOf(r *http.Request) (Operator, bool) {
	name := approverFrom(r)
	if name == "" {
		return Operator{}, false
	}
	op, err := s.ops.ByName(name)
	return op, err == nil
}

// companiesFor is the companies the signed-in operator may open (none without a session).
func (s *server) companiesFor(r *http.Request) []Company {
	op, ok := s.operatorOf(r)
	if !ok {
		return nil
	}
	var out []Company
	for _, c := range s.store.Companies(primaryRoot) {
		if op.Allows(slugOf(c.Name)) {
			out = append(out, c)
		}
	}
	return out
}

// runAllowed: the run's company is on the operator's list. A run that is not on
// disk is allowed here (the handler answers it with "unknown run").
func runAllowed(op Operator, store Store, runID string) bool {
	run, err := store.Run(runID)
	if err != nil {
		return true
	}
	return op.Allows(slugOf(run.Brief.Business.Name))
}

const maxFormBytes = 1 << 20 // the same cap go-panel puts on an action body

// runScope closes what the tenant authorizer cannot: actions and fragments are
// addressed by a run id (/admin/do/approve, /admin/frag/draft?run=...), not by a
// /tenant/<company>/ path, so they resolve to the global tenant. Any request
// naming a run of a company the signed-in operator may not open is a 403. It
// reads the run through r.FormValue, the same call the handlers use, so it sees
// what they see; every value of the parameter is checked.
func (s *server) runScope(authn *auth.BcryptTOTPAuth, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if sess, ok := authn.SessionFromRequest(r); ok {
			if op, err := s.ops.ByName(sess.UserID); err == nil {
				r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
				_ = r.FormValue("run")
				for _, id := range r.Form["run"] {
					if !runAllowed(op, s.store, id) {
						http.Error(w, "Forbidden", http.StatusForbidden)
						return
					}
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// mountAction mounts a state-changing POST. Every action goes through here so
// that every one is approver-only: go-panel answers a viewer 403, and a request
// without a session never reaches the handler.
func (s *server) mountAction(path string, h http.HandlerFunc) {
	s.p.MountAction(resource.ActionSpec{Path: path, Handler: h, RequiredRole: roleApprover})
}
