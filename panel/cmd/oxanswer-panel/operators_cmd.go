package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/anatolykoptev/go-panel/auth"
	"golang.org/x/term"
)

// addOperator is `oxanswer-panel add-operator`: it hashes a password the
// person types (no echo) with go-panel's bcrypt and writes the operator into
// the operators file. The password is read from the terminal, or with
// --password-stdin one line from stdin; never from an argument, never printed
// (not on success, not in an error), and the file holds only the hash.
func addOperator(args []string, stdin *os.File, out io.Writer) error {
	fs := flag.NewFlagSet("add-operator", flag.ContinueOnError)
	fs.SetOutput(out)
	name := fs.String("name", "", "operator's full name; it is written on every approval they make")
	login := fs.String("login", "", "what they type to sign in (default: the name)")
	pwStdin := fs.Bool("password-stdin", false, "read the password as one line from stdin instead of prompting (for a script; never pass it as an argument)")
	role := fs.String("role", "", "approver (may press Approve, Reject, Apply, answer) or viewer (read only)")
	companies := fs.String("companies", allCompanies, `comma-separated company slugs this operator may open, or "*" for all`)
	reset := fs.Bool("reset", false, "the operator exists: set a new password")
	opsF := fs.String("operators", envOr("OXANSWER_OPERATORS", ""), "operators file (default <runs>/../operators.json)")
	runsF := fs.String("runs", os.Getenv("OXANSWER_RUNS"), "runs directory, to locate the operators file (default <repo>/runs)")
	repoF := fs.String("repo", envOr("OXANSWER_REPO", ""), "OxAnswer repo root (default: parent of the current directory)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	clean, err := CleanName(*name)
	if err != nil {
		return errors.New("--name is required, e.g. --name \"Anatoly Koptev\"")
	}
	if !validRole(*role) {
		return fmt.Errorf("--role must be %q or %q", roleApprover, roleViewer)
	}
	cos := splitList(*companies)
	if len(cos) == 0 {
		return errors.New(`--companies needs at least one slug, or "*"`)
	}
	if *login != "" && !loginRE.MatchString(*login) {
		return errors.New("--login may use letters, digits and . _ - @ only (2 to 64 characters)")
	}
	path := operatorsPathFor(*opsF, resolveRuns(*runsF, *repoF))
	pw, err := readPassword(stdin, out, *pwStdin)
	if err != nil {
		return err
	}
	if len(pw) < minPasswordLn {
		return fmt.Errorf("the password must be at least %d characters", minPasswordLn)
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return fmt.Errorf("password rejected (bcrypt takes at most 72 bytes): %w", err)
	}
	op := Operator{Name: clean, Login: *login, PasswordHash: hash, Role: *role, Companies: cos, AddedAt: time.Now().UTC().Format(time.RFC3339)}
	if err := (&Operators{Path: path}).Save(op, *reset); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "operator %q saved as %s in %s; signs in as %q; takes effect without a restart\n", clean, *role, path, op.LoginID())
	return nil
}

var loginRE = regexp.MustCompile(`^[A-Za-z0-9._@-]{2,64}$`)

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// resolveRuns is the runs directory the server would use: the flag, else <repo>/runs.
func resolveRuns(runs, repo string) string {
	if runs == "" {
		if repo == "" {
			wd, _ := os.Getwd()
			repo = filepath.Dir(wd) // run from panel/
		}
		runs = filepath.Join(repo, "runs")
	}
	abs, _ := filepath.Abs(runs)
	return abs
}

// readPassword prompts twice on a terminal (no echo), or with fromStdin takes
// one line from stdin. Without the flag a non-terminal stdin is refused, so a
// script cannot feed a password by accident.
func readPassword(in *os.File, out io.Writer, fromStdin bool) (string, error) {
	fd := int(in.Fd())
	if fromStdin {
		line, err := bufio.NewReader(in).ReadString('\n')
		if err != nil && line == "" {
			return "", errors.New("no password on stdin")
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	if !term.IsTerminal(fd) {
		return "", errors.New("stdin is not a terminal; pass --password-stdin to read the password from it")
	}
	_, _ = fmt.Fprint(out, "Password: ")
	a, err := term.ReadPassword(fd)
	_, _ = fmt.Fprintln(out)
	if err != nil {
		return "", err
	}
	_, _ = fmt.Fprint(out, "Repeat it: ")
	b, err := term.ReadPassword(fd)
	_, _ = fmt.Fprintln(out)
	if err != nil {
		return "", err
	}
	if string(a) != string(b) {
		return "", errors.New("the two passwords differ; nothing saved")
	}
	return string(a), nil
}
