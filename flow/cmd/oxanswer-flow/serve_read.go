package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

func stringList(v any) []string {
	var out []string
	for _, x := range asList(v) {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func copyKeys(m map[string]any, keys ...string) map[string]any {
	out := map[string]any{}
	for _, k := range keys {
		out[k] = m[k]
	}
	return out
}

func jsonBytes(v any) int {
	b, err := json.Marshal(v)
	if err != nil {
		return 0
	}
	return len(b)
}

func readRunJSONOptional(root, runID, file string) (map[string]any, error) {
	if !runIDRe.MatchString(runID) {
		return nil, fmt.Errorf("invalid run_id %q", runID)
	}
	b, err := os.ReadFile(filepath.Join(root, "runs", runID, file))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func interviewQuestions(v any) []any {
	if m := asMap(v); m != nil {
		if questions := asList(m["questions"]); questions != nil {
			return questions
		}
	}
	return asList(v)
}

func interviewQuestionID(q map[string]any) string {
	if id, _ := q["id"].(string); id != "" {
		return id
	}
	id, _ := q["question_id"].(string)
	return id
}

func interviewFacts(root, runID string) (total, open map[string]int) {
	total, open = map[string]int{}, map[string]int{}
	interview, err := readRunJSONValueOptional(root, runID, "interview.json")
	if err != nil || interview == nil {
		return total, open
	}
	answered := map[string]bool{}
	for id, answer := range answersIndex(root, runID) {
		if expertAnswered(answer) {
			answered[id] = true
		}
	}
	for _, qv := range interviewQuestions(interview) {
		q := asMap(qv)
		qid := interviewQuestionID(q)
		for _, actionID := range stringList(q["action_ids"]) {
			total[actionID]++
			if !answered[qid] {
				open[actionID]++
			}
		}
	}
	return total, open
}

func fixStatuses(root, runID string) map[string]string {
	out := map[string]string{}
	fixes, err := readRunJSONOptional(root, runID, "fixes.json")
	if err != nil || fixes == nil {
		return out
	}
	for _, dv := range asList(fixes["drafts"]) {
		d := asMap(dv)
		if id, ok := d["action_id"].(string); ok {
			out[id], _ = d["status"].(string)
		}
	}
	return out
}

func readRunJSONValueOptional(root, runID, file string) (any, error) {
	if !runIDRe.MatchString(runID) {
		return nil, fmt.Errorf("invalid run_id %q", runID)
	}
	b, err := os.ReadFile(filepath.Join(root, "runs", runID, file))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, err
	}
	return v, nil
}

func answersIndex(root, runID string) map[string]map[string]any {
	out := map[string]map[string]any{}
	v, err := readRunJSONValueOptional(root, runID, "expert-answers.json")
	if err != nil || v == nil {
		return out
	}
	for _, av := range asList(v) {
		a := asMap(av)
		if !expertAnswered(a) {
			continue
		}
		out[a["question_id"].(string)] = a
	}
	return out
}

// expertAnswered mirrors oxanswer/fix/expert.py expert_facts/unanswered:
// an interview answer counts only with a non-empty question_id and non-blank answer text.
func expertAnswered(a map[string]any) bool {
	qid, ok := a["question_id"].(string)
	if !ok || qid == "" {
		return false
	}
	answer, _ := a["answer"].(string)
	return strings.TrimSpace(answer) != ""
}

func answerView(a map[string]any) map[string]any {
	out := map[string]any{}
	for _, k := range []string{"by", "at", "source_kind", "said_by", "relayed_by"} {
		if v, ok := a[k]; ok {
			out[k] = v
		}
	}
	return out
}

func actionTitles(root, runID string) map[string]string {
	out := map[string]string{}
	diagnosis, err := readRunJSONOptional(root, runID, "diagnosis.json")
	if err != nil || diagnosis == nil {
		return out
	}
	for _, av := range asList(diagnosis["actions"]) {
		a := asMap(av)
		if id, ok := a["id"].(string); ok {
			out[id], _ = a["title"].(string)
		}
	}
	return out
}

func becomesReady(remaining []string, qid string, answered bool, status string) bool {
	if status == "blocked" {
		return false
	}
	if answered {
		return len(remaining) == 0
	}
	if len(remaining) == 0 {
		return true
	}
	return len(remaining) == 1 && remaining[0] == qid
}

func questionsRead(root, runID, state string, blockingOnly bool) (map[string]any, error) {
	if state == "" {
		state = "open"
	}
	if state != "open" && state != "answered" && state != "all" {
		return nil, fmt.Errorf("state must be open, answered or all")
	}
	interview, err := readRunJSONValueOptional(root, runID, "interview.json")
	if err != nil {
		return nil, err
	}
	answers := answersIndex(root, runID)
	statuses := fixStatuses(root, runID)
	titles := actionTitles(root, runID)
	questions := []any{}
	openByAction := map[string][]string{}
	openCount := 0
	interviewList := interviewQuestions(interview)
	if interview != nil {
		for _, qv := range interviewList {
			q := asMap(qv)
			qid := interviewQuestionID(q)
			answer, hasAnswer := answers[qid]
			answered := hasAnswer && expertAnswered(answer)
			if !answered {
				openCount++
				for _, actionID := range stringList(q["action_ids"]) {
					openByAction[actionID] = append(openByAction[actionID], qid)
				}
			}
		}
		for _, qv := range interviewList {
			q := asMap(qv)
			qid := interviewQuestionID(q)
			answer, hasAnswer := answers[qid]
			answered := hasAnswer && expertAnswered(answer)
			if state == "open" && answered {
				continue
			}
			if state == "answered" && !answered {
				continue
			}
			if blockingOnly {
				if blocks, ok := q["blocks_draft"].(bool); !ok || !blocks {
					continue
				}
			}
			unblocks := []any{}
			for _, actionID := range stringList(q["action_ids"]) {
				remaining := append([]string(nil), openByAction[actionID]...)
				unblocks = append(unblocks, map[string]any{
					"action_id":                 actionID,
					"title":                     titles[actionID],
					"status":                    statuses[actionID],
					"remaining_open":            remaining,
					"becomes_ready_if_answered": becomesReady(remaining, qid, answered, statuses[actionID]),
				})
			}
			item := map[string]any{
				"id":           qid,
				"question":     q["question"],
				"why":          q["why"],
				"why_urls":     q["why_urls"],
				"answer_kind":  q["answer_kind"],
				"blocks_draft": q["blocks_draft"],
				"query_ids":    q["query_ids"],
				"action_ids":   q["action_ids"],
				"unblocks":     unblocks,
			}
			if answered {
				item["answer"] = answerView(answer)
			}
			questions = append(questions, item)
		}
	}
	return map[string]any{
		"run_id":    runID,
		"state":     state,
		"total":     len(interviewList),
		"open":      openCount,
		"count":     len(questions),
		"questions": questions,
	}, nil
}

func traceRead(root, runID, stage string, tail int) (map[string]any, error) {
	if !runIDRe.MatchString(runID) {
		return nil, fmt.Errorf("invalid run_id %q", runID)
	}
	if tail < 0 {
		return nil, fmt.Errorf("tail must be >= 0")
	}
	if tail == 0 {
		tail = 50
	}
	if tail > 500 {
		tail = 500
	}
	f, err := os.Open(filepath.Join(root, "runs", runID, "trace.jsonl"))
	if os.IsNotExist(err) {
		return map[string]any{"run_id": runID, "stage": stage, "count": 0, "events": []any{}}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	events := []any{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		var event map[string]any
		if json.Unmarshal(scanner.Bytes(), &event) != nil {
			continue
		}
		if stage != "" && event["stage"] != stage {
			continue
		}
		events = append(events, event)
		if len(events) > tail {
			events = events[len(events)-tail:]
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return map[string]any{"run_id": runID, "stage": stage, "count": len(events), "events": events}, nil
}

func queryTextIndex(brief map[string]any) map[string]string {
	out := map[string]string{}
	for _, qv := range asList(brief["queries"]) {
		q := asMap(qv)
		id, _ := q["id"].(string)
		text, _ := q["text"].(string)
		if id != "" {
			out[id] = text
		}
	}
	return out
}

func overlap(a, b []string) bool {
	seen := map[string]bool{}
	for _, x := range a {
		seen[x] = true
	}
	for _, x := range b {
		if seen[x] {
			return true
		}
	}
	return false
}

func appendUnique(items []string, item string) []string {
	for _, x := range items {
		if x == item {
			return items
		}
	}
	return append(items, item)
}

func intersectStrings(a, b []string) []string {
	want := map[string]bool{}
	for _, x := range b {
		want[x] = true
	}
	out := []string{}
	for _, x := range a {
		if want[x] {
			out = append(out, x)
		}
	}
	return out
}

func alnumLower(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func hostKey(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	host := strings.TrimPrefix(u.Hostname(), "www.")
	parts := strings.Split(host, ".")
	if len(parts) > 1 {
		parts = parts[:len(parts)-1]
	}
	return alnumLower(strings.Join(parts, ""))
}

func evidenceMatch(p map[string]any, name, key string) (bool, string) {
	quote, _ := p["quote"].(string)
	rawURL, _ := p["url"].(string)
	if quote == "" || rawURL == "" {
		return false, ""
	}
	competitorKey := alnumLower(key)
	if competitorKey == "" {
		competitorKey = alnumLower(name)
	}
	host := hostKey(rawURL)
	if len(host) >= 4 && competitorKey != "" && (strings.Contains(host, competitorKey) || strings.Contains(competitorKey, host)) {
		return true, "domain"
	}
	fullName := alnumLower(name)
	if len(fullName) >= 4 && strings.Contains(alnumLower(quote), fullName) {
		return true, "quote"
	}
	return false, ""
}

func competitorEvidence(gap map[string]any, name, key string) []any {
	out := []any{}
	for _, pv := range asList(gap["provenance"]) {
		p := asMap(pv)
		if kind, _ := p["source_kind"].(string); kind == "live_page" {
			continue
		}
		matched, by := evidenceMatch(p, name, key)
		if !matched {
			continue
		}
		item := pick(p, "url", "quote", "source_kind", "fetched_at")
		item["matched_by"] = by
		out = append(out, item)
	}
	return out
}

type competitorGapLink struct {
	id         string
	gap        map[string]any
	queries    []string
	wonQueries []string
	actions    []map[string]any
}

func linkedCompetitorGaps(diagnosis map[string]any, won []string) []competitorGapLink {
	links := []competitorGapLink{}
	actions := asList(diagnosis["actions"])
	for i, gv := range asList(diagnosis["gaps"]) {
		gap := asMap(gv)
		gapQueries := stringList(gap["query_ids"])
		wonQueries := intersectStrings(gapQueries, won)
		if len(wonQueries) == 0 {
			continue
		}
		link := competitorGapLink{
			id:         fmt.Sprintf("gap-%d", i+1),
			gap:        gap,
			queries:    gapQueries,
			wonQueries: wonQueries,
		}
		for _, av := range actions {
			action := asMap(av)
			if overlap(stringList(action["query_ids"]), wonQueries) {
				link.actions = append(link.actions, action)
			}
		}
		links = append(links, link)
	}
	return links
}

func actionInstruction(action map[string]any) map[string]any {
	return pick(action, "id", "kind", "title", "target_url", "outline", "facts_needed")
}

func competitorRate(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	default:
		return 0
	}
}

func competitorsRead(root, runID, name string) (map[string]any, error) {
	visibility, err := readRunJSON(root, runID, "visibility.json")
	if err != nil {
		return nil, err
	}
	diagnosis, err := readRunJSON(root, runID, "diagnosis.json")
	if err != nil {
		return nil, err
	}
	brief, err := readRunJSONOptional(root, runID, "brief.json")
	if err != nil {
		return nil, err
	}
	queryText := queryTextIndex(brief)
	type rival struct {
		info    map[string]any
		name    string
		key     string
		queries []string
		links   []competitorGapLink
		summary map[string]any
	}
	rivals := []rival{}
	for _, cv := range asList(visibility["competitors"]) {
		c := asMap(cv)
		compName, _ := c["name"].(string)
		if compName == "" {
			continue
		}
		r := rival{info: c, name: compName, queries: []string{}}
		r.key, _ = c["key"].(string)
		for _, qv := range asList(visibility["per_query"]) {
			q := asMap(qv)
			qid, _ := q["query_id"].(string)
			for _, tv := range asList(q["top_competitors"]) {
				top := asMap(tv)
				topName, _ := top["name"].(string)
				if strings.EqualFold(topName, compName) {
					r.queries = appendUnique(r.queries, qid)
				}
			}
		}
		r.links = linkedCompetitorGaps(diagnosis, r.queries)
		rivals = append(rivals, r)
	}
	sort.SliceStable(rivals, func(i, j int) bool {
		ri, rj := competitorRate(rivals[i].info["rate"]), competitorRate(rivals[j].info["rate"])
		if ri == rj {
			return rivals[i].name < rivals[j].name
		}
		return ri > rj
	})

	known := []string{}
	summaries := []any{}
	var selected *rival
	for i := range rivals {
		r := &rivals[i]
		known = append(known, r.name)
		gapIDs := []string{}
		actionIDs := []string{}
		for _, link := range r.links {
			gapIDs = appendUnique(gapIDs, link.id)
			for _, action := range link.actions {
				if id, ok := action["id"].(string); ok {
					actionIDs = appendUnique(actionIDs, id)
				}
			}
		}
		r.summary = map[string]any{
			"name":        r.name,
			"rate":        r.info["rate"],
			"engines":     r.info["engines"],
			"queries_won": r.queries,
			"gaps":        gapIDs,
			"actions":     actionIDs,
		}
		summaries = append(summaries, r.summary)
		if name != "" && strings.EqualFold(name, r.name) {
			selected = r
		}
	}
	if name == "" {
		return map[string]any{"run_id": runID, "count": len(summaries), "competitors": summaries}, nil
	}
	if selected == nil {
		return map[string]any{"error": "unknown_competitor", "name": name, "known_names": known}, nil
	}

	queries := []any{}
	for _, qid := range selected.queries {
		q := map[string]any{
			"query_id": qid,
			"query":    queryText[qid],
			"gaps":     []any{},
		}
		gapViews := []any{}
		for _, link := range selected.links {
			matchedQuery := false
			for _, gapQuery := range link.queries {
				if gapQuery == qid {
					matchedQuery = true
					break
				}
			}
			if !matchedQuery {
				continue
			}
			actionViews := []any{}
			for _, action := range link.actions {
				if !overlap(stringList(action["query_ids"]), []string{qid}) {
					continue
				}
				actionViews = append(actionViews, actionInstruction(action))
			}
			gapViews = append(gapViews, map[string]any{
				"gap":               link.id,
				"coverage":          link.gap["coverage"],
				"target_page_url":   link.gap["target_page_url"],
				"missing_on_target": link.gap["missing_on_target"],
				"evidence":          competitorEvidence(link.gap, selected.name, selected.key),
				"actions":           actionViews,
			})
		}
		q["gaps"] = gapViews
		queries = append(queries, q)
	}
	out := map[string]any{
		"run_id":  runID,
		"name":    selected.name,
		"rate":    selected.info["rate"],
		"engines": selected.info["engines"],
		"queries": queries,
	}
	out["queries_won"] = selected.summary["queries_won"]
	out["gaps"] = selected.summary["gaps"]
	out["actions"] = selected.summary["actions"]
	return out, nil
}

func visibilityResult(m map[string]any, section string) (map[string]any, error) {
	if section == "" {
		return pick(m, "per_engine", "per_query", "overall", "competitors", "cited_domains", "cost_usd"), nil
	}
	if section != "per_query" {
		return nil, fmt.Errorf("unknown visibility section %q", section)
	}
	return map[string]any{"section": "per_query", "items": m["per_query"]}, nil
}

func diagnosisSummary(root, runID string, m map[string]any) map[string]any {
	actions := []any{}
	questionsTotal, questionsOpen := interviewFacts(root, runID)
	statuses := fixStatuses(root, runID)
	for _, av := range asList(m["actions"]) {
		a := asMap(av)
		id, _ := a["id"].(string)
		actions = append(actions, map[string]any{
			"id":                 id,
			"job":                a["job"],
			"kind":               a["kind"],
			"priority":           a["priority"],
			"expected_effect":    a["expected_effect"],
			"facts_needed_count": len(asList(a["facts_needed"])),
			"questions_total":    questionsTotal[id],
			"questions_open":     questionsOpen[id],
			"status":             statuses[id],
		})
	}
	gaps := []any{}
	for i, gv := range asList(m["gaps"]) {
		g := asMap(gv)
		gaps = append(gaps, map[string]any{
			"gap":             fmt.Sprintf("gap-%d", i+1),
			"query_ids":       g["query_ids"],
			"job":             g["job"],
			"coverage":        g["coverage"],
			"target_page_url": g["target_page_url"],
		})
	}
	sections := []any{}
	for _, name := range []string{"actions", "gaps", "crawlability", "sources", "query_summary", "crawl_details"} {
		if v, ok := m[name]; ok {
			sections = append(sections, map[string]any{"name": name, "bytes": jsonBytes(v)})
		}
	}
	return map[string]any{
		"run_id":       runID,
		"crawlability": m["crawlability"],
		"action_count": len(asList(m["actions"])),
		"gap_count":    len(asList(m["gaps"])),
		"actions":      actions,
		"gaps":         gaps,
		"sections":     sections,
	}
}

func diagnosisByID(m map[string]any, id string) (map[string]any, error) {
	canonical, _ := json.Marshal(m)
	sum := sha256.Sum256(canonical)
	sha := hex.EncodeToString(sum[:])
	if strings.HasPrefix(id, "act-") {
		for _, av := range asList(m["actions"]) {
			a := asMap(av)
			if a["id"] == id {
				return map[string]any{"id": id, "action": a, "diagnosis_sha256": sha}, nil
			}
		}
		return nil, fmt.Errorf("action %s not found", id)
	}
	if strings.HasPrefix(id, "gap-") {
		n, err := strconv.Atoi(strings.TrimPrefix(id, "gap-"))
		if err != nil || n < 1 || n > len(asList(m["gaps"])) {
			return nil, fmt.Errorf("gap %s not found", id)
		}
		return map[string]any{"id": id, "gap_index": n, "gap": asList(m["gaps"])[n-1], "diagnosis_sha256": sha}, nil
	}
	return nil, fmt.Errorf("id must look like act-NN or gap-N")
}

func diagnosisSection(m map[string]any, section string, offset, limit int) (map[string]any, error) {
	valid := map[string]bool{"actions": true, "gaps": true, "crawlability": true, "sources": true, "query_summary": true, "crawl_details": true}
	if !valid[section] {
		return nil, fmt.Errorf("unknown section %q", section)
	}
	v, ok := m[section]
	if !ok {
		return nil, fmt.Errorf("section %s not present", section)
	}
	out := map[string]any{"section": section}
	if items := asList(v); items != nil {
		if limit == 0 {
			limit = defaultPageLimit
		}
		if limit > 100 {
			limit = 100
		}
		page, next, err := pageList(items, offset, limit)
		if err != nil {
			return nil, err
		}
		out["offset"] = offset
		out["limit"] = limit
		out["total"] = len(items)
		out["count"] = len(page)
		out["items"] = page
		if next < len(items) {
			out["next_offset"] = next
		}
	} else {
		out["value"] = v
	}
	return out, nil
}

func humanizeStatus(d map[string]any) any {
	if h := asMap(d["humanize"]); h != nil {
		return h["status"]
	}
	return d["humanize_status"]
}

func fixesSummary(runID string, m map[string]any) map[string]any {
	drafts := []any{}
	for _, dv := range asList(m["drafts"]) {
		d := asMap(dv)
		drafts = append(drafts, map[string]any{
			"action_id":         d["action_id"],
			"title":             d["title"],
			"kind":              d["kind"],
			"status":            d["status"],
			"unverified_count":  d["unverified_count"],
			"claims":            len(asList(d["claims"])),
			"removed_claims":    len(asList(d["removed_claims"])),
			"questions":         d["questions"],
			"interview_pending": d["interview_pending"],
			"humanize_status":   humanizeStatus(d),
			"approval":          d["approval"],
			"sha256":            d["sha256"],
			"checked_at":        d["checked_at"],
			"checker":           d["checker"],
			"cost_usd":          d["cost_usd"],
		})
	}
	return map[string]any{
		"run_id":       runID,
		"generated_at": m["generated_at"],
		"summary":      m["summary"],
		"drafts":       drafts,
	}
}

func safeRunPath(root, runID, rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) {
		return "", fmt.Errorf("invalid run file path %q", rel)
	}
	clean := filepath.Clean(rel)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("run file path escapes the run: %q", rel)
	}
	return filepath.Join(root, "runs", runID, clean), nil
}

func claimView(c map[string]any) map[string]any {
	return copyKeys(c, "text", "verified", "verdict", "check_note", "provenance")
}

func draftPart(root, runID, actionID, part string, offset, limit int) (map[string]any, error) {
	if actionID == "" {
		return nil, fmt.Errorf("action_id is required")
	}
	if part == "" {
		part = "markdown"
	}
	fixes, err := readRunJSON(root, runID, "fixes.json")
	if err != nil {
		return nil, err
	}
	var draft map[string]any
	for _, dv := range asList(fixes["drafts"]) {
		d := asMap(dv)
		if d["action_id"] == actionID {
			draft = d
			break
		}
	}
	if draft == nil {
		return nil, fmt.Errorf("draft for action %s not found", actionID)
	}
	out := map[string]any{"run_id": runID, "action_id": actionID, "part": part, "status": draft["status"], "sha256": draft["sha256"]}
	switch part {
	case "claims", "removed":
		key := "claims"
		if part == "removed" {
			key = "removed_claims"
		}
		items := asList(draft[key])
		if limit == 0 {
			limit = defaultPageLimit
		}
		if limit > 100 {
			limit = 100
		}
		page, next, err := pageList(items, offset, limit)
		if err != nil {
			return nil, err
		}
		views := []any{}
		for _, item := range page {
			views = append(views, claimView(asMap(item)))
		}
		out["offset"] = offset
		out["limit"] = limit
		out["total"] = len(items)
		out["count"] = len(views)
		out["items"] = views
		if next < len(items) {
			out["next_offset"] = next
		}
	case "markdown", "review":
		key := "path"
		if part == "review" {
			key = "review_path"
		}
		rel, _ := draft[key].(string)
		path, err := safeRunPath(root, runID, rel)
		if err != nil {
			return nil, err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("%s not available for action %s", part, actionID)
		}
		content, next, total, err := pageText(string(b), offset, limit)
		if err != nil {
			return nil, err
		}
		out["path"] = rel
		out["offset"] = offset
		out["total_lines"] = total
		out["content"] = content
		if next < total {
			out["next_offset"] = next
		}
	default:
		return nil, fmt.Errorf("part must be markdown, claims, removed or review")
	}
	return out, nil
}
