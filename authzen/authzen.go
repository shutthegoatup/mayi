// Package authzen serves a mayi checker over the OpenID AuthZEN Authorization API 1.0:
// the Access Evaluation and Access Evaluations endpoints, and the metadata document.
//
//	az := authzen.NewServer(may, authzen.Session(person))
//	mux.Handle("POST /access/v1/evaluation", az.Evaluation())
//	mux.Handle("POST /access/v1/evaluations", az.Evaluations())
//
// The API is AuthZEN's, unchanged. What mayi adds is in the answers: a refusal carries its
// reason and facts in context, and a check that cannot be answered carries an error there.
//
// A request's X-Request-ID is returned on every response this package writes. A response
// written before it, such as a 401 from the app's own authentication, is the app's to mark.
package authzen

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"github.com/shutthegoatup/mayi"
)

const (
	// DefaultMaxBody is the largest request body a server reads, in bytes.
	DefaultMaxBody = 1 << 20
	// DefaultMaxEvaluations is the most checks a server answers in one request. A client
	// with more to ask sends several requests.
	DefaultMaxEvaluations = 100
)

// Caller is who a request may ask about. [Session] and [Trusted] make one; the zero
// Caller is neither, and [NewServer] refuses it.
type Caller struct {
	person  func(*http.Request) (mayi.Subject, bool)
	trusted bool
}

// Session is for a server that a person's own browser or app calls. The person is the one
// the function finds in the request's authenticated session, and never the one the
// request names: a request about anyone else is refused with 403, as is one with no
// person at all. Authenticate before this handler if such a caller should see a 401.
func Session(person func(*http.Request) (mayi.Subject, bool)) Caller {
	if person == nil {
		panic("authzen: Session needs the function that finds the session's person")
	}
	return Caller{person: person}
}

// Trusted is for a server that only trusted services call, as AuthZEN assumes: it answers
// about whichever subject the request names. Never mount it where a browser can reach it,
// and authenticate the caller first.
func Trusted() Caller { return Caller{trusted: true} }

// Server serves a [mayi.Checker] over AuthZEN.
type Server struct {
	checker        *mayi.Checker
	caller         Caller
	maxBody        int64
	maxEvaluations int
	log            *slog.Logger
	fail           func(w http.ResponseWriter, r *http.Request, status int, message string)
}

// Option changes how a [Server] protects itself or reports.
type Option func(*Server)

// MaxBody sets the largest request body the server reads, in bytes. A larger one is
// answered 413.
func MaxBody(bytes int64) Option { return func(s *Server) { s.maxBody = bytes } }

// MaxEvaluations sets the most checks the server answers in one request. A request with
// more is answered 413.
func MaxEvaluations(n int) Option { return func(s *Server) { s.maxEvaluations = n } }

// Logger sets where the server reports the checks its sources left without an answer.
// The reason never goes to the client. The default is [slog.Default].
func Logger(l *slog.Logger) Option { return func(s *Server) { s.log = l } }

// OnError sets how the server answers a request it cannot take, such as one with a
// malformed body or about someone else, for an app whose errors have a form of their own.
// The function writes the whole response with the status given. The default writes the
// message as plain text. A check's refusal is an answer, and never comes here.
func OnError(write func(w http.ResponseWriter, r *http.Request, status int, message string)) Option {
	return func(s *Server) { s.fail = write }
}

// NewServer makes a server for the checker. It panics unless the caller is one that
// [Session] or [Trusted] made.
func NewServer(checker *mayi.Checker, caller Caller, opts ...Option) *Server {
	if checker == nil {
		panic("authzen: a server needs a checker")
	}
	if caller.person == nil && !caller.trusted {
		panic("authzen: a server needs to know who may ask: Session or Trusted")
	}
	s := &Server{checker: checker, caller: caller, maxBody: DefaultMaxBody, maxEvaluations: DefaultMaxEvaluations, fail: failAsText}
	for _, opt := range opts {
		opt(s)
	}
	if s.maxBody <= 0 || s.maxEvaluations <= 0 {
		panic("authzen: a server's limits are above zero")
	}
	if s.fail == nil {
		panic("authzen: OnError needs the function that writes the answer")
	}
	return s
}

// Evaluation answers one check: AuthZEN's Access Evaluation API, at /access/v1/evaluation
// by default.
func (s *Server) Evaluation() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.serve(w, r, false) })
}

