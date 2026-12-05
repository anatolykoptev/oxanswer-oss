package main

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/anatolykoptev/go-panel/components"
)

// Fix states, in the order the page lists them: what waits on a person first.
const (
	fixApproved = "approved" // approved, not applied (or the apply failed)
	fixReady    = "ready"    // fact-checked clean, waiting for approval
	fixNeeds    = "needs"    // open questions only the business can answer
	fixBlocked  = "blocked"
	fixApplied  = "applied"
	fixRejected = "rejected"
)

var fixOrder = []string{fixApproved, fixReady, fixNeeds, fixBlocked, fixApplied, fixRejected}

var fixTitle = map[string]string{
	fixApproved: "Approved, ready to apply",
	fixReady:    "Ready to approve",
	fixNeeds:    "Needs facts",
	fixBlocked:  "Blocked",
	fixApplied:  "Applied",
	fixRejected: "Rejected",
}

func fixState(d Draft) string {
	switch {
	case d.Approval.State == "rejected":
		return fixRejected
	case d.Approval.State == "approved":
		if d.Apply != nil && d.Apply.Status != "failed" && d.Apply.Status != "credential_missing" && d.Apply.Status != "dry_run" {
			return fixApplied
		}
		return fixApproved
	case d.Status == "blocked":
		return fixBlocked
	case d.Status == "needs_facts":
		return fixNeeds
	}
	return fixReady
}

type fixGroup struct {
	State  string
	Title  string
	Drafts []Draft
}

// fixGroups splits the run's drafts: one group per state in fixOrder, and
// the directory listings apart, in their own group ordered by state. A listing
// is not a change to the site; the owner submits it by hand.
func fixGroups(r *Run) (groups []fixGroup, listings []Draft) {
	by := map[string][]Draft{}
	for _, d := range r.Fixes.Drafts {
		if d.Kind == "listing" {
			listings = append(listings, d)
			continue
		}
		by[fixState(d)] = append(by[fixState(d)], d)
	}
	for _, s := range fixOrder {
		if len(by[s]) > 0 {
			groups = append(groups, fixGroup{State: s, Title: fixTitle[s], Drafts: by[s]})
		}
	}
	rank := map[string]int{}
	for i, s := range fixOrder {
		rank[s] = i
	}
	sort.SliceStable(listings, func(i, j int) bool { return rank[fixState(listings[i])] < rank[fixState(listings[j])] })
	return groups, listings
}

