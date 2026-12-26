package authzen_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/shutthegoatup/mayi"
	"github.com/shutthegoatup/mayi/authzen"
)

// The requests of the AuthZEN working group's certification scenario for the Authorization
// API 1.0, at its Basic Core, Batch Core and Discovery levels, transcribed. A test named
// with a section number is that section's request and expectation. The Properties and
// Search levels are not here: a mayi server decides from what it knows and not from
// properties in the request, and it has no search.
//
// https://github.com/openid/authzen/blob/7a205fd2c7be7c977db524bfe79175529002d88a/certification/authorization-api-1_0-scenario.md

// The scenario's fixture (C.1): alice may read and write record-1 and read record-2, and
// bob may read record-1. The scenario's caller is a trusted service, which may ask about
// anyone.
func fixture() *authzen.Server { return fixtureFor(authzen.Trusted()) }

func fixtureFor(caller authzen.Caller) *authzen.Server {
	cat := mayi.NewCatalogue()
	for _, name := range []string{"read", "write", "delete"} {
		cat.Action(name, "record", mayi.Exempt)
	}
	type rule struct{ subject, action, resource string }
	permits := map[rule]bool{
		{"alice", "read", "record-1"}:  true,
		{"alice", "write", "record-1"}: true,
		{"bob", "read", "record-1"}:    true,
		{"alice", "read", "record-2"}:  true,
	}
	return authzen.NewServer(mayi.New(cat, mayi.Sources{
		Tenants: func(_ context.Context, resources []mayi.Resource) ([]mayi.Tenant, error) {
			tenants := make([]mayi.Tenant, len(resources))
			for i, r := range resources {
				if r.Type == "record" && (r.ID == "record-1" || r.ID == "record-2") {
					tenants[i] = "fixture"
				}
			}
			return tenants, nil
		},
		Permissions: func(_ context.Context, queries []mayi.Located) ([]mayi.Permission, error) {
			answers := make([]mayi.Permission, len(queries))
			for i, q := range queries {
				answers[i] = mayi.NotPermitted
				if q.Subject.Type == "user" && permits[rule{q.Subject.ID, q.Action.Name(), q.Resource.ID}] {
					answers[i] = mayi.Permitted
				}
			}
			return answers, nil
		},
	}), caller)
}

// A server that a person's browser calls is stricter than AuthZEN by design: it answers
// about that person only. So it refuses the scenario's requests about anyone else, and
// C.3.2.5, which asks about two people at once, whoever its person is.
func TestASessionServerAnswersTheScenarioForItsPersonOnly(t *testing.T) {
	alice := fixtureFor(session(mayi.Subject{Type: "user", ID: "alice"}))
	if !send(t, alice.Evaluation(), aliceReadsRecord1).decision(t) {
		t.Fatal("C.2.2.1: denied")
	}
	wantStatus(t, send(t, alice.Evaluation(), bobWritesRecord1), http.StatusForbidden)
	twoPeople := `{"evaluations": [` + aliceReadsRecord1 + `,` + bobWritesRecord1 + `]}`
	wantStatus(t, send(t, alice.Evaluations(), twoPeople), http.StatusForbidden)
	bob := fixtureFor(session(mayi.Subject{Type: "user", ID: "bob"}))
	wantStatus(t, send(t, bob.Evaluations(), twoPeople), http.StatusForbidden)
}

type answered struct {
	status      int
	contentType string
	requestID   string
	raw         string
	body        map[string]json.RawMessage
}

func send(t *testing.T, h http.Handler, body string, headers ...header) answered {
	t.Helper()
	w := post(h, body, headers...)
	a := answered{status: w.Code, contentType: w.Header().Get("Content-Type"), requestID: w.Header().Get("X-Request-ID"), raw: w.Body.String()}
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &a.body); err != nil {
			t.Fatalf("a 200 whose body is not a JSON object: %s", w.Body)
		}
	}
	return a
}

// decision checks an Access Evaluation response as C.2.3 asks: valid JSON with a boolean
// decision, and a context that is an object if there is one.
func (a answered) decision(t *testing.T) bool {
	t.Helper()
	if a.status != http.StatusOK || a.contentType != "application/json" {
		t.Fatalf("answered %d (%s) %s, want 200 application/json", a.status, a.contentType, a.raw)
	}
	return decisionOf(t, a.body, a.raw)
}

