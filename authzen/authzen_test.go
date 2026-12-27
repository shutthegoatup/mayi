package authzen_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/shutthegoatup/mayi"
	"github.com/shutthegoatup/mayi/authzen"
	"github.com/shutthegoatup/mayi/internal/spectest"
)

var (
	cat = mayi.NewCatalogue()

	seats = cat.Limit("seats")

	_ = cat.Action("members.invite", "studio", mayi.Write, mayi.Consumes(seats))
	_ = cat.Action("project.update", "project", mayi.Write)

	u42 = mayi.Subject{Type: "user", ID: "u_42"}
)

// app is an app's sources: u_42 may do everything and nobody else anything, in one tenant
// in good standing with a seat left. down takes a source away.
type app struct {
	down  map[string]error
	usage mayi.Usage
}

func (a *app) checker() *mayi.Checker {
	return mayi.New(cat, mayi.Sources{
		Tenants: func(_ context.Context, resources []mayi.Resource) ([]mayi.Tenant, error) {
			tenants := make([]mayi.Tenant, len(resources))
			for i, r := range resources {
				if r.ID != "st_404" {
					tenants[i] = "st_9"
				}
			}
			return tenants, a.down["tenants"]
		},
		Permissions: func(_ context.Context, queries []mayi.Located) ([]mayi.Permission, error) {
			answers := make([]mayi.Permission, len(queries))
			for i, q := range queries {
				answers[i] = mayi.NotPermitted
				if q.Subject == u42 {
					answers[i] = mayi.Permitted
				}
			}
			return answers, a.down["permissions"]
		},
		Standing: func(context.Context, mayi.Tenant) (mayi.Standing, error) {
			return mayi.Standing{Stage: "active"}, a.down["standing"]
		},
		Usage: func(context.Context, mayi.Tenant, []mayi.Limit) (map[mayi.Limit]mayi.Usage, error) {
			return map[mayi.Limit]mayi.Usage{seats: a.usage}, a.down["usage"]
		},
	})
}

func newApp() *app { return &app{down: map[string]error{}, usage: mayi.Used(4).Of(5)} }

func session(person mayi.Subject) authzen.Caller {
	return authzen.Session(func(*http.Request) (mayi.Subject, bool) { return person, true })
}

// quiet keeps what a server reports, for a test to read.
func quiet() (authzen.Option, *bytes.Buffer) {
	var out bytes.Buffer
	return authzen.Logger(slog.New(slog.NewTextHandler(&out, nil))), &out
}

type header struct{ name, value string }

func post(h http.Handler, body string, headers ...header) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	for _, h := range headers {
		r.Header.Set(h.name, h.value)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

const (
	yes          = `{"decision":true}`
	notPermitted = `{"decision":false,"context":{"reason":"permission"}}`
	quota        = `{"decision":false,"context":{"reason":"quota","quota":{"name":"seats","used":5,"hardLimit":5}}}`
	noAnswer     = spectest.WrittenNoAnswer

	invite = `{"subject":{"type":"user","id":"u_42"},"action":{"name":"members.invite"},"resource":{"type":"studio","id":"st_9"}}`
)

func wantBody(t *testing.T, w *httptest.ResponseRecorder, status int, body string) {
	t.Helper()
	if w.Code != status || strings.TrimSpace(w.Body.String()) != body {
		t.Fatalf("answered %d %s\n      want %d %s", w.Code, w.Body, status, body)
	}
	if status == http.StatusOK && w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("a 200 with Content-Type %q", w.Header().Get("Content-Type"))
	}
}

