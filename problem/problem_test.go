package problem_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/shutthegoatup/mayi"
	"github.com/shutthegoatup/mayi/problem"
)

var (
	cat = mayi.NewCatalogue()

	sso   = cat.Feature("sso")
	seats = cat.Limit("seats")

	membersInvite = cat.Action("members.invite", "studio", mayi.Write, mayi.Needs(sso), mayi.Consumes(seats))

	studio = mayi.Resource{Type: "studio", ID: "st_9"}
)

func decide(t *testing.T, change func(*mayi.Inputs)) mayi.Decision {
	t.Helper()
	in := mayi.Inputs{
		Permission: mayi.Permitted,
		Standing:   mayi.Standing{Stage: "active"},
		Features:   mayi.Features(sso),
		Usage:      map[mayi.Limit]mayi.Usage{seats: mayi.Used(4).Of(5)},
	}
	change(&in)
	d, _ := mayi.Decide(membersInvite, studio, in)
	return d
}

func TestARefusalIsWrittenAsItsProblem(t *testing.T) {
	const detail = `Ask an owner to add "seats".`
	for name, tc := range map[string]struct {
		change       func(*mayi.Inputs)
		start, facts string
	}{
		"permission": {func(in *mayi.Inputs) { in.Permission = mayi.NotPermitted },
			`{"type":"https://shutthegoatup.com/mayi/problems/permission","title":"Not permitted","status":403`, ``},
		"standing": {func(in *mayi.Inputs) {
			in.Standing = mayi.Standing{Stage: "read_only", Blocks: []mayi.Block{mayi.BlockWrites}}
		}, `{"type":"https://shutthegoatup.com/mayi/problems/standing","title":"Billing standing does not allow this","status":403`,
			`,"standing":{"stage":"read_only"}`},
		"entitlement": {func(in *mayi.Inputs) { in.Features = mayi.Features() },
			`{"type":"https://shutthegoatup.com/mayi/problems/entitlement","title":"Not included in the plan","status":403`,
			`,"entitlement":{"feature":"sso"}`},
		"quota": {func(in *mayi.Inputs) { in.Usage[seats] = mayi.Used(5).Of(5) },
			`{"type":"https://shutthegoatup.com/mayi/problems/quota","title":"Limit reached","status":403`,
			`,"quota":{"name":"seats","used":5,"hardLimit":5}`},
	} {
		t.Run(name, func(t *testing.T) {
			d := decide(t, tc.change)
			if !d.Refused() {
				t.Fatalf("decided %v, want a refusal", d)
			}
			for _, with := range []struct{ detail, member string }{{"", ""}, {detail, `,"detail":"Ask an owner to add \"seats\"."`}} {
				rec := httptest.NewRecorder()
				if with.detail == "" {
					problem.Write(rec, d)
				} else {
					problem.Problem{Decision: d, Detail: with.detail}.ServeHTTP(rec, nil)
				}
				if rec.Code != http.StatusForbidden || rec.Header().Get("Content-Type") != "application/problem+json" {
					t.Fatalf("status %d, content type %q", rec.Code, rec.Header().Get("Content-Type"))
				}
				if want := tc.start + with.member + tc.facts + "}"; rec.Body.String() != want {
					t.Fatalf("body\n got %s\nwant %s", rec.Body, want)
				}
			}
		})
	}
}

func TestAScopeRefusalKeepsTheAppsOwnChallenge(t *testing.T) {
	c := mayi.NewCatalogue()
	remove := c.Action("project.delete", "studio", mayi.Exempt, mayi.Within(c.Scope("projects:write")))
	d, err := mayi.Decide(remove, studio, mayi.Inputs{Permission: mayi.Permitted, Scopes: mayi.Scopes()})
	if err != nil {
		t.Fatal(err)
	}
	const own = `Bearer resource_metadata="https://app.example/.well-known/oauth-protected-resource"`
	rec := httptest.NewRecorder()
	rec.Header().Set("WWW-Authenticate", own)
	problem.Write(rec, d)
	if got := rec.Header().Values("WWW-Authenticate"); len(got) != 1 || got[0] != own {
		t.Errorf("challenges %q, want %q", got, own)
	}
}

