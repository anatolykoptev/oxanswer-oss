package main

import (
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/anatolykoptev/go-panel/render"
)

// RenderDraft renders a draft's markdown to HTML with go-panel's goldmark
// (safe mode: raw HTML in the draft is dropped) and marks every sentence the
// fact check looked at: <mark class="ok"> (verified) or <del class="bad"> (a
// claim in it was removed), each followed by a link to its claim in the rail
// (#c-N). Sentences are numbered the way the fix stage numbers them
// (claim.sentence_idx): per content line, split after . ! ? before a capital,
// $, [, ( or quote; headings, rules and code are not sentences.
//
// The marks cross goldmark as text tokens (⟦S12⟧ ... ⟦E12⟧) put around each
// sentence in the markdown, then become tags in the rendered HTML. Brackets
// are punctuation, so emphasis such as **Price.** next to a token still parses.
func RenderDraft(md string, claims []Claim) string {
	type mark struct {
		ok    bool
		claim int    // index of the first claim on the sentence, the link target
		tip   string // its verification line, shown on hover
	}
	marks := map[int]mark{}
	for i, c := range claims {
		if c.SentenceIdx == nil || *c.SentenceIdx < 0 {
			continue
		}
		m, seen := marks[*c.SentenceIdx]
		if !seen {
			lead, text := verifyMark(c)
			m = mark{ok: true, claim: i, tip: lead + ": " + text}
		}
		if !c.Verified {
			m.ok = false
		}
		marks[*c.SentenceIdx] = m
	}

	idx := 0
	wrap := func(body string) string {
		var b strings.Builder
		for _, seg := range splitSentences(body) {
			t := strings.TrimSpace(seg)
			if len(t) < 4 {
				b.WriteString(seg + " ")
				continue
			}
			if _, ok := marks[idx]; ok {
				n := strconv.Itoa(idx)
				b.WriteString("⟦S" + n + "⟧" + t + "⟦E" + n + "⟧ ")
			} else {
				b.WriteString(t + " ")
			}
			idx++
		}
		return strings.TrimSpace(b.String())
	}

	var out []string
	inCode := false
	for _, raw := range strings.Split(md, "\n") {
		s := strings.TrimSpace(raw)
		lead := raw[:len(raw)-len(strings.TrimLeft(raw, " \t"))]
		switch {
		case strings.HasPrefix(s, "```"):
			inCode = !inCode
			out = append(out, raw)
		case inCode, s == "", strings.HasPrefix(s, "#"), strings.HasPrefix(s, "---"):
			out = append(out, raw)
		case strings.HasPrefix(s, "<!--"):
			// a comment line is not a sentence and goldmark would print a stub for it
		case bulletRE.MatchString(s):
			m := bulletRE.FindString(s)
			out = append(out, lead+m+wrap(s[len(m):]))
		case strings.HasPrefix(s, ">"):
			out = append(out, lead+"> "+wrap(strings.TrimSpace(s[1:])))
		default:
			out = append(out, lead+wrap(s))
		}
	}

	body := string(render.Markdown(strings.Join(out, "\n")))
	return tokenRE.ReplaceAllStringFunc(body, func(tok string) string {
		g := tokenRE.FindStringSubmatch(tok)
		n, _ := strconv.Atoi(g[2])
		m := marks[n]
		switch {
		case g[1] == "S" && m.ok:
			return `<mark class="ok" id="s-` + g[2] + `">`
		case g[1] == "S":
			return `<del class="bad" id="s-` + g[2] + `">`
		}
		tag := "mark"
		if !m.ok {
			tag = "del"
		}
		return "</" + tag + `><sup><a class="fx-cl" href="#c-` + strconv.Itoa(m.claim) + `" title="` + html.EscapeString(m.tip) + `">` + strconv.Itoa(m.claim+1) + `</a></sup>`
	})
}

var (
	bulletRE = regexp.MustCompile(`^(?:[-*]\s+|\d+\.\s+)`)
	tokenRE  = regexp.MustCompile(`⟦([SE])(\d+)⟧`)
)

// splitSentences cuts after [.!?] + whitespace when the next rune is a capital,
// $, [, ( or a quote.
func splitSentences(s string) []string {
	rs := []rune(s)
	var out []string
	last := 0
	for i := 0; i < len(rs); i++ {
		if !unicode.IsSpace(rs[i]) || i == 0 || !strings.ContainsRune(".!?", rs[i-1]) {
			continue
		}
		j := i
		for j < len(rs) && unicode.IsSpace(rs[j]) {
			j++
		}
		if j < len(rs) && (unicode.IsUpper(rs[j]) || strings.ContainsRune("$[(\"'", rs[j])) {
			out = append(out, string(rs[last:i]))
			last = j
			i = j - 1
		}
	}
	return append(out, string(rs[last:]))
}
