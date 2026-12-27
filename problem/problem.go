// Package problem refuses a request with the RFC 9457 problem the mayi specification
// defines for a refusal's reason.
package problem

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/shutthegoatup/mayi"
)

// TypePrefix starts the type of every problem the specification defines. The reason follows
// it. A reason of the app's own has a type of its own.
const TypePrefix = mayi.ProblemTypePrefix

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
	d := p.Decision
	if !d.Refused() {
		return nil, ErrNotRefused
	}
	typ, title := d.Problem()
	body, err := json.Marshal(struct {
		Type   string `json:"type"`
		Title  string `json:"title"`
		Status int    `json:"status"`
		Detail string `json:"detail,omitempty"`
	}{typ, title, http.StatusForbidden, p.Detail})
	if err != nil || d.Facts() == nil {
		return body, err
	}
	facts, err := json.Marshal(d.Facts())
	if err != nil {
		return nil, err
	}
	return fmt.Appendf(body[:len(body)-1], ",%q:%s}", string(d.Reason()), facts), nil
}

// ServeHTTP writes the problem with status 403, and a refusal for a scope with the challenge
// that tells an OAuth client which to ask for. A decision that is not a refusal gets a
// plain 500 instead: no answer must not read as "no", and an allowed request has no
// business here.
func (p Problem) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	status := http.StatusForbidden
	body, err := json.Marshal(p)
	if err != nil {
		status = http.StatusInternalServerError
		body = []byte(`{"type":"about:blank","title":"Internal Server Error","status":500}`)
	}
	if scope := p.Decision.Scope(); scope != "" && err == nil {
		// A declared scope has no character that a quoted string escapes.
		w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_scope", scope="`+scope+`"`)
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