func decisionOf(t *testing.T, body map[string]json.RawMessage, raw string) bool {
	t.Helper()
	var decision bool
	if d, ok := body["decision"]; !ok || (string(d) != "true" && string(d) != "false") {
		t.Fatalf("no boolean decision in %s", raw)
	} else if err := json.Unmarshal(d, &decision); err != nil {
		t.Fatal(err)
	}
	if c, ok := body["context"]; ok && !strings.HasPrefix(string(c), "{") {
		t.Fatalf("a context that is not an object in %s", raw)
	}
	return decision
}

// decisions checks an Access Evaluations response as C.3.3 asks: an evaluations array of
// so many items in the order asked, each with a boolean decision, and no decision beside it.
func (a answered) decisions(t *testing.T, n int) []bool {
	t.Helper()
	if a.status != http.StatusOK || a.contentType != "application/json" {
		t.Fatalf("answered %d (%s) %s, want 200 application/json", a.status, a.contentType, a.raw)
	}
	if _, ok := a.body["decision"]; ok {
		t.Fatalf("a decision beside evaluations in %s", a.raw)
	}
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(a.body["evaluations"], &items); err != nil || len(items) != n {
		t.Fatalf("want %d evaluations in %s", n, a.raw)
	}
	got := make([]bool, n)
	for i, item := range items {
		got[i] = decisionOf(t, item, a.raw)
	}
	return got
}

func wantStatus(t *testing.T, a answered, statuses ...int) {
	t.Helper()
	for _, s := range statuses {
		if a.status == s {
			return
		}
	}
	t.Fatalf("answered %d %s, want %v", a.status, a.raw, statuses)
}

const (
	aliceReadsRecord1  = `{"subject": {"type": "user", "id": "alice"}, "action": {"name": "read"}, "resource": {"type": "record", "id": "record-1"}}`
	bobWritesRecord1   = `{"subject": {"type": "user", "id": "bob"}, "action": {"name": "write"}, "resource": {"type": "record", "id": "record-1"}}`
	aliceWritesRecord1 = `{"subject": {"type": "user", "id": "alice"}, "action": {"name": "write"}, "resource": {"type": "record", "id": "record-1"}}`
	bobReadsRecord1    = `{"subject": {"type": "user", "id": "bob"}, "action": {"name": "read"}, "resource": {"type": "record", "id": "record-1"}}`
	aliceReadsRecord2  = `{"subject": {"type": "user", "id": "alice"}, "action": {"name": "read"}, "resource": {"type": "record", "id": "record-2"}}`
)

