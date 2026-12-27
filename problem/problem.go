// Package problem refuses a request with the RFC 9457 problem the mayi specification
// defines for a refusal's reason.
package problem

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/shutthegoatup/mayi"
)

// TypePrefix starts the type of every mayi problem. The reason follows it.
const TypePrefix = "https://shutthegoatup.com/mayi/problems/"

var titles = map[mayi.Reason]string{
	mayi.ReasonPermission:  "Not permitted",
	mayi.ReasonScope:       "Not in the token's scope",
	mayi.ReasonStanding:    "Billing standing does not allow this",
	mayi.ReasonEntitlement: "Not included in the plan",
	mayi.ReasonQuota:       "Limit reached",
}

// ErrNotRefused means the decision is not a refusal, so there is no problem for it.
var ErrNotRefused = errors.New("problem: the decision is not a refusal")

// Problem is the problem for a refusal. Detail is the app's own sentence about it; mayi
// writes none.
type Problem struct {
	Decision mayi.Decision
	Detail   string
}

// MarshalJSON returns the problem: its type and title, status 403, the Detail if there is
// one, and the facts of the reason. It fails with [ErrNotRefused] for a decision that is
// allowed or has no answer.
func (p Problem) MarshalJSON() ([]byte, error) {
	// Only a refusal has a reason.
	title, ok := titles[p.Decision.Reason()]
	if !ok {
		return nil, ErrNotRefused
	}
	type scope struct {
		Required string `json:"required"`
	}
	type standing struct {
		Stage string `json:"stage"`
	}
	type entitlement struct {
		Feature string `json:"feature"`
	}
	body := struct {
		Type        string       `json:"type"`
		Title       string       `json:"title"`
		Status      int          `json:"status"`
		Detail      string       `json:"detail,omitempty"`
		Scope       *scope       `json:"scope,omitempty"`
		Standing    *standing    `json:"standing,omitempty"`
		Entitlement *entitlement `json:"entitlement,omitempty"`
		Quota       *mayi.Quota  `json:"quota,omitempty"`
	}{Type: TypePrefix + string(p.Decision.Reason()), Title: title, Status: http.StatusForbidden, Detail: p.Detail}
	switch p.Decision.Reason() {
	case mayi.ReasonScope:
		body.Scope = &scope{p.Decision.Scope()}
	case mayi.ReasonStanding:
		body.Standing = &standing{p.Decision.Stage()}
	case mayi.ReasonEntitlement:
		body.Entitlement = &entitlement{p.Decision.Feature()}
	case mayi.ReasonQuota:
		quota := p.Decision.Quota()
		body.Quota = &quota
	}
	return json.Marshal(body)
}

// Challenge is the WWW-Authenticate that tells an OAuth client which scope to ask for (RFC
// 6750, section 3.1), and empty unless the reason is [mayi.ReasonScope]. [Problem.ServeHTTP]
// sends it; this is for an app that writes its responses itself.
func Challenge(d mayi.Decision) string {
	if d.Scope() == "" {
		return ""
	}
	// A declared scope has no character that a quoted string escapes.
	return `Bearer error="insufficient_scope", scope="` + d.Scope() + `"`
}

// ServeHTTP writes the problem with status 403, and a refusal for a scope with the challenge
// that tells an OAuth client which to ask for, unless w has a WWW-Authenticate already. A decision that is not a refusal gets a
// plain 500 instead: no answer must not read as "no", and an allowed request has no
// business here.
func (p Problem) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	status := http.StatusForbidden
	body, err := json.Marshal(p)
	if err != nil {
		status = http.StatusInternalServerError
		body = []byte(`{"type":"about:blank","title":"Internal Server Error","status":500}`)
	}
	if challenge := Challenge(p.Decision); challenge != "" && w.Header().Get("WWW-Authenticate") == "" {
		w.Header().Set("WWW-Authenticate", challenge)
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// Write refuses the request with the problem for d. Call it for every decision that is
// not allowed: a refusal is written as its problem and no answer as a 500, so that a
// request is served only on a yes.
func Write(w http.ResponseWriter, d mayi.Decision) {
	Problem{Decision: d}.ServeHTTP(w, nil)
}
