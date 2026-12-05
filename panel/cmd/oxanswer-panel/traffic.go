package main

// AI traffic: what AI assistants send to a company's site (GA4) and which AI agents read it
// (the server access log). The screen reads dated snapshots written by `oxanswer traffic pull`
// and the shared list oxanswer/traffic/ai_sources.json; it never calls GA4 or a host.
//
// Layout under the runs directory (the part the deploy already copies to the server):
//
//	companies/<domain>/company.json            {"traffic":{"ga4_property":"...","access_log":{"host":"..."}}}
//	companies/<domain>/traffic/<stamp>.json    one snapshot per pull, never rewritten

import (
	"encoding/json"
	"fmt"
	"github.com/anatolykoptev/go-panel/components"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	aiListRel      = "oxanswer/traffic/ai_sources.json"
	byWeek         = "week"
	byMonth        = "month"
	recentDays     = 30
	weekColumns    = 10
	monthColumns   = 6
	groupScale     = "scale"
	dateLayout     = "2006-01-02"
	cookieNote     = "Analytics counts only visitors who accepted cookies, so the real numbers are at least these."
	missingGA4     = "the GA4 property id"
	missingLog     = "where the access log is"
	logAgentsTitle = "AI agents reading the site"
)

var domainRE = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)

// aiList is ai_sources.json: the one list the collector and this screen both read.
type aiList struct {
	Version   int          `json:"version"`
	Referrers []aiReferrer `json:"referrers"`
	Events    []aiEvent    `json:"contact_events"`
	Agents    []aiAgent    `json:"agents"`
}

type aiReferrer struct {
	ID, Label, Group string
}

type aiEvent struct {
	ID   string `json:"id"`
	One  string `json:"one"`
	Many string `json:"many"`
}

type aiAgent struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Role      string `json:"role"`
	SplitHome bool   `json:"split_home"`
	OnDemand  bool   `json:"on_demand"` // fetches a page while a person asks the assistant (ChatGPT-User, Claude-User)
}

func loadAIList(repo string) (aiList, error) {
	var l aiList
	b, err := os.ReadFile(filepath.Join(repo, aiListRel))
	if err != nil {
		return l, fmt.Errorf("the shared AI source list is missing (%s): %w", aiListRel, err)
	}
	if err := json.Unmarshal(b, &l); err != nil {
		return l, fmt.Errorf("the shared AI source list does not parse: %w", err)
	}
	return l, nil
}

// companyRecord is the company's own settings for this screen.
type companyRecord struct {
	Traffic struct {
		GA4Property string `json:"ga4_property"`
		AccessLog   struct {
			Host string `json:"host"`
			Path string `json:"path"`
		} `json:"access_log"`
	} `json:"traffic"`
}

type ga4Row struct {
	Date     string `json:"date"`
	Ref      string `json:"ref"`
	Event    string `json:"event"`
	Sessions int    `json:"sessions"`
}

type ga4Block struct {
	Start, End string
	Sessions   []ga4Row `json:"sessions"`
	Events     []ga4Row `json:"events"`
}

type agentDay struct {
	Date  string `json:"date"`
	Agent string `json:"agent"`
	Total int    `json:"total"`
	Home  int    `json:"home"`
	Deep  int    `json:"deep"`
	Files int    `json:"files"`
}

type agentBlock struct {
	Start, End string
	Days       []agentDay `json:"days"`
}

type trafficSnapshot struct {
	Schema   int         `json:"schema"`
	PulledAt string      `json:"pulled_at"`
	GA4      *ga4Block   `json:"ga4"`
	Agents   *agentBlock `json:"agents"`
}

// Traffic is everything the AI traffic page reads for one company.
type Traffic struct {
	List      aiList
	ListErr   error
	Record    companyRecord
	GA4       *ga4Block
	GA4At     time.Time
	Agents    *agentBlock
	AgentsAt  time.Time
	Domain    string
	HasRecord bool
}

