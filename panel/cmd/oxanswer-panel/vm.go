package main

import "net/url"

// VM is everything one render needs. Err is keyed by the control that was
// pressed ("approve:act-01", "answer:q-01", "redraft"): the message prints next
// to that control.
type VM struct {
	Run       *Run
	Companies []Company
	Token     string
	By        string // the signed-in operator (from the session, never a form)
	Role      string // approver | viewer
	Err       map[string]string
	Redraft   RedraftState
	Base      string
	Page      string
	CBase     string
	Latest    bool
	History   []Check
	Prev      *Check
	PrevRun   *Run
	Query     string
	Filter    QueryFilter
	Added     []CompanyQuery // questions a person added for the next check (Queries page only)
	Intents   []string       // intents the company's list uses, the add form's choices
	Traffic   Traffic        // the AI traffic page's data (loaded only for that page)
	AIFeed    LiveFeed       // the Live page's live.json (loaded only for that page)
	AIInv     []invPage      // the run's site inventory (loaded only for the Live page)
	// Params: the raw query string, so a page reads its own parameters (f, e, ...).
	Params url.Values
}
