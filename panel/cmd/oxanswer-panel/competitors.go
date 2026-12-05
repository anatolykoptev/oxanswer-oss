package main

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/anatolykoptev/go-panel/components"
)

// The Competitors page model: what each business gets from the assistants, read from visibility.json
// (share, engines, questions: the Python measure step already merged spellings and domains there) and
// answers.jsonl (first-place counts, quotes, cited pages). Nothing here estimates; a number that cannot
// be read from those files is not shown.

const (
	boardTop       = 8   // businesses on the scoreboard
	winsShown      = 5   // questions listed per competitor
	excerptMax     = 280 // runes of one quote
	ownPagesShown  = 5
	thirdPartyShow = 4
	listedShown    = 8
)

var (
	parenRE       = regexp.MustCompile(`\([^)]*\)`)
	nonAlnum      = regexp.MustCompile(`[^a-z0-9]+`)
	quoteBulletRE = regexp.MustCompile(`^(?:[-*•]|\d+[.)])\s+`)
)

// nameKey is oxanswer.measure.parse.name_key: the identity of a business name. Case, punctuation,
// "&" vs "and" and a trailing "(alias)" do not matter. visibility.json carries the same key per
// competitor, so a test checks this port against every key in the real runs.
func nameKey(name string) string {
	s := parenRE.ReplaceAllString(strings.ReplaceAll(strings.ToLower(name), "&", " and "), " ")
	return nonAlnum.ReplaceAllString(s, "")
}

// brandKeys are the identities a brand string answers to: its own key and, for "A / B" spelled
// as one entry, each part.
func brandKeys(brand string) []string {
	keys := []string{nameKey(brand)}
	if strings.Contains(brand, "/") {
		for _, p := range strings.Split(brand, "/") {
			keys = append(keys, nameKey(p))
		}
	}
	return keys
}

func brandIs(brand, key string) bool {
	for _, k := range brandKeys(brand) {
		if k != "" && k == key {
			return true
		}
	}
	return false
}

// domainLabel is the registrable name of a host, alphanumerics only: "www.stage-lights.com" -> "stagelights".
func domainLabel(host string) string {
	host = strings.TrimPrefix(strings.ToLower(host), "www.")
	parts := strings.Split(host, ".")
	i := len(parts) - 2
	if i > 0 && len(parts[i]) <= 3 && (parts[i] == "co" || parts[i] == "com" || parts[i] == "org" || parts[i] == "net") {
		i--
	}
	if i < 0 {
		i = 0
	}
	return nonAlnum.ReplaceAllString(parts[i], "")
}

type compRow struct {
	Name     string
	Key      string
	Named    int
	Total    int
	Rate     float64
	First    int
	Engines  []string
	IsTarget bool
}

type winRow struct {
	Query string
	Of    string // "6 of 8"
	Rate  float64
}

type excerpt struct {
	Engine    string
	Query     string
	Run       int
	Text      string // a substring of the answer text
	Truncated bool
}

type citedPage struct {
	URL   string
	Label string
	Count int
}

type compDetail struct {
	compRow
	Wins      []winRow
	WinsMore  int
	Excerpts  []excerpt
	OwnPages  []citedPage
	OwnMore   int
	Others    []citedPage
	OthersAll int
}

type listedDomain struct {
	Domain string
	Count  int
	Kind   string
}

type compBoard struct {
	Rows       []compRow // the business first, then the leaders
	Details    []compDetail
	HasAnswers bool
	Listed     []listedDomain
}

// matched is what one competitor's answers look like in answers.jsonl.
type matched struct {
	idx      []int
	aliases  map[string]bool // identity keys of every spelling that named it, plus its own key
	variants []string        // the spellings, as the answers wrote them
}

func matchAnswers(rs []Response, key string) matched {
	m := matched{aliases: map[string]bool{key: true}}
	seen := map[string]bool{}
	for i, r := range rs {
		hit := false
		for _, b := range r.Brands {
			if !brandIs(b, key) {
				continue
			}
			hit = true
			for _, k := range brandKeys(b) {
				if k != "" {
					m.aliases[k] = true
				}
			}
			if !seen[b] {
				seen[b] = true
				m.variants = append(m.variants, b)
			}
		}
		if hit {
			m.idx = append(m.idx, i)
		}
	}
	return m
}

func (r *Run) queryText(id string) string {
	for _, q := range r.Brief.Queries {
		if q.ID == id {
			return q.Text
		}
	}
	for _, q := range r.Vis.PerQuery {
		if q.QueryID == id {
			return q.Text
		}
	}
	return id
}