// loadTraffic reads the company record and the newest snapshot of each kind (GA4, access log).
// Overlapping pulls are never merged: the newest one that holds the section wins.
func loadTraffic(runsRoot, repo, domain string) Traffic {
	t := Traffic{Domain: domain}
	t.List, t.ListErr = loadAIList(repo)
	if !domainRE.MatchString(domain) {
		return t
	}
	dir := filepath.Join(runsRoot, "companies", domain)
	if b, err := os.ReadFile(filepath.Join(dir, "company.json")); err == nil {
		t.HasRecord = json.Unmarshal(b, &t.Record) == nil
	}
	files, _ := filepath.Glob(filepath.Join(dir, "traffic", "*.json"))
	sort.Sort(sort.Reverse(sort.StringSlice(files)))
	for _, f := range files {
		if t.GA4 != nil && t.Agents != nil {
			break
		}
		var s trafficSnapshot
		b, err := os.ReadFile(f)
		if err != nil || json.Unmarshal(b, &s) != nil {
			continue
		}
		at, _ := time.Parse(time.RFC3339, s.PulledAt)
		if t.GA4 == nil && s.GA4 != nil {
			t.GA4, t.GA4At = s.GA4, at
		}
		if t.Agents == nil && s.Agents != nil {
			t.Agents, t.AgentsAt = s.Agents, at
		}
	}
	return t
}

// period is one column: a week (Monday to Sunday, ISO) or a calendar month.
type period struct {
	Label      string
	Start, End time.Time
	Partial    bool
}

type trafficRow struct {
	Key         string // stable id for other screens ("agent:chatgpt-user:deep", "chatgpt:click_to_call"); Label is for people
	Label, Note string
	Vals        []int
	Last30      int
	Total       int
	Scale       bool
}

// section is one data source's state: ok, or why not.
type section struct {
	OK      bool
	Message string
}

// TrafficView is the page's view-model, built by trafficModel.
type TrafficView struct {
	By, ByWeekURL, ByMonthURL       string
	ListErr                         string
	GA4, Log                        section
	Headline, HeadlineMeta          string
	HeadShort                       string           // "30 days to Dec 4": the strip's caption
	HeadCells                       []components.KPI // last-30-days contact taps, one cell per source and action
	Periods, AgentPeriods           []period
	People, Contacts, AgentRows     []trafficRow
	GA4Window, LogWindow, PulledGA4 string
	GA4Short, LogShort              string // "Aug 6 – Dec 4"
	PulledLog                       string
	ContactsEmpty, AgentsEmpty      bool
	CookieNote, AgentsTitle         string
}

func parseDay(s string) (time.Time, bool) {
	d, err := time.Parse(dateLayout, s)
	return d, err == nil
}

func monday(d time.Time) time.Time { return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7)) }

// periodsEnding lists the n periods up to and including the one holding end, oldest first. A period
// that starts before the data window or ends after it is Partial.
func periodsEnding(end, winStart time.Time, by string, n int) []period {
	all := periodsBack(end, winStart, by, n)
	for i, p := range all { // a period wholly before the data window has nothing to show
		if !p.End.Before(winStart) {
			return all[i:]
		}
	}
	return all
}

func periodsBack(end, winStart time.Time, by string, n int) []period {
	var out []period
	if by == byMonth {
		first := time.Date(end.Year(), end.Month(), 1, 0, 0, 0, 0, time.UTC)
		for i := n - 1; i >= 0; i-- {
			s := first.AddDate(0, -i, 0)
			e := s.AddDate(0, 1, -1)
			out = append(out, period{Label: s.Format("Jan"), Start: s, End: e, Partial: s.Before(winStart) || e.After(end)})
		}
		return out
	}
	first := monday(end)
	for i := n - 1; i >= 0; i-- {
		s := first.AddDate(0, 0, -7*i)
		e := s.AddDate(0, 0, 6)
		out = append(out, period{Label: s.Format("Jan 2"), Start: s, End: e, Partial: s.Before(winStart) || e.After(end)})
	}
	return out
}

// bucket sums a date->count series into the periods.
func bucket(byDay map[string]int, ps []period) []int {
	vals := make([]int, len(ps))
	for ds, n := range byDay {
		d, ok := parseDay(ds)
		if !ok {
			continue
		}
		for i, p := range ps {
			if !d.Before(p.Start) && !d.After(p.End) {
				vals[i] += n
				break
			}
		}
	}
	return vals
}

func sumRecent(byDay map[string]int, end time.Time) int {
	from := end.AddDate(0, 0, -(recentDays - 1))
	n := 0
	for ds, c := range byDay {
		if d, ok := parseDay(ds); ok && !d.Before(from) && !d.After(end) {
			n += c
		}
	}
	return n
}

func sumAll(byDay map[string]int) int {
	n := 0
	for _, c := range byDay {
		n += c
	}
	return n
}

func mkRow(key, label, note string, byDay map[string]int, ps []period, end time.Time, scale bool) trafficRow {
	return trafficRow{Key: key, Label: label, Note: note, Vals: bucket(byDay, ps), Last30: sumRecent(byDay, end), Total: sumAll(byDay), Scale: scale}
}