func TestBasicCore(t *testing.T) {
	h := fixture().Evaluation()

	t.Run("C.1.4 the fixture's decisions", func(t *testing.T) {
		for body, want := range map[string]bool{
			aliceReadsRecord1: true, aliceWritesRecord1: true, bobReadsRecord1: true, bobWritesRecord1: false, aliceReadsRecord2: true,
		} {
			if got := send(t, h, body).decision(t); got != want {
				t.Errorf("%s: decided %v, want %v", body, got, want)
			}
		}
	})
	t.Run("C.2.2.1 permit", func(t *testing.T) {
		a := send(t, h, aliceReadsRecord1)
		if !a.decision(t) || strings.TrimSpace(a.raw) != `{"decision":true}` {
			t.Fatalf("answered %s", a.raw)
		}
	})
	t.Run("C.2.2.2 deny", func(t *testing.T) {
		if send(t, h, bobWritesRecord1).decision(t) {
			t.Fatal("permitted")
		}
	})
	t.Run("C.2.2.3 optional context", func(t *testing.T) {
		body := `{
			"subject": { "type": "user", "id": "alice" },
			"action": { "name": "read" },
			"resource": { "type": "record", "id": "record-1" },
			"context": { "time": "2025-06-27T18:03-07:00", "ip": "192.168.1.1" }
		}`
		if !send(t, h, body).decision(t) {
			t.Fatal("denied")
		}
	})
	t.Run("C.2.2.8 additional properties", func(t *testing.T) {
		body := `{
			"subject": { "type": "user", "id": "alice", "properties": { "department": "Sales", "role": "manager" } },
			"action": { "name": "read", "properties": { "method": "GET" } },
			"resource": { "type": "record", "id": "record-1", "properties": { "status": "active", "owner": "bob" } }
		}`
		if !send(t, h, body).decision(t) {
			t.Fatal("denied")
		}
	})
	t.Run("C.2.2.9 unknown fields", func(t *testing.T) {
		body := `{
			"subject": { "type": "user", "id": "alice" },
			"action": { "name": "read" },
			"resource": { "type": "record", "id": "record-1" },
			"foo": "bar",
			"futureField": { "nested": true }
		}`
		if !send(t, h, body).decision(t) {
			t.Fatal("denied")
		}
	})
	t.Run("C.2.4.1 missing required fields", func(t *testing.T) {
		for _, body := range []string{
			`{"action": { "name": "read" }, "resource": { "type": "record", "id": "record-1" }}`,
			`{"subject": { "type": "user", "id": "alice" }, "resource": { "type": "record", "id": "record-1" }}`,
			`{"subject": { "type": "user", "id": "alice" }, "action": { "name": "read" }}`,
		} {
			wantStatus(t, send(t, h, body), http.StatusBadRequest)
		}
	})
	t.Run("C.2.4.2 missing required sub-fields", func(t *testing.T) {
		for _, body := range []string{
			`{"subject": { "id": "alice" }, "action": { "name": "read" }, "resource": { "type": "record", "id": "record-1" }}`,
			`{"subject": { "type": "user" }, "action": { "name": "read" }, "resource": { "type": "record", "id": "record-1" }}`,
			`{"subject": { "type": "user", "id": "alice" }, "action": {}, "resource": { "type": "record", "id": "record-1" }}`,
			`{"subject": { "type": "user", "id": "alice" }, "action": { "name": "read" }, "resource": { "id": "record-1" }}`,
			`{"subject": { "type": "user", "id": "alice" }, "action": { "name": "read" }, "resource": { "type": "record" }}`,
		} {
			wantStatus(t, send(t, h, body), http.StatusBadRequest)
		}
	})
	t.Run("C.2.4.3 invalid content type", func(t *testing.T) {
		for _, contentType := range []string{"text/plain", "application/xml", "application/x-www-form-urlencoded"} {
			wantStatus(t, send(t, h, aliceReadsRecord1, header{"Content-Type", contentType}), http.StatusBadRequest, http.StatusUnsupportedMediaType)
		}
	})
	t.Run("C.2.4.4 malformed JSON", func(t *testing.T) {
		wantStatus(t, send(t, h, `{"subject": { "type": "user", "id": "alice" }, "action": `), http.StatusBadRequest)
	})
	t.Run("C.2.4.5 empty request body", func(t *testing.T) {
		wantStatus(t, send(t, h, ``), http.StatusBadRequest)
	})
	t.Run("C.2.4.6 invalid field types", func(t *testing.T) {
		for _, body := range []string{
			`{"subject": "alice", "action": { "name": "read" }, "resource": { "type": "record", "id": "record-1" }}`,
			`{"subject": { "type": "user", "id": "alice" }, "action": { "name": 123 }, "resource": { "type": "record", "id": "record-1" }}`,
		} {
			wantStatus(t, send(t, h, body), http.StatusBadRequest)
		}
	})
	t.Run("C.2.5.1 X-Request-ID echo", func(t *testing.T) {
		id := header{"X-Request-ID", "bfe9eb29-ab87-4ca3-be83-a1d5d8305716"}
		if a := send(t, h, aliceReadsRecord1, id); !a.decision(t) || a.requestID != id.value {
			t.Fatalf("a 200 with X-Request-ID %q", a.requestID)
		}
		if a := send(t, h, `{"action": { "name": "read" }}`, id); a.status != http.StatusBadRequest || a.requestID != id.value {
			t.Fatalf("a %d with X-Request-ID %q", a.status, a.requestID)
		}
	})
	t.Run("C.2.5.2 X-Request-ID absent", func(t *testing.T) {
		if !send(t, h, aliceReadsRecord1).decision(t) {
			t.Fatal("denied")
		}
	})
	t.Run("C.2.6 idempotency", func(t *testing.T) {
		for body, want := range map[string]bool{aliceReadsRecord1: true, bobWritesRecord1: false} {
			for range 5 {
				if got := send(t, h, body).decision(t); got != want {
					t.Fatalf("%s: decided %v, want %v every time", body, got, want)
				}
			}
		}
	})
	t.Run("an identifier the fixture does not define", func(t *testing.T) {
		for _, body := range []string{
			strings.Replace(aliceReadsRecord1, "record-1", "record-9", 1),
			strings.Replace(aliceReadsRecord1, "alice", "carol", 1),
			strings.Replace(aliceReadsRecord1, `"read"`, `"archive"`, 1),
			strings.Replace(aliceReadsRecord1, `"record"`, `"folder"`, 1),
		} {
			if send(t, h, body).decision(t) {
				t.Errorf("%s: permitted", body)
			}
		}
	})
}

