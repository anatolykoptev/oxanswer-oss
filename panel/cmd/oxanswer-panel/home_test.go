package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anatolykoptev/go-panel/auth"
)

// The company start page prints each company's own headline count, its per-engine counts
// and the Overview's loop state, and the whole card is one link to that company's Overview.
// Falsification: put the old "named N of M" text line back in companies() -> the card
// assertions go RED.
func TestCompanyStartPageShowsEachCompanysFigures(t *testing.T) {
	e := newAuthEnv(t, auth.RateRule{Limit: 100, Window: time.Minute})
	vis := map[string]string{
		"run-1": `{"overall":{"named":43,"total":120},"per_engine":{"chatgpt":{"named":17,"total":30},"claude":{"named":2,"total":30}}}`,
		"run-2": `{"overall":{"named":0,"total":60},"per_engine":{"gemini":{"named":0,"total":60}}}`,
	}
	for id, v := range vis {
		if err := os.WriteFile(filepath.Join(e.store.Root, id, "visibility.json"), []byte(v), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cookie, _ := e.login("Vic Viewer", testPassword)
	r := e.do("GET", adminBase+"/", cookie, nil, nil)
	body := readBody(r)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("status %d", r.StatusCode)
	}
	cards := strings.Split(body, `<a class="oxa-co `)[1:]
	if len(cards) != 2 {
		t.Fatalf("want 2 company cards, got %d", len(cards))
	}
	for _, want := range []struct{ card, href, num, of, engine string }{
		{cards[0], `href="/admin/tenant/xco/overview/"`, `oxa-co-num">43<`, "of 120 answers name Xco", "17 of 30"},
		{cards[1], `href="/admin/tenant/yco/overview/"`, `oxa-co-num">0<`, "of 60 answers name Yco", "0 of 60"},
	} {
		card := want.card[:strings.Index(want.card, "</a>")]
		for _, s := range []string{want.href, want.num, want.of, want.engine, "Measure", "Re-measure", "(your move)", "kpi-strip"} {
			if !strings.Contains(card, s) {
				t.Errorf("card lacks %q:\n%s", s, card)
			}
		}
	}
}