func nonZero(r trafficRow) bool { return r.Total > 0 }

func eventCount(n int, e aiEvent) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", e.One)
	}
	return fmt.Sprintf("%d %s", n, e.Many)
}

// trafficModel turns the loaded snapshots and the shared list into the page. Pure: no clock, no disk.
func trafficModel(t Traffic, by string) TrafficView {
	if by != byMonth {
		by = byWeek
	}
	v := TrafficView{By: by, CookieNote: cookieNote, AgentsTitle: logAgentsTitle}
	if t.ListErr != nil {
		v.ListErr = t.ListErr.Error()
		return v
	}
	v.GA4 = ga4Section(t)
	v.Log = logSection(t)
	if v.GA4.OK {
		v.ga4Rows(t, by)
	}
	if v.Log.OK {
		v.logRows(t, by)
	}
	return v
}

func ga4Section(t Traffic) section {
	switch {
	case t.GA4 != nil:
		return section{OK: true}
	case t.Record.Traffic.GA4Property == "":
		return section{Message: "Not connected. Missing: " + missingGA4 + ". Add it to this company's record."}
	}
	return section{Message: "Connected, nothing pulled yet. Run: oxanswer traffic pull " + t.Domain}
}

func logSection(t Traffic) section {
	switch {
	case t.Agents != nil:
		return section{OK: true}
	case t.Record.Traffic.AccessLog.Host == "" && t.Record.Traffic.AccessLog.Path == "":
		return section{Message: "Not connected. Missing: " + missingLog + ". Add it to this company's record."}
	}
	return section{Message: "Access log not pulled yet. Copy the log to the Mac and run: oxanswer traffic pull " + t.Domain + " --no-ga4 --log FILE"}
}

func (v *TrafficView) ga4Rows(t Traffic, by string) {
	end, _ := parseDay(t.GA4.End)
	start, _ := parseDay(t.GA4.Start)
	n := weekColumns
	if by == byMonth {
		n = monthColumns
	}
	v.Periods = periodsEnding(end, start, by, n)
	v.GA4Window = windowText(start, end)
	v.GA4Short = start.Format("Jan 2") + " – " + end.Format("Jan 2")
	v.PulledGA4 = t.GA4At.Local().Format("Jan 2, 15:04")
	sess := map[string]map[string]int{} // ref -> date -> sessions
	for _, r := range t.GA4.Sessions {
		add(sess, r.Ref, r.Date, r.Sessions)
	}
	ev := map[string]map[string]map[string]int{} // ref -> event -> date -> sessions
	for _, r := range t.GA4.Events {
		if r.Ref == "" {
			continue
		}
		if ev[r.Ref] == nil {
			ev[r.Ref] = map[string]map[string]int{}
		}
		add(ev[r.Ref], r.Event, r.Date, r.Sessions)
	}
	var calls []string
	for _, ref := range t.List.Referrers {
		note := ""
		if ref.Group == groupScale {
			note = "for scale"
		}
		v.People = append(v.People, mkRow("ref:"+ref.ID, ref.Label, note, sess[ref.ID], v.Periods, end, ref.Group == groupScale))
		var parts []string
		for _, e := range t.List.Events {
			byDay := ev[ref.ID][e.ID]
			row := mkRow(ref.ID+":"+e.ID, ref.Label+" "+e.Many, "", byDay, v.Periods, end, ref.Group == groupScale)
			if nonZero(row) {
				v.Contacts = append(v.Contacts, row)
			}
			if c := sumRecent(byDay, end); c > 0 {
				parts = append(parts, eventCount(c, e))
				v.HeadCells = append(v.HeadCells, components.KPI{Label: ref.Label + " " + e.Many, Value: fmt.Sprint(c)})
			}
		}
		if len(parts) > 0 {
			calls = append(calls, ref.Label+" "+strings.Join(parts, ", "))
		}
	}
	v.ContactsEmpty = len(v.Contacts) == 0
	v.Headline, v.HeadlineMeta = contactsHeadline(calls, end)
	v.HeadShort = "30 days to " + end.Format("Jan 2")
}

// rowChart is a weekly series (periods built by week) as a bar chart (chart.go): one bar per period, a partial one noted.
// Shared by this page and the Live screen so a series is drawn one way.
func rowChart(title, unit string, ps []period, row trafficRow) Chart {
	c := Chart{Title: title, Unit: unit}
	for i, p := range ps {
		note := ""
		if p.Partial {
			note = "partial week"
		}
		c.Bars = append(c.Bars, ChartBar{Label: p.Label, Value: row.Vals[i], Note: note})
	}
	return c
}