func TestBatchCore(t *testing.T) {
	h := fixture().Evaluations()
	want := func(t *testing.T, got []bool, want ...bool) {
		t.Helper()
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("decided %v, want %v", got, want)
			}
		}
	}

	t.Run("C.3.2.1 evaluations array", func(t *testing.T) {
		body := `{
			"subject": { "type": "user", "id": "alice" },
			"action": { "name": "read" },
			"evaluations": [
				{ "resource": { "type": "record", "id": "record-1" } },
				{ "resource": { "type": "record", "id": "record-2" } }
			]
		}`
		want(t, send(t, h, body).decisions(t, 2), true, true)
	})
	t.Run("C.3.2.2 fixture decisions validated", func(t *testing.T) {
		body := `{
			"subject": { "type": "user", "id": "bob" },
			"resource": { "type": "record", "id": "record-1" },
			"evaluations": [
				{ "action": { "name": "read" } },
				{ "action": { "name": "write" } }
			]
		}`
		want(t, send(t, h, body).decisions(t, 2), true, false)
	})
	t.Run("C.3.2.5 fully specified evaluations", func(t *testing.T) {
		body := `{"evaluations": [` + aliceReadsRecord1 + `,` + bobWritesRecord1 + `]}`
		want(t, send(t, h, body).decisions(t, 2), true, false)
	})
	t.Run("C.3.2.6 context inheritance", func(t *testing.T) {
		body := `{
			"subject": { "type": "user", "id": "alice" },
			"action": { "name": "read" },
			"context": { "time": "2025-06-27T18:03-07:00" },
			"evaluations": [
				{ "resource": { "type": "record", "id": "record-1" } },
				{ "resource": { "type": "record", "id": "record-2" },
				  "context": { "time": "2025-06-27T19:00-07:00", "source": "batch-override" } }
			]
		}`
		want(t, send(t, h, body).decisions(t, 2), true, true)
	})
	// The inheritance C.3.4.1 relies on. C.3.2.7 tests it with properties, which are not read here.
	t.Run("an empty evaluation inherits every default", func(t *testing.T) {
		body := `{
			"subject": { "type": "user", "id": "alice" },
			"action": { "name": "write" },
			"resource": { "type": "record", "id": "record-1" },
			"evaluations": [ {}, { "resource": { "type": "record", "id": "record-2" } } ]
		}`
		want(t, send(t, h, body).decisions(t, 2), true, false)
	})
	t.Run("C.3.3 length and order", func(t *testing.T) {
		body := `{"evaluations": [` + strings.Join([]string{bobWritesRecord1, aliceReadsRecord1, bobWritesRecord1, bobReadsRecord1, aliceReadsRecord2}, ",") + `]}`
		want(t, send(t, h, body).decisions(t, 5), false, true, false, true, true)
	})
	t.Run("C.3.4.1 an evaluation with an incomplete entity", func(t *testing.T) {
		body := `{
			"subject": { "type": "user", "id": "alice" },
			"action": { "name": "read" },
			"resource": { "type": "record", "id": "record-1" },
			"options": { "evaluations_semantic": "execute_all" },
			"evaluations": [ {}, { "resource": { "type": "record" } } ]
		}`
		wantStatus(t, send(t, h, body), http.StatusBadRequest)
	})
	t.Run("C.3.4.2 missing evaluations array", func(t *testing.T) {
		a := send(t, h, aliceReadsRecord1)
		if !a.decision(t) || strings.TrimSpace(a.raw) != `{"decision":true}` {
			t.Fatalf("answered %s", a.raw)
		}
	})
	t.Run("C.3.4.3 empty evaluations array", func(t *testing.T) {
		a := send(t, h, strings.Replace(aliceReadsRecord1, `{"subject"`, `{"evaluations": [], "subject"`, 1))
		if !a.decision(t) || strings.TrimSpace(a.raw) != `{"decision":true}` {
			t.Fatalf("answered %s", a.raw)
		}
	})
	t.Run("C.3.4.4 an evaluation missing an entity with no default", func(t *testing.T) {
		body := `{
			"subject": { "type": "user", "id": "alice" },
			"action": { "name": "read" },
			"options": { "evaluations_semantic": "execute_all" },
			"evaluations": [ { "resource": { "type": "record", "id": "record-1" } }, {} ]
		}`
		wantStatus(t, send(t, h, body), http.StatusBadRequest)
	})
	t.Run("C.3.5.1 execute_all is supported", func(t *testing.T) {
		body := `{"options": { "evaluations_semantic": "execute_all" }, "evaluations": [` + bobWritesRecord1 + `,` + aliceReadsRecord1 + `]}`
		want(t, send(t, h, body).decisions(t, 2), false, true)
	})
	t.Run("C.3.5.2 unsupported evaluation semantic", func(t *testing.T) {
		for _, semantic := range []string{"first_applicable", "deny_on_first_deny", "permit_on_first_permit"} {
			body := `{
				"subject": { "type": "user", "id": "alice" },
				"action": { "name": "read" },
				"options": { "evaluations_semantic": "` + semantic + `" },
				"evaluations": [
					{ "resource": { "type": "record", "id": "record-1" } },
					{ "resource": { "type": "record", "id": "record-2" } }
				]
			}`
			wantStatus(t, send(t, h, body), http.StatusBadRequest)
		}
	})
	t.Run("C.2.5.1 X-Request-ID echo, which applies to every level", func(t *testing.T) {
		id := header{"X-Request-ID", "bfe9eb29-ab87-4ca3-be83-a1d5d8305716"}
		if a := send(t, h, `{"evaluations": [`+aliceReadsRecord1+`]}`, id); a.status != http.StatusOK || a.requestID != id.value {
			t.Fatalf("a %d with X-Request-ID %q", a.status, a.requestID)
		}
		if a := send(t, h, `{"evaluations": [{}]}`, id); a.status != http.StatusBadRequest || a.requestID != id.value {
			t.Fatalf("a %d with X-Request-ID %q", a.status, a.requestID)
		}
	})
}