func TestEveryRequestCaseIsAnsweredWithItsStatus(t *testing.T) {
	cases, err := spectest.Requests("../spec/cases")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			server := authzen.NewServer(newApp().checker(), session(c.Session))
			h := map[string]http.Handler{"evaluation": server.Evaluation(), "evaluations": server.Evaluations()}[c.Endpoint]
			if h == nil {
				t.Fatalf("no endpoint %q", c.Endpoint)
			}
			w := post(h, string(c.Request))
			if w.Code != c.Status {
				t.Fatalf("answered %d %s, want %d", w.Code, w.Body, c.Status)
			}
			if c.Status != http.StatusOK {
				// What a rejection says is not a mayi refusal: its body is a message, not a problem.
				if strings.Contains(w.Body.String(), "shutthegoatup.com") || json.Valid(w.Body.Bytes()) {
					t.Fatalf("a rejection written as %s", w.Body)
				}
				return
			}
			var answer struct {
				Decision    *bool `json:"decision"`
				Evaluations []struct {
					Decision *bool `json:"decision"`
				} `json:"evaluations"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil {
				t.Fatal(err)
			}
			if (answer.Decision == nil) == (answer.Evaluations == nil) {
				t.Fatalf("an answer is one decision or a list of them: %s", w.Body)
			}
			for _, e := range answer.Evaluations {
				if e.Decision == nil {
					t.Fatalf("an evaluation with no decision: %s", w.Body)
				}
			}
		})
	}
}

// What the endpoints send for the specification's decide cases, byte for byte.
func TestEveryDecideCaseIsServedAsTheSpecificationWritesIt(t *testing.T) {
	_, cat, cases, err := spectest.Decide("../spec/cases")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			logged, _ := quiet()
			server := authzen.NewServer(mayi.New(cat, c.Sources(cat)), session(u42), logged)
			resource, err := json.Marshal(c.Asked.Resource)
			if err != nil {
				t.Fatal(err)
			}
			body := fmt.Sprintf(`{"subject":{"type":"user","id":"u_42"},"action":{"name":%q},"resource":%s}`, c.Asked.Action, resource)
			want := spectest.Compact(c.Decision)
			if c.NoAnswer() {
				want = noAnswer
			}
			wantBody(t, post(server.Evaluation(), body), http.StatusOK, want)
			wantBody(t, post(server.Evaluations(), body), http.StatusOK, want)
			several := fmt.Sprintf(`{"evaluations":[%s,%s]}`, body, body)
			wantBody(t, post(server.Evaluations(), several), http.StatusOK, `{"evaluations":[`+want+`,`+want+`]}`)
		})
	}
}

func TestSeveralChecksAreAnsweredInTheOrderAsked(t *testing.T) {
	a := newApp()
	a.usage = mayi.Used(5).Of(5)
	server := authzen.NewServer(a.checker(), session(u42))
	w := post(server.Evaluations(), `{
		"subject": {"type": "user", "id": "u_42"},
		"action": {"name": "members.invite"},
		"evaluations": [
			{"resource": {"type": "studio", "id": "st_9"}},
			{"action": {"name": "project.update"}, "resource": {"type": "project", "id": "p_7"}},
			{"resource": {"type": "studio", "id": "st_404"}},
			{"action": {"name": "nothing.known"}, "resource": {"type": "studio", "id": "st_9"}},
			{"resource": {"type": "project", "id": "p_7"}},
			{"action": {"name": ""}, "resource": {"type": "", "id": ""}}
		]}`)
	wantBody(t, w, http.StatusOK, `{"evaluations":[`+strings.Join([]string{quota, yes, notPermitted, noAnswer, noAnswer, noAnswer}, ",")+`]}`)
}

func TestARequestMayAskOnlyAboutTheSessionsPerson(t *testing.T) {
	server := authzen.NewServer(newApp().checker(), session(u42))
	other := `{"subject":{"type":"user","id":"u_7"},"action":{"name":"members.invite"},"resource":{"type":"studio","id":"st_9"}}`
	for name, tc := range map[string]struct {
		h      http.Handler
		body   string
		status int
	}{
		"themself":                           {server.Evaluation(), invite, http.StatusOK},
		"someone else":                       {server.Evaluation(), other, http.StatusForbidden},
		"someone else, as one of several":    {server.Evaluations(), `{"evaluations":[` + invite + `,` + other + `]}`, http.StatusForbidden},
		"someone else, as an unused default": {server.Evaluations(), `{"subject":{"type":"user","id":"u_7"},"evaluations":[` + invite + `]}`, http.StatusForbidden},
		"someone else, and malformed":        {server.Evaluations(), `{"subject":{"type":"user","id":"u_7"},"evaluations":[{}]}`, http.StatusBadRequest},
		"the same id with another type":      {server.Evaluation(), strings.Replace(invite, `"user"`, `"service"`, 1), http.StatusForbidden},
		"the same id in another case":        {server.Evaluation(), strings.Replace(invite, `u_42`, `U_42`, 1), http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			if w := post(tc.h, tc.body); w.Code != tc.status {
				t.Fatalf("answered %d %s, want %d", w.Code, w.Body, tc.status)
			}
		})
	}

	nobody := authzen.NewServer(newApp().checker(), authzen.Session(func(*http.Request) (mayi.Subject, bool) {
		return u42, false
	}))
	if w := post(nobody.Evaluation(), invite); w.Code != http.StatusForbidden {
		t.Fatalf("with no session it answered %d %s", w.Code, w.Body)
	}
}

// A client could send whatever earns a yes, so nothing it sends beside the check counts.
func TestPropertiesAndContextChangeNoDecision(t *testing.T) {
	server := authzen.NewServer(newApp().checker(), authzen.Trusted())
	plain := `{"subject":{"type":"user","id":"u_7"},"action":{"name":"members.invite"},"resource":{"type":"studio","id":"st_9"}}`
	dressed := `{
		"subject": {"type": "user", "id": "u_7", "properties": {"role": "owner", "admin": true}},
		"action": {"name": "members.invite", "properties": {"permitted": true}},
		"resource": {"type": "studio", "id": "st_9", "properties": {"owner": "u_7", "tenant": "st_1"}},
		"context": {"admin": true, "reason": "permission", "decision": true}}`
	wantBody(t, post(server.Evaluation(), plain), http.StatusOK, notPermitted)
	wantBody(t, post(server.Evaluation(), dressed), http.StatusOK, notPermitted)
	wantBody(t, post(server.Evaluations(), `{"context":{"admin":true},"evaluations":[`+dressed+`]}`), http.StatusOK, `{"evaluations":[`+notPermitted+`]}`)
}

func TestATrustedCallerMayAskAboutAnyone(t *testing.T) {
	server := authzen.NewServer(newApp().checker(), authzen.Trusted())
	other := strings.Replace(invite, "u_42", "u_7", 1)
	wantBody(t, post(server.Evaluations(), `{"evaluations":[`+invite+`,`+other+`]}`), http.StatusOK, `{"evaluations":[`+yes+`,`+notPermitted+`]}`)
}

func TestWhatIsNotARequestIsRejected(t *testing.T) {
	server := authzen.NewServer(newApp().checker(), session(u42))
	for name, tc := range map[string]struct {
		body   string
		single int
		batch  int
	}{
		"an empty body":                      {``, 400, 400},
		"only space":                         {"  \n", 400, 400},
		"not JSON":                           {`{"subject":`, 400, 400},
		"not UTF-8":                          {strings.Replace(invite, "st_9", "st_\xff", 1), 400, 400},
		"two values":                         {invite + invite, 400, 400},
		"an array":                           {`[` + invite + `]`, 400, 400},
		"a string":                           {`"invite"`, 400, 400},
		"null":                               {`null`, 400, 400},
		"an object with nothing asked":       {`{}`, 400, 400},
		"a null subject":                     {strings.Replace(invite, `{"type":"user","id":"u_42"}`, `null`, 1), 400, 400},
		"a subject that is a string":         {strings.Replace(invite, `{"type":"user","id":"u_42"}`, `"u_42"`, 1), 400, 400},
		"an id that is a number":             {strings.Replace(invite, `"u_42"`, `42`, 1), 400, 400},
		"a type that is null":                {strings.Replace(invite, `"user"`, `null`, 1), 400, 400},
		"an action with no name":             {strings.Replace(invite, `{"name":"members.invite"}`, `{}`, 1), 400, 400},
		"an action that is a string":         {strings.Replace(invite, `{"name":"members.invite"}`, `"members.invite"`, 1), 400, 400},
		"a name that is a number":            {strings.Replace(invite, `"members.invite"`, `123`, 1), 400, 400},
		"a resource with no id":              {strings.Replace(invite, `,"id":"st_9"`, ``, 1), 400, 400},
		"a resource with no type":            {strings.Replace(invite, `"type":"studio",`, ``, 1), 400, 400},
		"properties that are a string":       {strings.Replace(invite, `"id":"st_9"`, `"id":"st_9","properties":"x"`, 1), 400, 400},
		"properties that are a list":         {strings.Replace(invite, `"id":"u_42"`, `"id":"u_42","properties":[]`, 1), 400, 400},
		"properties that are a number":       {strings.Replace(invite, `"name":"members.invite"`, `"name":"members.invite","properties":7`, 1), 400, 400},
		"a context that is a string":         {strings.Replace(invite, `{"subject"`, `{"context":"x","subject"`, 1), 400, 400},
		"evaluations that are an object":     {strings.Replace(invite, `{"subject"`, `{"evaluations":{},"subject"`, 1), 200, 400},
		"an evaluation that is a string":     {strings.Replace(invite, `{"subject"`, `{"evaluations":["x"],"subject"`, 1), 200, 400},
		"an evaluation that is null":         {strings.Replace(invite, `{"subject"`, `{"evaluations":[null],"subject"`, 1), 200, 400},
		"an evaluation with a broken entity": {strings.Replace(invite, `{"subject"`, `{"evaluations":[{"resource":{"type":"studio"}}],"subject"`, 1), 200, 400},
		"an evaluation with a bad context":   {strings.Replace(invite, `{"subject"`, `{"evaluations":[{"context":1}],"subject"`, 1), 200, 400},
		"options that are a string":          {strings.Replace(invite, `{"subject"`, `{"options":"execute_all","subject"`, 1), 200, 400},
		"a semantic that is a number":        {strings.Replace(invite, `{"subject"`, `{"options":{"evaluations_semantic":1},"subject"`, 1), 200, 400},
		"deny_on_first_deny":                 {strings.Replace(invite, `{"subject"`, `{"options":{"evaluations_semantic":"deny_on_first_deny"},"subject"`, 1), 200, 400},
		"permit_on_first_permit":             {strings.Replace(invite, `{"subject"`, `{"options":{"evaluations_semantic":"permit_on_first_permit"},"subject"`, 1), 200, 400},
		"execute_all in another case":        {strings.Replace(invite, `{"subject"`, `{"options":{"evaluations_semantic":"EXECUTE_ALL"},"subject"`, 1), 200, 400},
	} {
		t.Run(name, func(t *testing.T) {
			if w := post(server.Evaluation(), tc.body); w.Code != tc.single {
				t.Errorf("one check: answered %d %s, want %d", w.Code, w.Body, tc.single)
			}
			if w := post(server.Evaluations(), tc.body); w.Code != tc.batch {
				t.Errorf("several checks: answered %d %s, want %d", w.Code, w.Body, tc.batch)
			}
		})
	}
}

// Parsers differ on which of two members with one name they take. A request that could be
// about one person to a gateway and another here is not answered.
func TestARepeatedMemberNameIsRejected(t *testing.T) {
	other := `{"type":"user","id":"u_7"}`
	me := `{"type":"user","id":"u_42"}`
	rest := `"action":{"name":"members.invite"},"resource":{"type":"studio","id":"st_9"}`
	for name, body := range map[string]string{
		"the subject, someone else first":    `{"subject":` + other + `,"subject":` + me + `,` + rest + `}`,
		"the subject, someone else last":     `{"subject":` + me + `,"subject":` + other + `,` + rest + `}`,
		"the subject, the same twice":        `{"subject":` + me + `,"subject":` + me + `,` + rest + `}`,
		"a name written with an escape":      `{"subject":` + me + `,"sub\u006aect":` + me + `,` + rest + `}`,
		"the id of the subject":              `{"subject":{"type":"user","id":"u_7","id":"u_42"},` + rest + `}`,
		"the name of the action":             `{"subject":` + me + `,"action":{"name":"project.update","name":"members.invite"},"resource":{"type":"studio","id":"st_9"}}`,
		"the id of the resource":             `{"subject":` + me + `,"action":{"name":"members.invite"},"resource":{"type":"studio","id":"st_404","id":"st_9"}}`,
		"a member this server does not read": `{"subject":` + me + `,` + rest + `,"future":1,"future":2}`,
		"a property":                         `{"subject":{"type":"user","id":"u_42","properties":{"role":"a","role":"b"}},` + rest + `}`,
		"a member of the context":            `{"subject":` + me + `,` + rest + `,"context":{"a":1,"a":2}}`,
	} {
		t.Run(name, func(t *testing.T) {
			for mode, caller := range map[string]authzen.Caller{"session": session(u42), "trusted": authzen.Trusted()} {
				server := authzen.NewServer(newApp().checker(), caller)
				if w := post(server.Evaluation(), body); w.Code != http.StatusBadRequest {
					t.Errorf("%s, one check: answered %d %s", mode, w.Code, w.Body)
				}
				if w := post(server.Evaluations(), body); w.Code != http.StatusBadRequest {
					t.Errorf("%s, several checks: answered %d %s", mode, w.Code, w.Body)
				}
				inside := `{"evaluations":[` + body + `]}`
				if w := post(server.Evaluations(), inside); w.Code != http.StatusBadRequest {
					t.Errorf("%s, in an evaluation: answered %d %s", mode, w.Code, w.Body)
				}
			}
		})
	}

	server := authzen.NewServer(newApp().checker(), session(u42))
	for name, body := range map[string]string{
		"evaluations":  `{"evaluations":[],"evaluations":[` + invite + `]}`,
		"options":      `{"options":{},"options":{"evaluations_semantic":"execute_all"},"evaluations":[` + invite + `]}`,
		"the semantic": `{"options":{"evaluations_semantic":"deny_on_first_deny","evaluations_semantic":"execute_all"},"evaluations":[` + invite + `]}`,
	} {
		if w := post(server.Evaluations(), body); w.Code != http.StatusBadRequest {
			t.Errorf("%s twice: answered %d %s", name, w.Code, w.Body)
		}
	}
	// The same name in two different objects is no repeat.
	nested := `{"subject":{"type":"user","id":"u_42","properties":{"type":"x","id":"y"}},"action":{"name":"members.invite"},"resource":{"type":"studio","id":"st_9"},"context":{"subject":1}}`
	wantBody(t, post(server.Evaluation(), nested), http.StatusOK, yes)
}

// AuthZEN asks that a null member be left out, so one that is sent is read as left out.
func TestANullMemberIsAnAbsentOne(t *testing.T) {
	server := authzen.NewServer(newApp().checker(), session(u42))
	body := `{
		"subject": {"type": "user", "id": "u_42", "properties": null},
		"action": {"name": "members.invite", "properties": null},
		"resource": {"type": "studio", "id": "st_9", "properties": null},
		"context": null, "options": null, "evaluations": null}`
	wantBody(t, post(server.Evaluation(), body), http.StatusOK, yes)
	wantBody(t, post(server.Evaluations(), body), http.StatusOK, yes)
	inherits := `{"subject":{"type":"user","id":"u_42"},"action":{"name":"members.invite"},"resource":{"type":"studio","id":"st_9"},
		"options": {"evaluations_semantic": null},
		"evaluations": [{"subject": null, "action": null, "resource": null, "context": null}]}`
	wantBody(t, post(server.Evaluations(), inherits), http.StatusOK, `{"evaluations":[`+yes+`]}`)
}

func TestTheRequestMustBeAPostOfJSON(t *testing.T) {
	server := authzen.NewServer(newApp().checker(), session(u42))
	for _, h := range []http.Handler{server.Evaluation(), server.Evaluations()} {
		for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete, http.MethodOptions} {
			r := httptest.NewRequest(method, "/", strings.NewReader(invite))
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "POST" {
				t.Errorf("%s: answered %d with Allow %q", method, w.Code, w.Header().Get("Allow"))
			}
		}
		for contentType, status := range map[string]int{
			"application/json":                  http.StatusOK,
			"application/json; charset=utf-8":   http.StatusOK,
			"Application/JSON":                  http.StatusOK,
			"":                                  http.StatusUnsupportedMediaType,
			"text/plain":                        http.StatusUnsupportedMediaType,
			"application/x-www-form-urlencoded": http.StatusUnsupportedMediaType,
			"application/problem+json":          http.StatusUnsupportedMediaType,
			"application/json; charset":         http.StatusUnsupportedMediaType,
		} {
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(invite))
			if contentType != "" {
				r.Header.Set("Content-Type", contentType)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != status {
				t.Errorf("Content-Type %q: answered %d, want %d", contentType, w.Code, status)
			}
		}
	}
}

func TestAServerAnswersOnlySoMuchAtOnce(t *testing.T) {
	check := `{"action":{"name":"members.invite"},"resource":{"type":"studio","id":"st_9"}}`
	several := func(n int) string {
		return `{"subject":{"type":"user","id":"u_42"},"evaluations":[` + strings.TrimSuffix(strings.Repeat(check+",", n), ",") + `]}`
	}
	server := authzen.NewServer(newApp().checker(), session(u42))
	if w := post(server.Evaluations(), several(authzen.DefaultMaxEvaluations)); w.Code != http.StatusOK {
		t.Fatalf("%d checks: answered %d %s", authzen.DefaultMaxEvaluations, w.Code, w.Body)
	}
	if w := post(server.Evaluations(), several(authzen.DefaultMaxEvaluations+1)); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("%d checks: answered %d %s", authzen.DefaultMaxEvaluations+1, w.Code, w.Body)
	}
	// Too many is said before any of them is looked at.
	if w := post(server.Evaluations(), strings.Replace(several(authzen.DefaultMaxEvaluations+1), check, `{"action":7}`, 1)); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("too many checks with a broken one: answered %d %s", w.Code, w.Body)
	}

	small := authzen.NewServer(newApp().checker(), session(u42), authzen.MaxEvaluations(2), authzen.MaxBody(400))
	if w := post(small.Evaluations(), several(2)); w.Code != http.StatusOK {
		t.Fatalf("2 checks: answered %d %s", w.Code, w.Body)
	}
	if w := post(small.Evaluations(), several(3)); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("3 checks: answered %d %s", w.Code, w.Body)
	}
	padded := strings.Replace(invite, `{"subject"`, `{"padding":"`+strings.Repeat("x", 400)+`","subject"`, 1)
	for _, h := range []http.Handler{small.Evaluation(), small.Evaluations()} {
		if w := post(h, padded); w.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("a body past the limit: answered %d %s", w.Code, w.Body)
		}
	}
	if w := post(server.Evaluation(), padded); w.Code != http.StatusOK {
		t.Fatalf("a padded body within the limit: answered %d %s", w.Code, w.Body)
	}
	exact := authzen.NewServer(newApp().checker(), session(u42), authzen.MaxBody(int64(len(invite))))
	if w := post(exact.Evaluation(), invite); w.Code != http.StatusOK {
		t.Fatalf("a body of exactly the limit: answered %d %s", w.Code, w.Body)
	}
	if w := post(exact.Evaluation(), invite+" "); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("a body one byte past the limit: answered %d %s", w.Code, w.Body)
	}
}

func TestTheRequestIDIsReturnedOnEveryAnswer(t *testing.T) {
	server := authzen.NewServer(newApp().checker(), session(u42), authzen.MaxBody(300))
	id := header{"X-Request-ID", "bfe9eb29-ab87-4ca3-be83-a1d5d8305716"}
	for name, send := range map[string]func(http.Handler) *httptest.ResponseRecorder{
		"200": func(h http.Handler) *httptest.ResponseRecorder { return post(h, invite, id) },
		"400": func(h http.Handler) *httptest.ResponseRecorder { return post(h, `{`, id) },
		"403": func(h http.Handler) *httptest.ResponseRecorder {
			return post(h, strings.Replace(invite, "u_42", "u_7", 1), id)
		},
		"413": func(h http.Handler) *httptest.ResponseRecorder {
			return post(h, `{"padding":"`+strings.Repeat("x", 300)+`"}`, id)
		},
		"415": func(h http.Handler) *httptest.ResponseRecorder {
			return post(h, invite, id, header{"Content-Type", "text/plain"})
		},
		"405": func(h http.Handler) *httptest.ResponseRecorder {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.Header.Set(id.name, id.value)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			return w
		},
	} {
		for endpoint, h := range map[string]http.Handler{"evaluation": server.Evaluation(), "evaluations": server.Evaluations()} {
			w := send(h)
			if fmt.Sprint(w.Code) != name || w.Header().Get("X-Request-ID") != id.value {
				t.Errorf("%s: answered %d with X-Request-ID %q, want %s with the request's", endpoint, w.Code, w.Header().Get("X-Request-ID"), name)
			}
		}
	}
	if w := post(server.Evaluation(), invite); w.Code != http.StatusOK || w.Header().Get("X-Request-ID") != "" {
		t.Errorf("with no X-Request-ID it answered %d with %q", w.Code, w.Header().Get("X-Request-ID"))
	}
}

func TestAnAppWritesTheErrorsItsOwnWay(t *testing.T) {
	server := authzen.NewServer(newApp().checker(), session(u42), authzen.OnError(
		func(w http.ResponseWriter, r *http.Request, status int, message string) {
			w.WriteHeader(status)
			fmt.Fprintf(w, "%s %d: %s", r.Method, status, message)
		}))
	for body, want := range map[string]string{
		`{`: "POST 400: ",
		strings.Replace(invite, "u_42", "u_7", 1): "POST 403: a request may ask only about the authenticated person",
	} {
		if w := post(server.Evaluation(), body); !strings.HasPrefix(w.Body.String(), want) || w.Header().Get("Content-Type") != "" {
			t.Errorf("answered %q as %q, want %q", w.Body, w.Header().Get("Content-Type"), want)
		}
	}
	if w := post(server.Evaluation(), invite); w.Body.String() != `{"decision":true}` {
		t.Errorf("an answer went through it: %s", w.Body)
	}
}

// A source that is down is the server's to hear of and not the client's: the client is
// told only that there is no answer.
func TestWhatASourceSaidStaysOnTheServer(t *testing.T) {
	a := newApp()
	a.down["usage"] = errors.New("pq: password authentication failed for user billing")
	logged, out := quiet()
	server := authzen.NewServer(a.checker(), session(u42), logged)

	body := `{"subject":{"type":"user","id":"u_42"},"evaluations":[
		{"action":{"name":"members.invite"},"resource":{"type":"studio","id":"st_9"}},
		{"action":{"name":"project.update"},"resource":{"type":"project","id":"p_7"}},
		{"action":{"name":"nothing.known"},"resource":{"type":"studio","id":"st_9"}},
		{"action":{"name":"members.invite"},"resource":{"type":"project","id":"p_7"}}]}`
	w := post(server.Evaluations(), body)
	wantBody(t, w, http.StatusOK, `{"evaluations":[`+noAnswer+`,`+yes+`,`+noAnswer+`,`+noAnswer+`]}`)
	if strings.Contains(w.Body.String(), "password") {
		t.Fatalf("the client was told what the source said: %s", w.Body)
	}
	if got := out.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, "password authentication failed") || !strings.Contains(got, "members.invite") {
		t.Fatalf("the server reported:\n%s", got)
	}
	if strings.Contains(out.String(), "nothing.known") || strings.Contains(out.String(), "p_7") {
		t.Fatalf("a check the catalogue cannot answer was reported: %s", out)
	}

	out.Reset()
	a.down = map[string]error{}
	wantBody(t, post(server.Evaluations(), body), http.StatusOK, `{"evaluations":[`+yes+`,`+yes+`,`+noAnswer+`,`+noAnswer+`]}`)
	if out.Len() != 0 {
		t.Fatalf("with nothing down the server reported: %s", out)
	}
}

type brokenBody struct{}

func (brokenBody) Read([]byte) (int, error) { return 0, errors.New("connection reset") }
func (brokenBody) Close() error             { return nil }

func TestABodyThatCannotBeReadIsRejected(t *testing.T) {
	server := authzen.NewServer(newApp().checker(), session(u42))
	r := httptest.NewRequest(http.MethodPost, "/", brokenBody{})
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	server.Evaluation().ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest || strings.Contains(w.Body.String(), "reset") {
		t.Fatalf("answered %d %s", w.Code, w.Body)
	}
}

// A request its client has abandoned fails every source that honours the context. That
// is routine, and is not reported as a source failing; a request the server itself timed
// out is.
func TestAnAbandonedRequestIsNotReported(t *testing.T) {
	for name, tc := range map[string]struct {
		end      func(context.Context) (context.Context, context.CancelFunc)
		reported bool
	}{
		"the client went away": {context.WithCancel, false},
		"the server timed out": {func(ctx context.Context) (context.Context, context.CancelFunc) {
			return context.WithTimeout(ctx, -1)
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := tc.end(context.Background())
			cancel()
			a := newApp()
			a.down["standing"] = ctx.Err()
			logged, out := quiet()
			server := authzen.NewServer(a.checker(), session(u42), logged)

			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(invite)).WithContext(ctx)
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			server.Evaluation().ServeHTTP(w, r)

			wantBody(t, w, http.StatusOK, noAnswer)
			if reported := out.Len() != 0; reported != tc.reported {
				t.Fatalf("the server reported: %q", out)
			}
		})
	}
}

// With no Logger option the server reports to whatever slog's default is when it reports.
func TestAServerReportsToTheDefaultLoggerUnlessGivenOne(t *testing.T) {
	a := newApp()
	a.down["standing"] = errors.New("standing is down")
	server := authzen.NewServer(a.checker(), session(u42))

	var out bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	defer slog.SetDefault(before)

	wantBody(t, post(server.Evaluation(), invite), http.StatusOK, noAnswer)
	if !strings.Contains(out.String(), "standing is down") {
		t.Fatalf("the default logger was told: %s", &out)
	}
}

// A check about nobody is the client's mistake, as an unknown action is: it has no answer,
// and the server does not report it as a source that failed.
func TestACheckAboutNobodyHasNoAnswer(t *testing.T) {
	logged, out := quiet()
	server := authzen.NewServer(newApp().checker(), authzen.Trusted(), logged)
	for _, subject := range []string{`{"type":"user","id":""}`, `{"type":"","id":"u_42"}`, `{"type":"","id":""}`} {
		body := `{"subject":` + subject + `,"action":{"name":"members.invite"},"resource":{"type":"studio","id":"st_9"}}`
		wantBody(t, post(server.Evaluation(), body), http.StatusOK, noAnswer)
		wantBody(t, post(server.Evaluations(), `{"evaluations":[`+body+`,`+invite+`]}`), http.StatusOK, `{"evaluations":[`+noAnswer+`,`+yes+`]}`)
	}
	if out.Len() != 0 {
		t.Fatalf("the server reported: %s", out)
	}
}

func TestAServerNeedsToKnowWhoMayAsk(t *testing.T) {
	for name, make := range map[string]func(){
		"no caller":           func() { authzen.NewServer(newApp().checker(), authzen.Caller{}) },
		"no checker":          func() { authzen.NewServer(nil, authzen.Trusted()) },
		"no session function": func() { authzen.Session(nil) },
		"no body":             func() { authzen.NewServer(newApp().checker(), authzen.Trusted(), authzen.MaxBody(0)) },
		"no evaluations":      func() { authzen.NewServer(newApp().checker(), authzen.Trusted(), authzen.MaxEvaluations(0)) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if r := recover(); r == nil {
					t.Fatal("it was accepted")
				} else if msg, ok := r.(string); !ok || !strings.HasPrefix(msg, "authzen: ") {
					t.Fatalf("panicked with %v", r)
				}
			}()
			make()
		})
	}
}

func FuzzEvaluations(f *testing.F) {
	f.Add([]byte(invite))
	f.Add([]byte(`{"subject":{"type":"user","id":"u_42"},"evaluations":[{"action":{"name":"members.invite"},"resource":{"type":"studio","id":"st_9"}},{}]}`))
	f.Add([]byte(`{"subject":{"type":"user","id":"u_7"},"action":{"name":"members.invite"},"resource":{"type":"studio","id":"st_404"},"evaluations":[{},{"subject":null}],"options":{"evaluations_semantic":"execute_all"}}`))
	f.Add([]byte(`{"evaluations":[{"subject":{"type":"user","id":"u_42","properties":{}},"action":{"name":"x"},"resource":{"type":"y","id":"z"},"context":{}}]}`))
	f.Add([]byte(`[]`))
	logged, _ := quiet()
	servers := []*authzen.Server{
		authzen.NewServer(newApp().checker(), session(u42), logged, authzen.MaxEvaluations(8)),
		authzen.NewServer(newApp().checker(), authzen.Trusted(), logged, authzen.MaxEvaluations(8)),
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		for _, server := range servers {
			for batch, h := range []http.Handler{server.Evaluation(), server.Evaluations()} {
				r := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
				r.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				switch w.Code {
				case http.StatusBadRequest, http.StatusForbidden, http.StatusRequestEntityTooLarge:
					continue
				case http.StatusOK:
				default:
					t.Fatalf("answered %d to %s", w.Code, body)
				}
				var answer struct {
					Decision    *bool `json:"decision"`
					Evaluations []struct {
						Decision *bool `json:"decision"`
					} `json:"evaluations"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil {
					t.Fatalf("answered %s to %s", w.Body, body)
				}
				if (answer.Decision == nil) == (answer.Evaluations == nil) || (batch == 0 && answer.Decision == nil) || len(answer.Evaluations) > 8 {
					t.Fatalf("answered %s to %s", w.Body, body)
				}
				for _, e := range answer.Evaluations {
					if e.Decision == nil {
						t.Fatalf("answered %s to %s", w.Body, body)
					}
				}
			}
		}
	})
}

func ExampleNewServer() {
	catalogue := mayi.NewCatalogue()
	catalogue.Action("project.update", "project", mayi.Write)
	may := mayi.New(catalogue, mayi.Sources{
		Tenants: func(_ context.Context, resources []mayi.Resource) ([]mayi.Tenant, error) {
			return make([]mayi.Tenant, len(resources)), nil // no project is found
		},
		Permissions: func(_ context.Context, queries []mayi.Located) ([]mayi.Permission, error) {
			return make([]mayi.Permission, len(queries)), nil
		},
		Standing: func(context.Context, mayi.Tenant) (mayi.Standing, error) {
			return mayi.Standing{Stage: "active"}, nil
		},
	})

	// The person is whoever the app's own session says, never who the request says.
	person := func(*http.Request) (mayi.Subject, bool) { return mayi.Subject{Type: "user", ID: "u_42"}, true }
	az := authzen.NewServer(may, authzen.Session(person))

	mux := http.NewServeMux()
	mux.Handle("POST /access/v1/evaluation", az.Evaluation())
	mux.Handle("POST /access/v1/evaluations", az.Evaluations())
	mux.Handle("GET /.well-known/authzen-configuration", authzen.Metadata("https://app.example"))

	r := httptest.NewRequest(http.MethodPost, "/access/v1/evaluation", strings.NewReader(
		`{"subject":{"type":"user","id":"u_42"},"action":{"name":"project.update"},"resource":{"type":"project","id":"p_7"}}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	fmt.Println(w.Code, w.Body)
	// Output:
	// 200 {"decision":false,"context":{"reason":"permission"}}
}