func (r *Run) ownsHost(host string) bool {
	own := strings.TrimPrefix(strings.ToLower(r.Brief.Business.Domain), "www.")
	h := strings.TrimPrefix(strings.ToLower(host), "www.")
	return own != "" && (h == own || strings.HasSuffix(h, "."+own))
}

// competitorBoard builds the page. A run without answers.jsonl (a hand-measured baseline, a run
// whose answers were not kept) still gets share, engines and questions from visibility.json.
func competitorBoard(r *Run) compBoard {
	var b compBoard
	b.HasAnswers = len(r.Responses) > 0
	total := r.Vis.Overall.Total

	target := compRow{Name: r.Brief.Business.Name, Named: r.Vis.Overall.Named, Total: total, Rate: r.Vis.Overall.Rate, IsTarget: true}
	for e, v := range r.Vis.PerEngine {
		if v.Named > 0 {
			target.Engines = append(target.Engines, e)
		}
	}
	sort.Strings(target.Engines)
	for _, x := range r.Responses {
		if x.TargetRank != nil && *x.TargetRank == 1 {
			target.First++
		}
	}
	b.Rows = append(b.Rows, target)

	byKey := map[string]matched{}
	listedOwn := map[string]bool{}
	for _, c := range r.Vis.Competitors {
		m := matchAnswers(r.Responses, c.Key)
		byKey[c.Key] = m
		for k := range m.aliases {
			listedOwn[k] = true
		}
	}

	for _, c := range topCompetitors(r, boardTop) {
		row := compRow{Name: c.Name, Key: c.Key, Total: total, Rate: c.Rate, Engines: append([]string(nil), c.Engines...),
			Named: int(math.Round(c.Rate * float64(total)))}
		sort.Strings(row.Engines)
		m := byKey[c.Key]
		for _, i := range m.idx {
			if bs := r.Responses[i].Brands; len(bs) > 0 && brandIs(bs[0], c.Key) {
				row.First++
			}
		}
		d := compDetail{compRow: row}
		d.Wins, d.WinsMore = r.winsOf(c.Name)
		if b.HasAnswers {
			d.Excerpts = r.excerptsOf(m)
			d.OwnPages, d.OwnMore, d.Others, d.OthersAll = r.citedPagesOf(m)
		}
		b.Rows = append(b.Rows, row)
		b.Details = append(b.Details, d)
	}

	kinds := map[string]string{}
	for _, s := range r.Diag.Sources {
		kinds[strings.TrimPrefix(strings.ToLower(s.Domain), "www.")] = s.Kind
	}
	for _, d := range r.Vis.CitedDomains {
		if r.ownsHost(d.Domain) || listedOwn[domainLabel(d.Domain)] {
			continue
		}
		b.Listed = append(b.Listed, listedDomain{Domain: d.Domain, Count: d.Count, Kind: kinds[strings.TrimPrefix(strings.ToLower(d.Domain), "www.")]})
	}
	sort.SliceStable(b.Listed, func(i, j int) bool { return b.Listed[i].Count > b.Listed[j].Count })
	if len(b.Listed) > listedShown {
		b.Listed = b.Listed[:listedShown]
	}
	return b
}