// Evaluations answers several checks, in the order asked: AuthZEN's Access Evaluations
// API, at /access/v1/evaluations by default. It supports the default semantic,
// execute_all, and answers 400 to any other.
func (s *Server) Evaluations() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.serve(w, r, true) })
}

// fail answers with an error message string, as AuthZEN's error responses are.
func failAsText(w http.ResponseWriter, _ *http.Request, status int, message string) {
	http.Error(w, message, status)
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request, batch bool) {
	if id := r.Header.Get("X-Request-ID"); id != "" {
		w.Header().Set("X-Request-ID", id)
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		s.fail(w, r, http.StatusMethodNotAllowed, "the method must be POST")
		return
	}
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		s.fail(w, r, http.StatusUnsupportedMediaType, "the Content-Type must be application/json")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, s.maxBody))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			s.fail(w, r, http.StatusRequestEntityTooLarge, "the request body is too large")
			return
		}
		s.fail(w, r, http.StatusBadRequest, "the request body could not be read")
		return
	}
	req, err := parse(body, batch, s.maxEvaluations)
	if errors.Is(err, errTooMany) {
		s.fail(w, r, http.StatusRequestEntityTooLarge, err.Error())
		return
	}
	if err != nil {
		s.fail(w, r, http.StatusBadRequest, err.Error())
		return
	}

	if !s.caller.trusted {
		person, ok := s.caller.person(r)
		if !ok {
			s.fail(w, r, http.StatusForbidden, "there is no authenticated person to ask for")
			return
		}
		for _, subject := range req.subjects {
			if subject != person {
				s.fail(w, r, http.StatusForbidden, "a request may ask only about the authenticated person")
				return
			}
		}
	}

	decisions := s.decide(r, req.checks)
	var answer any = struct {
		Evaluations []mayi.Decision `json:"evaluations"`
	}{decisions}
	if req.single {
		answer = decisions[0]
	}
	out, err := json.Marshal(answer)
	if err != nil {
		s.fail(w, r, http.StatusInternalServerError, "the answer could not be written")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(out)
}

// decide answers the checks the checker can be asked and leaves the rest without an
// answer. A check it cannot be asked (an action that is not in the catalogue, or on
// another type of resource, or about nobody) is the client's mistake and is not reported;
// a source that failed is.
func (s *Server) decide(r *http.Request, checks []check) []mayi.Decision {
	decisions := make([]mayi.Decision, len(checks))
	var queries []mayi.Query
	var asked []int
	for i, c := range checks {
		action, ok := s.checker.Catalogue().Lookup(c.action)
		if !ok || action.Resource() != c.resource.Type || c.subject.Type == "" || c.subject.ID == "" {
			continue
		}
		queries = append(queries, mayi.Query{Subject: c.subject, Action: action, Resource: c.resource})
		asked = append(asked, i)
	}
	answers, err := s.checker.CheckAll(r.Context(), queries)
	// A client that has gone away fails every source, and that is not a source failing.
	if err != nil && !errors.Is(r.Context().Err(), context.Canceled) {
		log := s.log
		if log == nil {
			log = slog.Default()
		}
		log.ErrorContext(r.Context(), "mayi: checks were left without an answer", "error", err)
	}
	for n, i := range asked {
		decisions[i] = answers[n]
	}
	return decisions
}

// Metadata serves the Policy Decision Point metadata document for a decision point whose
// identifier is base, with its endpoints at AuthZEN's default paths under base. Mount it
// at /.well-known/authzen-configuration, followed by the path of base if it has one.
//
// It panics unless base is an https URL with no query or fragment, as AuthZEN requires of
// the identifier.
func Metadata(base string) http.Handler {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Host == "" || strings.ContainsAny(base, "?#") {
		panic("authzen: the decision point's identifier is an https URL with no query or fragment")
	}
	root := strings.TrimSuffix(base, "/")
	document, err := json.Marshal(struct {
		PolicyDecisionPoint string `json:"policy_decision_point"`
		Evaluation          string `json:"access_evaluation_endpoint"`
		Evaluations         string `json:"access_evaluations_endpoint"`
	}{base, root + "/access/v1/evaluation", root + "/access/v1/evaluations"})
	if err != nil {
		panic(err)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			failAsText(w, r, http.StatusMethodNotAllowed, "the method must be GET")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "max-age=3600")
		_, _ = w.Write(document)
	})
}
