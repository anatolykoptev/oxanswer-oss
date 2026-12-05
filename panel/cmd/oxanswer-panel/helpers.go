package main

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/a-h/templ"
	"github.com/anatolykoptev/go-panel/components"
)

func oobAttrs(oob bool) templ.Attributes {
	if oob {
		return templ.Attributes{"hx-swap-oob": "true"}
	}
	return nil
}

func pct(f float64) string {
	p := f * 100
	switch {
	case p == 0:
		return "0%"
	case p < 10:
		return fmt.Sprintf("%.1f%%", p)
	default:
		return fmt.Sprintf("%.0f%%", p)
	}
}

func safeURL(u string) templ.SafeURL {
	p, err := url.Parse(u)
	if err != nil || (p.Scheme != "http" && p.Scheme != "https") {
		return templ.SafeURL("#")
	}
	return templ.URL(u) // templ sanitises
}

func pageURL(vm VM) string { return vm.CBase + "/" + vm.Page + "/" }

// slugOf is the company slug in URLs: the first word of the business name.
func slugOf(name string) string {
	f := strings.Fields(strings.ToLower(name))
	if len(f) == 0 {
		return "company"
	}
	var b strings.Builder
	for _, r := range f[0] {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "company"
	}
	return b.String()
}

// withRun keeps a non-latest check selected across links.
func withRun(vm VM, u string) string {
	if vm.Latest {
		return u
	}
	sep := "?"
	if strings.Contains(u, "?") {
		sep = "&"
	}
	return u + sep + "run=" + url.QueryEscape(vm.Run.ID)
}

// CompanyItem is one card on the company start page. Every figure comes from the
// same functions the Overview uses (engineRows, overviewModel), so the card and
// the Overview cannot disagree.
type CompanyItem struct {
	Name, Domain, Checked, Href string
	HasVis                      bool
	Named, Total, Percent       int
	Engines                     []engineRow
	Steps                       []loopStep
}

// commaIf is the separator that must hug the text before it (a templ line break
// would otherwise put a space before the comma).
func commaIf(ok bool) string {
	if ok {
		return ","
	}
	return ""
}

// engineCells is the per-engine "17 of 30" strip of a company card. No Href: the card is already one link.
func engineCells(rows []engineRow) []components.KPI {
	out := make([]components.KPI, 0, len(rows))
	for _, e := range rows {
		out = append(out, components.KPI{Label: ovEngine(e.Name), Value: namedOf(e.R)})
	}
	return out
}