func TestAScopeRefusalChallengesAnOAuthClient(t *testing.T) {
	c := mayi.NewCatalogue()
	remove := c.Action("project.delete", "studio", mayi.Exempt, mayi.Within(c.Scope("projects:write")))
	for want, permission := range map[string]mayi.Permission{
		`Bearer error="insufficient_scope", scope="projects:write"`: mayi.Permitted,
		"": mayi.NotPermitted,
	} {
		d, err := mayi.Decide(remove, studio, mayi.Inputs{Permission: permission, Scopes: mayi.Scopes()})
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		problem.Write(rec, d)
		if got := rec.Header().Get("WWW-Authenticate"); got != want || rec.Code != http.StatusForbidden {
			t.Errorf("%v: status %d, challenge %q, want %q", d, rec.Code, got, want)
		}
		if got := problem.Challenge(d); got != want {
			t.Errorf("%v: Challenge gives %q, want %q", d, got, want)
		}
	}
}

// No answer must not read as "no", and neither is a request to refuse.
func TestOnlyARefusalHasAProblem(t *testing.T) {
	for name, d := range map[string]mayi.Decision{
		"no answer": {},
		"allowed":   decide(t, func(*mayi.Inputs) {}),
	} {
		t.Run(name, func(t *testing.T) {
			if d.Refused() {
				t.Fatalf("decided %v", d)
			}
			for held, v := range map[string]any{"a value": problem.Problem{Decision: d}, "a pointer": &problem.Problem{Decision: d}} {
				if body, err := json.Marshal(v); !errors.Is(err, problem.ErrNotRefused) {
					t.Fatalf("held as %s it marshals to %s (error %v)", held, body, err)
				}
			}
			rec := httptest.NewRecorder()
			problem.Write(rec, d)
			if rec.Code != http.StatusInternalServerError || rec.Header().Get("Content-Type") != "application/problem+json" {
				t.Fatalf("status %d, content type %q", rec.Code, rec.Header().Get("Content-Type"))
			}
			if want := `{"type":"about:blank","title":"Internal Server Error","status":500}`; rec.Body.String() != want {
				t.Fatalf("body %s", rec.Body)
			}
		})
	}
}

func TestAProblemMarshalsTheSameHoweverItIsHeld(t *testing.T) {
	p := problem.Problem{Decision: decide(t, func(in *mayi.Inputs) { in.Usage[seats] = mayi.Used(5).Of(5) })}
	value, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	pointer, err := json.Marshal(&p)
	if err != nil {
		t.Fatal(err)
	}
	inside, err := json.Marshal(struct{ P problem.Problem }{p})
	if err != nil {
		t.Fatal(err)
	}
	if string(value) != string(pointer) || string(inside) != `{"P":`+string(value)+`}` {
		t.Fatalf("value %s\npointer %s\ninside %s", value, pointer, inside)
	}
}

// Guard with Allowed: it is false for a refusal and for no answer alike, and Write turns
// no answer into a 500, so a request is served only on a yes.
func ExampleWrite() {
	invite := func(w http.ResponseWriter, in mayi.Inputs) {
		d, _ := mayi.Decide(membersInvite, studio, in)
		if !d.Allowed() {
			problem.Write(w, d)
			return
		}
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, "invited")
	}

	in := mayi.Inputs{
		Permission: mayi.Permitted,
		Standing:   mayi.Standing{Stage: "active"},
		Features:   mayi.Features(sso),
		Usage:      map[mayi.Limit]mayi.Usage{seats: mayi.Used(5).Of(5)},
	}
	for _, change := range []func(){
		func() {},
		func() { in.Usage[seats] = mayi.Used(4).Of(5) },
		func() { in.Standing = mayi.Standing{} },
	} {
		change()
		rec := httptest.NewRecorder()
		invite(rec, in)
		fmt.Println(rec.Code, rec.Body)
	}
	// Output:
	// 403 {"type":"https://shutthegoatup.com/mayi/problems/quota","title":"Limit reached","status":403,"quota":{"name":"seats","used":5,"hardLimit":5}}
	// 201 invited
	// 500 {"type":"about:blank","title":"Internal Server Error","status":500}
}