// winsOf lists the questions where the business is named most, from per_query.top_competitors.
func (r *Run) winsOf(name string) ([]winRow, int) {
	key := nameKey(name)
	var out []winRow
	for _, q := range r.Vis.PerQuery {
		for _, tc := range q.TopCompetitors {
			if tc.Name == name || nameKey(tc.Name) == key {
				n := int(math.Round(tc.Rate * float64(q.Total)))
				if n > 0 {
					out = append(out, winRow{Query: q.Text, Of: namedOf(Rate{Named: n, Total: q.Total}), Rate: tc.Rate})
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Rate > out[j].Rate })
	more := 0
	if len(out) > winsShown {
		more = len(out) - winsShown
		out = out[:winsShown]
	}
	return out, more
}

// excerptsOf quotes up to two answers, each from a different engine when it can: the line of the
// answer that names the business, cut from the answer text and never reworded. Answers that put the
// business first come first.
func (r *Run) excerptsOf(m matched) []excerpt {
	order := append([]int(nil), m.idx...)
	sort.SliceStable(order, func(a, b int) bool {
		return firstIn(r.Responses[order[a]], m) && !firstIn(r.Responses[order[b]], m)
	})
	var out []excerpt
	engines, done := map[string]bool{}, map[int]bool{}
	for pass := 0; pass < 2 && len(out) < 2; pass++ {
		for _, i := range order {
			x := r.Responses[i]
			if len(out) == 2 || (pass == 0 && engines[x.Engine]) || done[i] {
				continue
			}
			if text, cut, ok := quoteOf(x.Text, m.variants); ok {
				engines[x.Engine], done[i] = true, true
				out = append(out, excerpt{Engine: x.Engine, Query: r.queryText(x.QueryID), Run: x.Run, Text: text, Truncated: cut})
			}
		}
	}
	return out
}

func firstIn(x Response, m matched) bool {
	if len(x.Brands) == 0 {
		return false
	}
	for _, k := range brandKeys(x.Brands[0]) {
		if m.aliases[k] {
			return true
		}
	}
	return false
}

// quoteOf returns the first line of text that names one of the spellings, as a substring of text:
// the bullet marker is dropped, a long line is cut to the sentence that holds the name, and a
// sentence that is still too long is cut at a word. ok is false when no line qualifies.
func quoteOf(text string, variants []string) (quote string, truncated, ok bool) {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "|") {
			continue
		}
		line = quoteBulletRE.ReplaceAllString(line, "")
		pos, vlen := nameAt(line, variants)
		if pos < 0 || len([]rune(line)) < 70 {
			continue
		}
		if len([]rune(line)) > excerptMax {
			line = sentenceAround(line, pos, vlen)
		}
		if rs := []rune(line); len(rs) > excerptMax {
			cut := string(rs[:excerptMax])
			if i := strings.LastIndex(cut, " "); i > excerptMax/2 {
				cut = cut[:i]
			}
			return cut, true, true
		}
		return line, false, true
	}
	return "", false, false
}

// nameAt is the byte position and length of the first spelling found in line, ignoring case.
func nameAt(line string, variants []string) (int, int) {
	low := strings.ToLower(line)
	best, bl := -1, 0
	for _, v := range variants {
		for _, cand := range spellings(v) {
			if len(cand) < 4 {
				continue
			}
			if p := indexName(low, strings.ToLower(cand)); p >= 0 && (best < 0 || p < best) {
				best, bl = p, len(cand)
			}
		}
	}
	// strings.ToLower can change byte lengths; positions are only trusted when it did not.
	if len(low) != len(line) {
		return -1, 0
	}
	return best, bl
}

// indexName is the first place name stands in line as a name: a hit inside a web address
// ("riverside-coding.test") is no quote of what the assistant says about the business.
func indexName(line, name string) int {
	for from := 0; from < len(line); {
		p := strings.Index(line[from:], name)
		if p < 0 {
			return -1
		}
		p += from
		rest := line[p+len(name):]
		isURL := strings.HasPrefix(rest, ".com") || strings.HasPrefix(rest, ".net") || strings.HasPrefix(rest, ".org") ||
			strings.HasPrefix(rest, ".io") || strings.HasPrefix(rest, ".co") || strings.HasSuffix(line[:p], "/") || strings.HasSuffix(line[:p], "www.")
		if !isURL {
			return p
		}
		from = p + len(name)
	}
	return -1
}

// spellings of one brand string: whole, without a "(alias)", and each "A / B" part.
func spellings(v string) []string {
	out := []string{strings.TrimSpace(v), strings.TrimSpace(parenRE.ReplaceAllString(v, ""))}
	if strings.Contains(v, "/") {
		for _, p := range strings.Split(v, "/") {
			out = append(out, strings.TrimSpace(parenRE.ReplaceAllString(p, "")))
		}
	}
	return out
}

// sentenceAround is the sentence of line that holds the name, ends included.
func sentenceAround(line string, pos, n int) string {
	start := strings.LastIndex(line[:pos], ". ")
	if start < 0 {
		start = 0
	} else {
		start += 2
	}
	end := strings.Index(line[pos+n:], ". ")
	if end < 0 {
		return strings.TrimSpace(line[start:])
	}
	return strings.TrimSpace(line[start : pos+n+end+1])
}

// pageKey is the identity of a cited page: host without www. (lower case) plus the path without a
// trailing slash. Scheme, query and fragment do not name another page. An unparseable URL keys as itself.
func pageKey(u string) string {
	p, err := url.Parse(u)
	if err != nil || p.Hostname() == "" {
		return u
	}
	return strings.TrimPrefix(strings.ToLower(p.Hostname()), "www.") + strings.TrimRight(p.EscapedPath(), "/")
}

