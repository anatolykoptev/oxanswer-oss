package main

import (
	"encoding/json"
	"html"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/anatolykoptev/go-panel/auth"
)

const cmpVis = `{"overall":{"named":61,"total":120},"per_engine":{"chatgpt":{"named":25,"total":30},"claude":{"named":2,"total":30}}}`

const cmpDoc = `{"baseline_run":"run-0","overall":{"verdict":"outside_noise_up","baseline":{"named":43,"total":120},"later":{"named":61,"total":120}},
"per_engine":{"chatgpt":{"verdict":"outside_noise_up","baseline":{"named":5,"total":30},"later":{"named":25,"total":30}}}}`

func seedCompare(t *testing.T, e *authEnv, vis, cmp string) {
	t.Helper()
	dir := filepath.Join(e.store.Root, "run-1")
	for name, body := range map[string]string{"visibility.json": vis, "comparison.json": cmp} {
		if body == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func getPage(t *testing.T, e *authEnv, path string) string {
	t.Helper()
	cookie, _ := e.login("Vic Viewer", testPassword)
	r := e.do("GET", path, cookie, nil, nil)
	body := readBody(r)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("%s: status %d", path, r.StatusCode)
	}
	return body
}

// A run with comparison.json: the Overview's Re-measure step says the overall verdict in plain words and
// the Visibility page shows before and after per engine, both from the file.
// Falsification: delete the comparison.json read in Store.Run -> both assertions go RED.
func TestComparisonShowsOnOverviewAndVisibility(t *testing.T) {
	e := newAuthEnv(t, auth.RateRule{Limit: 100, Window: time.Minute})
	seedCompare(t, e, cmpVis, cmpDoc)
	ov := getPage(t, e, adminBase+"/tenant/xco/overview/")
	if stepStatus(ov, "Re-measure") != "43 → 61 of 120, outside the noise" {
		t.Errorf("Overview lacks the Re-measure verdict")
	}
	vis := getPage(t, e, adminBase+"/tenant/xco/visibility/")
	for _, want := range []string{"Since the earlier measurement", "5 of 30 → 25 of 30", "outside the noise"} {
		if !strings.Contains(vis, want) {
			t.Errorf("Visibility lacks %q", want)
		}
	}
}

// No comparison.json: the step stays "not run yet" and the Visibility page has no "Since the earlier measurement" line.
func TestNoComparisonKeepsNotRunYet(t *testing.T) {
	e := newAuthEnv(t, auth.RateRule{Limit: 100, Window: time.Minute})
	seedCompare(t, e, cmpVis, "")
	if ov := getPage(t, e, adminBase+"/tenant/xco/overview/"); stepStatus(ov, "Re-measure") != "Not started" {
		t.Errorf("Re-measure step is not \"Not started\"")
	}
	if vis := getPage(t, e, adminBase+"/tenant/xco/visibility/"); strings.Contains(vis, "Since the earlier measurement") {
		t.Errorf("Visibility shows a before/after line with no comparison")
	}
}

// A comparison that describes another measurement (visibility.json was rebuilt after it was written) is
// not shown: a verdict about numbers the page no longer prints would be wrong.
func TestStaleComparisonIsIgnored(t *testing.T) {
	e := newAuthEnv(t, auth.RateRule{Limit: 100, Window: time.Minute})
	seedCompare(t, e, strings.Replace(cmpVis, `"named":61`, `"named":62`, 1), cmpDoc)
	if ov := getPage(t, e, adminBase+"/tenant/xco/overview/"); stepStatus(ov, "Re-measure") != "Not started" || strings.Contains(ov, "outside the noise") {
		t.Errorf("a stale comparison.json was shown")
	}
}

func TestVerdictWords(t *testing.T) {
	for v, want := range map[string]string{
		"outside_noise_up": "outside the noise", "outside_noise_down": "outside the noise",
		"within_noise": "within the noise", "too_few_runs": "too few answers to tell", "": "too few answers to tell",
	} {
		if got := verdictWords(v); got != want {
			t.Errorf("verdictWords(%q) = %q, want %q", v, got, want)
		}
	}
}

// The panel reads the file the Python CLI writes: tests/fixtures/comparison_sample.json is the sample the
// Python test checks compare() against. Overall 43 -> 61 of 120 is within the noise there; ChatGPT is not.
func TestPanelReadsTheComparisonFilePythonWrites(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "tests", "fixtures", "comparison_sample.json"))
	if err != nil {
		t.Fatal(err)
	}
	var sample map[string]json.RawMessage
	if err := json.Unmarshal(raw, &sample); err != nil {
		t.Fatal(err)
	}
	e := newAuthEnv(t, auth.RateRule{Limit: 100, Window: time.Minute})
	var later struct {
		Overall   json.RawMessage `json:"overall"`
		PerEngine json.RawMessage `json:"per_engine"`
	}
	if err := json.Unmarshal(sample["later"], &later); err != nil {
		t.Fatal(err)
	}
	vis := `{"overall":` + string(later.Overall) + `,"per_engine":` + string(later.PerEngine) + `}`
	seedCompare(t, e, vis, string(sample["comparison"]))
	if ov := getPage(t, e, adminBase+"/tenant/xco/overview/"); stepStatus(ov, "Re-measure") != "43 → 61 of 120, within the noise" {
		t.Errorf("Overview lacks the Re-measure line from the Python-written file")
	}
	v := getPage(t, e, adminBase+"/tenant/xco/visibility/")
	for _, want := range []string{"5 of 30 → 25 of 30", "2 of 30 → 3 of 30"} {
		if !strings.Contains(v, want) {
			t.Errorf("Visibility lacks %q", want)
		}
	}
}

// stepStatus is the status line printed under a step's name in the Overview step line ("" when absent).
func stepStatus(h, label string) string {
	m := regexp.MustCompile(`<b>` + regexp.QuoteMeta(label) + `</b>\s*<span class="st">([^<]*)</span>`).FindStringSubmatch(h)
	if m == nil {
		return ""
	}
	return html.UnescapeString(m[1])
}