func TestDiscovery(t *testing.T) {
	const base = "https://pdp.example.com"
	mux := http.NewServeMux()
	mux.Handle("/.well-known/authzen-configuration", authzen.Metadata(base))

	r := httptest.NewRequest(http.MethodGet, base+"/.well-known/authzen-configuration", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)

	// C.6.2 and C.6.5.
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("answered %d (%s)", w.Code, w.Header().Get("Content-Type"))
	}
	var metadata map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &metadata); err != nil {
		t.Fatal(err)
	}
	if metadata["policy_decision_point"] != base {
		t.Fatalf("policy_decision_point is %v, want the base the document was found from", metadata["policy_decision_point"])
	}
	want := map[string]string{
		"access_evaluation_endpoint":  base + "/access/v1/evaluation",
		"access_evaluations_endpoint": base + "/access/v1/evaluations",
	}
	for name, endpoint := range want {
		u, err := url.Parse(endpoint)
		if metadata[name] != endpoint || err != nil || u.Scheme != "https" {
			t.Errorf("%s is %v, want %s", name, metadata[name], endpoint)
		}
	}
	// A parameter with no value is left out (AuthZEN 9.2.2): there is no search here.
	if len(metadata) != 3 {
		t.Errorf("the document holds %v", metadata)
	}
	// AuthZEN 11.9 asks for a caching directive on the document.
	if !strings.Contains(w.Header().Get("Cache-Control"), "max-age=") {
		t.Errorf("Cache-Control is %q", w.Header().Get("Cache-Control"))
	}

	head := httptest.NewRecorder()
	mux.ServeHTTP(head, httptest.NewRequest(http.MethodHead, "/.well-known/authzen-configuration", nil))
	post := httptest.NewRecorder()
	mux.ServeHTTP(post, httptest.NewRequest(http.MethodPost, "/.well-known/authzen-configuration", nil))
	if head.Code != http.StatusOK || post.Code != http.StatusMethodNotAllowed || post.Header().Get("Allow") != "GET, HEAD" {
		t.Errorf("HEAD answered %d and POST %d with Allow %q", head.Code, post.Code, post.Header().Get("Allow"))
	}
}

func TestADecisionPointUnderAPath(t *testing.T) {
	for base, evaluation := range map[string]string{
		"https://pdp.example.com/tenant1":  "https://pdp.example.com/tenant1/access/v1/evaluation",
		"https://pdp.example.com/tenant1/": "https://pdp.example.com/tenant1/access/v1/evaluation",
		"https://pdp.example.com:8443":     "https://pdp.example.com:8443/access/v1/evaluation",
	} {
		w := httptest.NewRecorder()
		authzen.Metadata(base).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
		var metadata map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &metadata); err != nil {
			t.Fatal(err)
		}
		if metadata["policy_decision_point"] != base || metadata["access_evaluation_endpoint"] != evaluation {
			t.Errorf("%s: %v", base, metadata)
		}
	}
}

func TestADecisionPointsIdentifierIsAnHTTPSURL(t *testing.T) {
	for _, base := range []string{
		"", "pdp.example.com", "/access", "http://pdp.example.com", "https://", "https://pdp.example.com?tenant=1",
		"https://pdp.example.com?", "https://pdp.example.com#top", "https://pdp.example.com#", "ftp://pdp.example.com", "https://pdp.example.com/%zz",
	} {
		func() {
			defer func() {
				if r := recover(); r == nil {
					t.Errorf("%q was accepted", base)
				}
			}()
			authzen.Metadata(base)
		}()
	}
}