// citedPagesOf splits the pages cited in answers that name the business: its own site (by the
// spellings that named it) against every other site. Counts are answers citing the page.
func (r *Run) citedPagesOf(m matched) (own []citedPage, ownMore int, others []citedPage, othersAll int) {
	// One page is one row: spellings of a URL that differ only in scheme, www., host case, a
	// trailing slash, query or fragment collapse to one key, and a page cited twice in one answer
	// still counts once. The shown URL is the most-cited spelling, without query or fragment.
	count := map[string]int{}
	spell := map[string]map[string]int{}
	for _, i := range m.idx {
		seen := map[string]bool{}
		for _, u := range r.Responses[i].CitedURLs {
			k := pageKey(u)
			if spell[k] == nil {
				spell[k] = map[string]int{}
			}
			spell[k][u]++
			if !seen[k] {
				seen[k] = true
				count[k]++
			}
		}
	}
	rep := func(k string) string {
		best := ""
		for u, n := range spell[k] {
			if best == "" || n > spell[k][best] || (n == spell[k][best] && u < best) {
				best = u
			}
		}
		if i := strings.IndexAny(best, "?#"); i >= 0 {
			best = best[:i]
		}
		return best
	}
	type scored struct {
		citedPage
		names bool
	}
	var ownAll, third []scored
	for k, n := range count {
		u := rep(k)
		p, err := url.Parse(u)
		if err != nil || p.Hostname() == "" || r.ownsHost(p.Hostname()) {
			continue
		}
		path := strings.TrimRight(p.EscapedPath(), "/")
		if m.aliases[domainLabel(p.Hostname())] {
			label := path
			if label == "" {
				label = "/ (home page)"
			}
			ownAll = append(ownAll, scored{citedPage: citedPage{URL: u, Label: label, Count: n}})
			continue
		}
		flat := nonAlnum.ReplaceAllString(strings.ToLower(p.Hostname()+p.Path), "")
		named := false
		for k := range m.aliases {
			if len(k) >= 6 && strings.Contains(flat, k) {
				named = true
			}
		}
		third = append(third, scored{citedPage{URL: u, Label: strings.TrimPrefix(strings.ToLower(p.Hostname()), "www.") + path, Count: n}, named})
	}
	less := func(s []scored) func(i, j int) bool {
		return func(i, j int) bool {
			if s[i].names != s[j].names {
				return s[i].names
			}
			if s[i].Count != s[j].Count {
				return s[i].Count > s[j].Count
			}
			return s[i].URL < s[j].URL
		}
	}
	sort.Slice(ownAll, less(ownAll))
	sort.Slice(third, less(third))
	for i, s := range ownAll {
		if i < ownPagesShown {
			own = append(own, s.citedPage)
		}
	}
	ownMore = len(ownAll) - len(own)
	for i, s := range third {
		if i < thirdPartyShow {
			others = append(others, s.citedPage)
		}
	}
	return own, ownMore, others, len(third)
}

// The three headline cards: the business, the business that leads, and how many were named at all.
func (b compBoard) targetCard() components.StatCard {
	t := b.Rows[0]
	return components.StatCard{Label: t.Name + " named in", Value: namedOf(Rate{Named: t.Named, Total: t.Total})}
}

func (b compBoard) leaderCard() components.StatCard {
	if len(b.Rows) < 2 {
		return components.StatCard{Label: "Leader", Value: "none named"}
	}
	l := b.Rows[1]
	return components.StatCard{Label: "Leader: " + l.Name, Value: namedOf(Rate{Named: l.Named, Total: l.Total})}
}

func (b compBoard) namedCard(r *Run) components.StatCard {
	return components.StatCard{Label: "Other businesses named", Value: fmt.Sprint(len(r.Vis.Competitors))}
}

// leadNamed is the count the bars are scaled to: the largest on the board, so no bar overflows.
func (b compBoard) leadNamed() int {
	m := 0
	for _, r := range b.Rows {
		if r.Named > m {
			m = r.Named
		}
	}
	return m
}

// ListedKinds says whether the diagnosis classified any listed site, so the Kind column is not an empty one.
func (b compBoard) ListedKinds() bool {
	for _, d := range b.Listed {
		if d.Kind != "" {
			return true
		}
	}
	return false
}