// trafficRowByKey finds a row by its stable key.
func trafficRowByKey(rows []trafficRow, key string) (trafficRow, bool) {
	for _, r := range rows {
		if r.Key == key {
			return r, true
		}
	}
	return trafficRow{}, false
}

// weeklyCharts are the two trend charts of the AI traffic page: ChatGPT sessions and ChatGPT-User deep fetches per week.
func weeklyCharts(t Traffic) (sessions, fetches Chart, hasSessions, hasFetches bool) {
	wk := trafficModel(t, byWeek)
	if row, ok := trafficRowByKey(wk.People, "ref:"+liveTapsMine); ok && wk.GA4.OK && len(row.Vals) == len(wk.Periods) {
		sessions, hasSessions = rowChart("ChatGPT sessions per week", "sessions", wk.Periods, row), true
	}
	if row, ok := trafficRowByKey(wk.AgentRows, liveTrendKey); ok && wk.Log.OK && len(row.Vals) == len(wk.AgentPeriods) {
		fetches, hasFetches = rowChart("ChatGPT-User deep-page fetches per week", liveTrendUnit, wk.AgentPeriods, row), true
	}
	return
}

func contactsHeadline(parts []string, end time.Time) (string, string) {
	meta := "The 30 days ending " + end.Format("Jan 2") + ", the last day of the analytics pull"
	if len(parts) == 0 {
		return "No contacts from AI assistants or Google in the last 30 days.", meta
	}
	return "Last 30 days: " + strings.Join(parts, "; ") + ".", meta
}

func (v *TrafficView) logRows(t Traffic, by string) {
	end, _ := parseDay(t.Agents.End)
	start, _ := parseDay(t.Agents.Start)
	n := weekColumns
	if by == byMonth {
		n = monthColumns
	}
	v.AgentPeriods = periodsEnding(end, start, by, n)
	v.LogWindow = windowText(start, end)
	v.LogShort = start.Format("Jan 2") + " – " + end.Format("Jan 2")
	v.PulledLog = t.AgentsAt.Local().Format("Jan 2, 15:04")
	days := map[string]map[string]*agentDay{} // agent -> date -> counts
	for _, d := range t.Agents.Days {
		a := d
		if days[d.Agent] == nil {
			days[d.Agent] = map[string]*agentDay{}
		}
		days[d.Agent][d.Date] = &a
	}
	series := func(agent string, pick func(*agentDay) int) map[string]int {
		out := map[string]int{}
		for date, d := range days[agent] {
			out[date] = pick(d)
		}
		return out
	}
	for _, a := range t.List.Agents {
		if a.SplitHome {
			// A person's question (deep pages) is kept apart from the machine-cadence home-page polling.
			v.AgentRows = append(v.AgentRows,
				mkRow("agent:"+a.ID+":deep", a.Label+", deep pages", "a person's question", series(a.ID, func(d *agentDay) int { return d.Deep }), v.AgentPeriods, end, false),
				mkRow("agent:"+a.ID+":home", a.Label+", home page", "machine cadence", series(a.ID, func(d *agentDay) int { return d.Home }), v.AgentPeriods, end, false))
			if f := mkRow("agent:"+a.ID+":files", a.Label+", robots, sitemaps, assets", "", series(a.ID, func(d *agentDay) int { return d.Files }), v.AgentPeriods, end, false); nonZero(f) {
				v.AgentRows = append(v.AgentRows, f)
			}
			continue
		}
		v.AgentRows = append(v.AgentRows, mkRow("agent:"+a.ID+":total", a.Label, "", series(a.ID, func(d *agentDay) int { return d.Total }), v.AgentPeriods, end, false))
	}
	v.AgentsEmpty = len(t.Agents.Days) == 0
}

func add(m map[string]map[string]int, k1, k2 string, n int) {
	if k1 == "" {
		return
	}
	if m[k1] == nil {
		m[k1] = map[string]int{}
	}
	m[k1][k2] += n
}

func windowText(start, end time.Time) string {
	return start.Format("Jan 2") + " to " + end.Format("Jan 2")
}

// periodNote says what a column is.
func periodNote(by string) string {
	if by == byMonth {
		return "Each column is a calendar month."
	}
	return "Each column is the week (Monday to Sunday) starting on the date shown."
}