func kindWord(k string) string {
	switch k {
	case "extend", "page":
		return "Page"
	case "schema":
		return "Schema"
	case "listing":
		return "Listing"
	case "llms_txt":
		return "llms.txt"
	}
	return k
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// checkedLine: "60 verified, 3 removed"; verified + removed is the row's claim total.
func checkedLine(d Draft) string {
	v, r, _ := d.Counts()
	return fmt.Sprintf("%d verified, %d removed", v, r)
}

// isViewer is a read-only session: it sees every draft but no Approve, Reject or Apply.
func isViewer(vm VM) bool { return vm.Role == roleViewer }

// needsAnswers is the reason Approve is unavailable on a needs-facts draft.
func needsAnswers(d Draft) string {
	if n := len(d.Questions); n > 0 {
		return fmt.Sprintf("Needs %s from the expert first", plural(n, "answer", "answers"))
	}
	return "Needs answers from the expert first"
}

// quoteLines splits a quote that holds several list items (newline, bullet or " | " separated).
func quoteLines(q string) []string {
	var out []string
	for _, ln := range strings.FieldsFunc(q, func(r rune) bool { return r == '\n' || r == '•' || r == '|' }) {
		if ln = strings.TrimSpace(ln); ln != "" {
			out = append(out, ln)
		}
	}
	return out
}

func queryCount(run *Run, actionID string) int {
	for _, a := range run.Diag.Actions {
		if a.ID == actionID {
			return len(a.QueryIDs)
		}
	}
	return 0
}

// companyBase is the company's URL root. Action responses are built by s.vm,
// which does not set CBase, so it falls back to the same formula page() uses.
func companyBase(vm VM) string {
	if vm.CBase != "" {
		return vm.CBase
	}
	return adminBase + "/tenant/" + slugOf(vm.Run.Brief.Business.Name)
}

func (vm VM) fixURL(act string) string {
	return withRun(vm, companyBase(vm)+"/fixes/") + "#fix-" + url.QueryEscape(act)
}

func draftFragURL(vm VM, act string) string {
	return vm.Base + "/frag/draft/?run=" + url.QueryEscape(vm.Run.ID) + "&act=" + url.QueryEscape(act)
}

func interviewURL(vm VM) string { return withRun(vm, companyBase(vm)+"/interview/") }

func stamp(ts string) string {
	if t, err := time.Parse(time.RFC3339, ts); err == nil {
		return t.Local().Format("Jan 2, 15:04")
	}
	if t, err := time.Parse("2006-01-02T15:04:05-07:00", ts); err == nil {
		return t.Local().Format("Jan 2, 15:04")
	}
	return ""
}

func byAt(by, at string) string {
	s := strings.TrimSpace(by)
	if t := stamp(at); t != "" {
		s += ", " + t
	}
	return s
}

func approveLabel(d Draft) string {
	if d.Status == "needs_facts" {
		return "Approve verified text"
	}
	return "Approve"
}

// listingRoute is the directory a listing draft is for ("Get listed on x.com").
func listingRoute(d Draft) string {
	return strings.TrimSpace(strings.TrimPrefix(d.Title, "Get listed on "))
}

func applyLine(d Draft) string {
	if d.Apply == nil {
		return ""
	}
	switch d.Apply.Status {
	case "drafted", "drafted_no_digest":
		return "Saved as a CMS draft, not published"
	case "payload_only":
		return "Output saved for hand-off: " + shorten(d.Apply.Reason, 140)
	case "credential_missing":
		return "No CMS credential: payload saved, nothing sent"
	case "failed":
		return "Apply failed: " + shorten(d.Apply.Reason, 160)
	}
	return d.Apply.Status
}

// shorten returns s whole (no truncation ellipsis; n is kept for the call sites).
func shorten(s string, _ int) string {
	return s
}

// fixRow is one draft as a go-panel QueueRow. At most three actions; one blue
// primary, only on a row waiting for a yes. Kind is the marker line; a badge
// appears only where the row differs from its group (a failed apply).
func fixRow(vm VM, d Draft, inListings bool) components.QueueRow {
	st := fixState(d)
	row := components.QueueRow{
		ID:    "fix-" + d.ActionID,
		Title: d.Title,
		Href:  draftFragURL(vm, d.ActionID),
	}
	var sec []string // the claim counts and the kind are icon facts under the row (rowFacts, fixRowView)
	if inListings && st != fixReady {
		row.Meta = strings.ToLower(fixTitle[st])
	}
	switch st {
	case fixApproved:
		sec = append(sec, "Approved by "+byAt(d.Approval.By, d.Approval.At))
		if d.Apply != nil {
			row.Badge, row.BadgeTone = "Apply failed", components.ToneRed
			sec = append(sec, applyLine(d))
		}
	case fixApplied:
		sec = append(sec, "Approved by "+byAt(d.Approval.By, d.Approval.At), applyLine(d))
	case fixRejected:
		sec = append(sec, "Rejected by "+byAt(d.Approval.By, d.Approval.At))
	case fixBlocked:
		row.Badge, row.BadgeTone = "Blocked", components.ToneRed
	}
	row.Secondary = strings.Join(sec, ", ")

	view := components.RowAction{Label: "View draft", Variant: components.VariantSecondary, Href: draftFragURL(vm, d.ActionID)}
	post := func(verb, label string, v components.Variant) components.RowAction {
		return postAction(vm, d, verb, label, v)
	}
	switch st {
	case fixReady:
		row.Actions = []components.RowAction{view}
		if !isViewer(vm) {
			row.Actions = append(row.Actions, post("approve", approveLabel(d), components.VariantPrimary), post("reject", "Reject", components.VariantGhost))
		}
	case fixApproved:
		row.Actions = []components.RowAction{view} // applying is one batch through the approval gate: see applyRow
	case fixNeeds:
		row.Actions = []components.RowAction{view}
	default:
		row.Actions = []components.RowAction{view}
	}
	return row
}

// rowError is the failure text for a row's pressed button, with a retry hint
// when retrying can help (a CLI that failed, not a missing name).
func rowError(vm VM, actionID string) string {
	for _, k := range []string{"approve", "reject", "apply"} {
		if m := vm.Err[k+":"+actionID]; m != "" {
			if strings.Contains(m, " failed:") {
				m += " Press the button again to retry."
			}
			return m
		}
	}
	return ""
}

func anyFixError(vm VM) (string, bool) {
	for _, d := range vm.Run.Fixes.Drafts {
		if m := rowError(vm, d.ActionID); m != "" {
			return m, true
		}
	}
	return "", false
}

// ---- draft view ----

func claimVerdict(c Claim) string {
	if c.Verified {
		return "Checked against a source"
	}
	return "Removed: no source"
}

func provLabel(kind string) string {
	switch kind {
	case "live_page":
		return "Live page"
	case "owner_docs":
		return "Owner documents"
	case "cited_source", "forum":
		return "Community report"
	}
	return strings.ReplaceAll(kind, "_", " ")
}

// provIcon is the icon of a provenance source kind; "" when no icon fits and the word stays.
func provIcon(kind string) IconName {
	switch kind {
	case "live_page":
		return IcHouse
	case "owner_docs":
		return IcUserRound
	case "expert_interview":
		return IcGraduationCap
	case "cited_source", "forum":
		return IcUsers
	}
	return ""
}

func isWebURL(u string) bool {
	return strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")
}

// firstRemovedHref jumps to the first removed sentence in the text, else to
// the list of claims removed from the first draft.
func firstRemovedHref(d Draft) string {
	best := -1
	for _, c := range d.Claims {
		if !c.Verified && c.SentenceIdx != nil && (best < 0 || *c.SentenceIdx < best) {
			best = *c.SentenceIdx
		}
	}
	if best >= 0 {
		return fmt.Sprintf("#s-%d", best)
	}
	return "#fx-removed"
}

func claimSource(c Claim) string {
	if c.Provenance != nil && c.Provenance.URL != "" {
		return c.Provenance.URL
	}
	return c.SourceURL
}

func factIDs(c Claim) string {
	ids := c.FactIDs
	if len(ids) == 0 && c.FactID != "" {
		ids = []string{c.FactID}
	}
	return strings.Join(ids, ", ")
}

func itoa(i int) string { return strconv.Itoa(i) }

// kindIcon is the icon of a draft kind (the word stays beside it at 768px and up).
func kindIcon(k string) IconName {
	switch k {
	case "extend", "page":
		return IcFileText
	case "schema":
		return IcBraces
	case "listing":
		return IcListPlus
	case "llms_txt":
		return IcBot
	}
	return ""
}

// fxFact is one icon fact of a row or header: the number in Text, its words in Label (aria-label and title).
type fxFact struct {
	Icon        IconName
	Text, Label string
	Neg         bool
}

// rowFacts is a draft row's claim counts: verified, removed, queries served and open questions.
func rowFacts(vm VM, d Draft, inListings bool) []fxFact {
	v, r, _ := d.Counts()
	f := []fxFact{{IcBadgeCheck, fmt.Sprint(v), "verified against a source", false}, {IcBan, fmt.Sprint(r), "removed: no source", r > 0}}
	if !inListings {
		if n := queryCount(vm.Run, d.ActionID); n > 0 {
			f = append(f, fxFact{IcSearch, fmt.Sprint(n), plural(n, "query", "queries") + " served", false})
		}
	}
	if n := len(d.Questions); n > 0 {
		f = append(f, fxFact{IcCircleQuestionMark, fmt.Sprint(n), plural(n, "open question", "open questions"), false})
	}
	return f
}

// draftBar is the draft view's top bar as a QueueRow: back link, title, and
// (when the view knows its run) the same state-specific actions as the list.
func draftBar(vm VM, d Draft, st string) components.QueueRow {
	back := "./"
	if vm.Run != nil {
		back = withRun(vm, companyBase(vm)+"/fixes/")
	}
	row := components.QueueRow{Title: d.Title, Meta: kindWord(d.Kind), Actions: []components.RowAction{{Label: "Back to fixes", Variant: components.VariantGhost, Href: back}}}
	if vm.Run == nil {
		return row
	}
	post := func(verb, label string, v components.Variant) components.RowAction {
		return postAction(vm, d, verb, label, v)
	}
	if isViewer(vm) {
		return row
	}
	switch st {
	case fixReady:
		row.Actions = append(row.Actions, post("approve", approveLabel(d), components.VariantPrimary), post("reject", "Reject", components.VariantGhost))
	case fixNeeds: // Approve stays off until the answers are in; the reason is text
		row.Secondary = needsAnswers(d)
		row.Actions = append(row.Actions, post("reject", "Reject", components.VariantGhost))
	}
	return row
}

// postAction is an Approve / Reject / Apply button: a CSRF POST whose response
// is the refreshed #oxa-fixes panel.
func postAction(vm VM, d Draft, verb, label string, v components.Variant) components.RowAction {
	return components.RowAction{Label: label, Variant: v, Post: &components.PostAction{
		URL: vm.Base + "/do/" + verb, Token: vm.Token, Target: "#oxa-fixes", Swap: "outerHTML",
		Fields: []components.HiddenField{{Name: "run", Value: vm.Run.ID}, {Name: "act", Value: d.ActionID}},
	}}
}

// applyRow is the one Apply control of the page: every approved draft goes through
// the workflow's approval gate together. act (the first draft's id) only keys the
// error text; the server applies the whole batch.
func applyRow(vm VM) (components.QueueRow, string, bool) {
	ids := approvedPending(vm.Run)
	if len(ids) == 0 || isViewer(vm) {
		return components.QueueRow{}, "", false
	}
	var first Draft
	for _, d := range vm.Run.Fixes.Drafts {
		if d.ActionID == ids[0] {
			first = d
		}
	}
	_, writes := cmsWritesState(vm.Run.ID)
	return components.QueueRow{
		ID:        "fix-apply",
		Title:     "Apply " + plural(len(ids), "approved draft", "approved drafts"),
		Meta:      "Approval gate",
		Secondary: "Records the approval in the audit chain, then applies. CMS pages become CMS drafts; nothing is published. " + writes,
		Actions:   []components.RowAction{postAction(vm, first, "apply", "Apply "+plural(len(ids), "draft", "drafts"), components.VariantPrimary)},
	}, ids[0], true
}

// ---- verification line: where a claim came from, when it was checked, by whom ----

// verifyMark is one claim's provenance as a lead word plus a sentence. The lead is the
// one mark per source kind; the sentence says only what the record holds, and says
// "not recorded" where it does not (old drafts have no check time or model).
func verifyMark(c Claim) (lead, text string) {
	when := func(ts string) string {
		if t := stamp(ts); t != "" {
			return t
		}
		return "time not recorded"
	}
	kind, p := "", c.Provenance
	if p != nil {
		kind = p.SourceKind
	}
	if !c.Verified {
		note := strings.TrimSpace(c.CheckNote)
		if note == "" {
			note = "no source found"
		}
		return "Removed", shorten(scrubPaths(note), 160) + ", " + when(c.CheckedAt)
	}
	switch kind {
	case "expert_interview":
		who := strings.TrimSpace(p.By)
		if who == "" {
			who = "name not recorded"
		}
		return "Expert answer", who + ", " + when(p.AnsweredAt) + ", interview " + p.QuestionID + ". Information from the company's expert, not verified against a page."
	case "owner_docs":
		return "Stated by the owner", ownerDocLabel(p.URL) + ", " + when(firstNonEmpty(p.FetchedAt, c.CheckedAt))
	case "cited_source", "forum":
		return "Community report", hostOf(p.URL) + ", fetched " + when(p.FetchedAt) + ". Not the company's own fact."
	}
	by := "Fact-checker (model not recorded)"
	if c.Checker != nil && c.Checker.Model != "" {
		by = "Fact-checker (" + c.Checker.Model + ")"
	}
	when2 := "(time not recorded)"
	if t := stamp(c.CheckedAt); t != "" {
		when2 = t
		if c.CheckedFromLog {
			when2 += " (from the run log)"
		}
	}
	return "Checked", when2 + " by " + by + srcClause(p) + ", quote found"
}

func srcClause(p *Provenance) string {
	switch {
	case p != nil && isWebURL(p.URL):
		return " against " + hostOf(p.URL)
	case p != nil && p.URL != "": // a local path: named by what it is, never by where it lives
		return " against " + ownerDocLabel(p.URL)
	}
	return ""
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

type draftCount struct {
	Site, Owner, Expert, Community, Removed int
	Last                                    string
}

// countClaims counts every source kind the claim lines show.
func countClaims(d Draft) draftCount {
	c := draftCount{Removed: len(d.Removed)}
	last := ""
	for _, cl := range d.Claims {
		kind := ""
		if cl.Provenance != nil {
			kind = cl.Provenance.SourceKind
		}
		switch {
		case !cl.Verified:
			c.Removed++
		case kind == "expert_interview":
			c.Expert++
		case kind == "owner_docs":
			c.Owner++
		case kind == "cited_source" || kind == "forum":
			c.Community++
		default:
			c.Site++
		}
		if cl.CheckedAt > last {
			last = cl.CheckedAt
		}
	}
	c.Last = "not recorded"
	if t := stamp(last); t != "" {
		c.Last = t
	}
	return c
}

// draftHeader is the header as words: "N checked against the site, M stated by the owner, K from the expert,
// R removed · last check <time>". It is the hover title of the icon line (draftFacts).
func draftHeader(d Draft) string {
	c := countClaims(d)
	parts := []string{fmt.Sprintf("%d checked against the site", c.Site), fmt.Sprintf("%d stated by the owner", c.Owner)}
	if c.Community > 0 {
		parts = append(parts, fmt.Sprintf("%d community reports", c.Community))
	}
	parts = append(parts, fmt.Sprintf("%d from the expert", c.Expert), fmt.Sprintf("%d removed", c.Removed))
	return strings.Join(parts, ", ") + " · last check " + c.Last
}

// draftFacts is the draft header as icons and numbers; a part that is zero is left out.
func draftFacts(d Draft) []fxFact {
	c := countClaims(d)
	var f []fxFact
	add := func(ic IconName, n int, label string, neg bool) {
		if n > 0 {
			f = append(f, fxFact{ic, fmt.Sprint(n), label, neg})
		}
	}
	add(IcHouse, c.Site, "checked against the site", false)
	add(IcUserRound, c.Owner, "stated by the owner", false)
	add(IcUsers, c.Community, "community reports", false)
	add(IcGraduationCap, c.Expert, "from the expert", false)
	add(IcBan, c.Removed, "removed: no source", true)
	f = append(f, fxFact{IcClock, c.Last, "latest check", false})
	add(IcCircleQuestionMark, len(d.Questions), plural(len(d.Questions), "open question", "open questions"), false)
	return f
}

// humanizerLine is the draft header's second line: "Humanizer: 14 → 3 AI tells, 2 rewrites rejected (would have
// changed a fact)"; "" for a draft older than the step. A step that did not run says why, never a clean page.
func humanizerLine(d Draft) string {
	h := d.Humanize
	switch {
	case h == nil:
		return ""
	case h.Status == "skipped" || h.Status == "failed":
		return "Humanizer: did not run. " + scrubPaths(sentence(h.Reason))
	case h.Before == 0 && h.After == 0:
		return "Humanizer: no AI tells found"
	}
	out := fmt.Sprintf("Humanizer: %d → %d AI tells", h.Before, h.After)
	if h.RejectedRewrites > 0 {
		out += ", " + plural(h.RejectedRewrites, "rewrite", "rewrites") + " rejected (would have changed a fact)"
	}
	return out
}

// humanizeTotals sums the humanize records of the drafts that ran it: drafts, tells before and after, rejected rewrites.
func humanizeTotals(ds []Draft) (n, before, after, rejected int) {
	for _, d := range ds {
		if h := d.Humanize; h != nil && (h.Status == "done" || h.Status == "clean") {
			n++
			before, after, rejected = before+h.Before, after+h.After, rejected+h.RejectedRewrites
		}
	}
	return
}

// interviewQuestionURL links an expert claim to its question.
func interviewQuestionURL(vm VM, qid string) string {
	if vm.Run == nil { // the draft fragment is loaded into the Fixes page: ../interview/ resolves from there
		return "../interview/#" + url.QueryEscape(qid)
	}
	return interviewURL(vm) + "#" + url.QueryEscape(qid)
}

var (
	pathRE = regexp.MustCompile(`(?:~|/)[\w.@-]+(?:/[\w.@#-]+)+\.(?:md|json|jsonl|txt|go|py|html)(?:\s+section\s+\d+)?`)
	dateRE = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)
)

// ownerDocLabel names an owner document by what it is ("Owner's site plan (2026-12-01)"),
// taken from its folder and file name. The stored path is never shown.
func ownerDocLabel(p string) string {
	base := path.Base(strings.TrimSpace(p))
	kind := "document"
	for _, m := range [][2]string{{"plans", "site plan"}, {"plan", "site plan"}, {"COPY", "copy deck"}} {
		if strings.Contains(p, "/"+m[0]+"/") || strings.HasPrefix(base, m[0]+".") {
			kind = m[1]
			break
		}
	}
	s := "Owner's " + kind
	if d := dateRE.FindString(base); d != "" {
		s += " (" + d + ")"
	}
	return s
}

// scrubPaths replaces any local file path in free text with its document label.
func scrubPaths(s string) string {
	return pathRE.ReplaceAllStringFunc(s, ownerDocLabel)
}

// fillCheckStamps gives claims with no stamp of their own the time (and model, when the event
// has one) of the last factcheck event for their draft in trace.jsonl, marked CheckedFromLog.
// Old runs have the event (ts per draft and round) but no per-claim stamp. Nothing is written
// back to fixes.json; a draft with no matching event keeps "not recorded".
func fillCheckStamps(r *Run) {
	last := map[string]Event{}
	for _, e := range r.Trace {
		if e.Stage != "fix" || e.Step != "factcheck" {
			continue
		}
		if id, _, ok := strings.Cut(e.Reason, ":"); ok {
			last[strings.TrimSpace(id)] = e
		}
	}
	for i := range r.Fixes.Drafts {
		d := &r.Fixes.Drafts[i]
		e, ok := last[d.ActionID]
		if !ok {
			continue
		}
		for j := range d.Claims {
			c := &d.Claims[j]
			if c.CheckedAt != "" {
				continue
			}
			c.CheckedAt, c.CheckedFromLog = e.TS, true
			if c.Checker == nil && e.Model != "" {
				c.Checker = &struct {
					Provider string `json:"provider"`
					Model    string `json:"model"`
				}{e.Provider, e.Model}
			}
		}
	}
}
