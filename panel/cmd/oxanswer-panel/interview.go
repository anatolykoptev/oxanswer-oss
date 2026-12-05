package main

import (
	"net/url"
	"sort"
	"strings"
)

func answerFor(r *Run, qid string) Answer {
	for _, a := range r.Answers {
		if a.QuestionID == qid {
			return a
		}
	}
	return Answer{}
}

// orderedQuestions lists the questions that block a draft first, then the rest,
// each group in the order the interview stage wrote them.
func orderedQuestions(r *Run) []Question {
	qs := append([]Question(nil), r.Questions...)
	sort.SliceStable(qs, func(i, j int) bool { return qs[i].Blocks && !qs[j].Blocks })
	return qs
}

type interviewCounts struct {
	Answered, Total, Blocking int
	// Unblocked is the number of drafts the saved answers feed.
	Unblocked int
}

func countInterview(r *Run) interviewCounts {
	c := interviewCounts{Total: len(r.Questions)}
	drafts := map[string]bool{}
	for _, q := range r.Questions {
		if q.Blocks {
			c.Blocking++
		}
		if answerFor(r, q.ID).Answer != "" {
			c.Answered++
			for _, a := range q.ActionIDs {
				drafts[a] = true
			}
		}
	}
	c.Unblocked = len(drafts)
	return c
}

// draftTitle resolves an action id to the fix title shown in "Unblocks".
func draftTitle(r *Run, actionID string) string {
	for _, d := range r.Fixes.Drafts {
		if d.ActionID == actionID {
			return d.Title
		}
	}
	return actionID
}

func hostOf(u string) string {
	if p, err := url.Parse(u); err == nil && p.Host != "" {
		return strings.TrimPrefix(p.Host, "www.")
	}
	return u
}

// answerHint is the placeholder: the shape of an answer, never a made-up fact.
func answerHint(q Question) string {
	if q.AnswerKind == "number" {
		return "A figure with its unit, and what it covers"
	}
	return "The fact, in the expert's own words"
}
