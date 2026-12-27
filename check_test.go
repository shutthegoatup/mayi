package mayi_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/shutthegoatup/mayi"
)

var (
	alice = mayi.Subject{Type: "user", ID: "alice"}
	bob   = mayi.Subject{Type: "user", ID: "bob"}

	studio1 = mayi.Resource{Type: "studio", ID: "st_1"}
	studio2 = mayi.Resource{Type: "studio", ID: "st_2"}
	missing = mayi.Resource{Type: "studio", ID: "st_404"}
	p1      = mayi.Resource{Type: "project", ID: "p_1"}
	p2      = mayi.Resource{Type: "project", ID: "p_2"}

	readOnly = mayi.Standing{Stage: "read_only", Blocks: []mayi.Block{mayi.BlockWrites}}
)

// world is what an app's sources know, and a count of what they were asked.
type world struct {
	tenants  map[mayi.Resource]mayi.Tenant
	denied   map[mayi.Query]bool
	standing map[mayi.Tenant]mayi.Standing
	features map[mayi.Tenant]mayi.FeatureSet
	usage    map[mayi.Tenant]map[mayi.Limit]mayi.Usage

	down  map[string]error
	calls map[string]int

	askedResources []mayi.Resource
	askedQueries   []mayi.Located
	askedLimits    map[mayi.Tenant][]mayi.Limit
}

// Two studios with a project each. Alice may do everything; Bob may do nothing in the
// second. Both are in good standing, on a plan with sso, with a seat left.
func newWorld() *world {
	w := &world{
		tenants:  map[mayi.Resource]mayi.Tenant{studio1: "st_1", studio2: "st_2", p1: "st_1", p2: "st_2"},
		denied:   map[mayi.Query]bool{},
		standing: map[mayi.Tenant]mayi.Standing{"st_1": active, "st_2": active},
		features: map[mayi.Tenant]mayi.FeatureSet{"st_1": mayi.Features(sso), "st_2": mayi.Features(sso)},
		usage: map[mayi.Tenant]map[mayi.Limit]mayi.Usage{
			"st_1": {seats: mayi.Used(4).Of(5)},
			"st_2": {seats: mayi.Used(4).Of(5)},
		},
		down:        map[string]error{},
		calls:       map[string]int{},
		askedLimits: map[mayi.Tenant][]mayi.Limit{},
	}
	for _, a := range cat.Actions() {
		for _, r := range []mayi.Resource{studio2, p2} {
			w.denied[mayi.Query{Subject: bob, Action: a, Resource: r}] = true
		}
	}
	return w
}

func (w *world) sources() mayi.Sources {
	return mayi.Sources{
		Tenants: func(_ context.Context, resources []mayi.Resource) ([]mayi.Tenant, error) {
			w.calls["tenants"]++
			w.askedResources = append(w.askedResources, resources...)
			if err := w.down["tenants"]; err != nil {
				return nil, err
			}
			found := make([]mayi.Tenant, len(resources))
			for i, r := range resources {
				found[i] = w.tenants[r]
			}
			return found, nil
		},
		Permissions: func(_ context.Context, queries []mayi.Located) ([]mayi.Permission, error) {
			w.calls["permissions"]++
			w.askedQueries = append(w.askedQueries, queries...)
			if err := w.down["permissions"]; err != nil {
				return nil, err
			}
			answers := make([]mayi.Permission, len(queries))
			for i, q := range queries {
				answers[i] = mayi.Permitted
				if w.denied[q.Query] {
					answers[i] = mayi.NotPermitted
				}
			}
			return answers, nil
		},
		Standing: func(_ context.Context, t mayi.Tenant) (mayi.Standing, error) {
			w.calls["standing "+string(t)]++
			return w.standing[t], w.down["standing"]
		},
		Features: func(_ context.Context, t mayi.Tenant) (mayi.FeatureSet, error) {
			w.calls["features "+string(t)]++
			return w.features[t], w.down["features"]
		},
		Usage: func(_ context.Context, t mayi.Tenant, limits []mayi.Limit) (map[mayi.Limit]mayi.Usage, error) {
			w.calls["usage "+string(t)]++
			w.askedLimits[t] = append(w.askedLimits[t], limits...)
			return w.usage[t], w.down["usage"]
		},
	}
}

func (w *world) checker() *mayi.Checker { return mayi.New(cat, w.sources()) }

func ask(s mayi.Subject, a mayi.Action, r mayi.Resource) mayi.Query {
	return mayi.Query{Subject: s, Action: a, Resource: r}
}

// written is a decision as it goes on the wire, which says everything a decision holds.
func written(t *testing.T, d mayi.Decision) string {
	t.Helper()
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const (
	yes          = `{"decision":true}`
	notPermitted = `{"decision":false,"context":{"reason":"permission"}}`
	noAnswer     = `{"decision":false,"context":{"error":{"message":"no answer"}}}`
)

func wantWritten(t *testing.T, got []mayi.Decision, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%d decisions, want %d", len(got), len(want))
	}
	for i := range want {
		if w := written(t, got[i]); w != want[i] {
			t.Errorf("check %d\n got %s\nwant %s", i, w, want[i])
		}
	}
}

func TestTwentyFiveChecksAskEachSourceOnceForEachTenant(t *testing.T) {
	w := newWorld()
	w.usage["st_2"][seats] = mayi.Used(5).Of(5)
	var queries []mayi.Query
	var want []string
	for i := range 25 {
		switch i % 5 {
		case 0:
			queries, want = append(queries, ask(alice, membersInvite, studio1)), append(want, yes)
		case 1:
			queries, want = append(queries, ask(alice, membersInvite, studio2)),
				append(want, `{"decision":false,"context":{"reason":"quota","quota":{"name":"seats","used":5,"hardLimit":5}}}`)
		case 2:
			queries, want = append(queries, ask(alice, ssoSet, studio1)), append(want, yes)
		case 3:
			queries, want = append(queries, ask(bob, projectUpdate, p2)), append(want, notPermitted)
		case 4:
			queries, want = append(queries, ask(alice, projectUpdate, p2)), append(want, yes)
		}
	}

	got, err := w.checker().CheckAll(context.Background(), queries)
	if err != nil {
		t.Fatal(err)
	}
	wantWritten(t, got, want...)

	wantCalls := map[string]int{
		"tenants": 1, "permissions": 1,
		"standing st_1": 1, "standing st_2": 1,
		"features st_1": 1,
		"usage st_1":    1, "usage st_2": 1,
	}
	if !reflect.DeepEqual(w.calls, wantCalls) {
		t.Errorf("the sources were asked %v, want %v", w.calls, wantCalls)
	}
	if want := []mayi.Resource{studio1, studio2, p2}; !slices.Equal(w.askedResources, want) {
		t.Errorf("tenants were asked for %v, want each resource once: %v", w.askedResources, want)
	}
	if len(w.askedQueries) != 5 {
		t.Errorf("permissions were asked %d queries, want each of the 5 once", len(w.askedQueries))
	}
	for _, q := range w.askedQueries {
		if q.Tenant != w.tenants[q.Resource] {
			t.Errorf("permissions were asked about %v in tenant %q", q.Resource, q.Tenant)
		}
	}
	for tenant, limits := range w.askedLimits {
		if !slices.Equal(limits, []mayi.Limit{seats}) {
			t.Errorf("usage of %s was asked for %v, want seats once", tenant, limits)
		}
	}
}

func TestASourceNoPermittedCheckNeedsIsNotAsked(t *testing.T) {
	for name, tc := range map[string]struct {
		queries []mayi.Query
		asked   []string
	}{
		"nobody is permitted": {
			[]mayi.Query{ask(bob, membersInvite, studio2), ask(bob, ssoSet, studio2)},
			nil,
		},
		"only an exempt action": {
			[]mayi.Query{ask(alice, invoicePay, studio1), ask(bob, membersInvite, studio2)},
			nil,
		},
		"no feature and no limit": {
			[]mayi.Query{ask(alice, projectUpdate, p1)},
			[]string{"standing st_1"},
		},
		"a feature and no limit": {
			[]mayi.Query{ask(alice, ssoSet, studio1)},
			[]string{"standing st_1", "features st_1"},
		},
		"a limit and no feature": {
			[]mayi.Query{ask(alice, membersInvite, studio1)},
			[]string{"standing st_1", "usage st_1"},
		},
		"a resource that cannot be found": {
			[]mayi.Query{ask(alice, membersInvite, missing)},
			nil,
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			if _, err := w.checker().CheckAll(context.Background(), tc.queries); err != nil {
				t.Fatal(err)
			}
			var asked []string
			for source := range w.calls {
				if source != "tenants" && source != "permissions" {
					asked = append(asked, source)
				}
			}
			slices.Sort(asked)
			want := slices.Sorted(slices.Values(tc.asked))
			if !slices.Equal(asked, want) {
				t.Fatalf("asked %v, want %v", asked, want)
			}
		})
	}
}

// A source that is down takes the answer from the checks that need it and from no others:
// someone locked out for not paying can still pay while the billing source is down.
func TestAnOutageLeavesOnlyTheChecksThatNeedItWithoutAnAnswer(t *testing.T) {
	queries := []mayi.Query{
		ask(alice, invoicePay, studio1),    // exempt: needs only permission
		ask(alice, projectUpdate, p1),      // needs standing
		ask(alice, ssoSet, studio1),        // needs standing and features
		ask(alice, membersInvite, studio1), // needs standing and usage
		ask(bob, membersInvite, studio2),   // not permitted
		ask(alice, membersInvite, missing), // cannot be found
	}
	for source, want := range map[string][]string{
		"standing":    {yes, noAnswer, noAnswer, noAnswer, notPermitted, notPermitted},
		"features":    {yes, yes, noAnswer, yes, notPermitted, notPermitted},
		"usage":       {yes, yes, yes, noAnswer, notPermitted, notPermitted},
		"permissions": {noAnswer, noAnswer, noAnswer, noAnswer, noAnswer, noAnswer},
		"tenants":     {noAnswer, noAnswer, noAnswer, noAnswer, noAnswer, noAnswer},
	} {
		t.Run(source, func(t *testing.T) {
			outage := fmt.Errorf("the %s database is away", source)
			w := newWorld()
			w.down[source] = outage
			got, err := w.checker().CheckAll(context.Background(), queries)
			wantWritten(t, got, want...)
			if !errors.Is(err, outage) || !errors.Is(err, mayi.ErrMissingInput) {
				t.Fatalf("error %v, want the outage as a missing input", err)
			}
			unanswered := 0
			for _, w := range want {
				if w == noAnswer {
					unanswered++
				}
			}
			if lines := strings.Count(err.Error(), "\n") + 1; lines != unanswered {
				t.Errorf("the error has %d lines for %d checks without an answer:\n%v", lines, unanswered, err)
			}
			if !strings.Contains(err.Error(), "the "+source+" source: the "+source+" database is away") {
				t.Errorf("the error does not name the source: %v", err)
			}
		})
	}
}

// A refusal earlier in the order stands whatever is not known later.
func TestARefusalNeedsNothingThatComesAfterIt(t *testing.T) {
	w := newWorld()
	w.standing["st_1"] = readOnly
	w.down["features"] = errors.New("away")
	w.down["usage"] = errors.New("away")
	got, err := w.checker().CheckAll(context.Background(), []mayi.Query{
		ask(alice, ssoSet, studio1), ask(alice, membersInvite, studio1),
	})
	if err != nil {
		t.Fatal(err)
	}
	standing := `{"decision":false,"context":{"reason":"standing","standing":{"stage":"read_only"}}}`
	wantWritten(t, got, standing, standing)
}

func TestAResourceThatCannotBeFoundIsNotPermitted(t *testing.T) {
	w := newWorld()
	got, err := w.checker().CheckAll(context.Background(), []mayi.Query{
		ask(alice, membersInvite, missing), ask(bob, membersInvite, studio2),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got[0] != got[1] {
		t.Fatalf("a missing resource reads %v and a forbidden one %v: a client can tell them apart", got[0], got[1])
	}
	wantWritten(t, got, notPermitted, notPermitted)
}

// A client that could tell the two apart while the permissions source is down would learn
// which resources exist, whether it asks about them together or alone.
func TestAnOutageDoesNotSayWhichResourcesExist(t *testing.T) {
	for _, resources := range [][]mayi.Resource{{missing}, {studio2}, {missing, studio2}} {
		w := newWorld()
		w.down["permissions"] = errors.New("away")
		var queries []mayi.Query
		var want []string
		for _, r := range resources {
			queries, want = append(queries, ask(bob, membersInvite, r)), append(want, noAnswer)
		}
		got, err := w.checker().CheckAll(context.Background(), queries)
		if err == nil {
			t.Error("the outage was not reported")
		}
		wantWritten(t, got, want...)
	}
}

func TestNobodyIsPermittedAnythingOnAResourceThatCannotBeFound(t *testing.T) {
	for _, tc := range []struct {
		answer mayi.Permission
		err    error
		want   string
	}{
		{mayi.Permitted, nil, notPermitted},
		{mayi.NotPermitted, nil, notPermitted},
		{0, nil, notPermitted},
		{mayi.Permitted, errors.New("some are away"), notPermitted},
		{0, errors.New("some are away"), noAnswer},
	} {
		src := newWorld().sources()
		src.Permissions = func(context.Context, []mayi.Located) ([]mayi.Permission, error) {
			return []mayi.Permission{tc.answer}, tc.err
		}
		got, _ := mayi.New(cat, src).CheckAll(context.Background(), []mayi.Query{ask(alice, membersInvite, missing)})
		wantWritten(t, got, tc.want)
	}
}

func TestPermissionsMayAnswerSomeQueriesAndFailTheRest(t *testing.T) {
	partial := errors.New("one shard is away")
	w := newWorld()
	src := w.sources()
	src.Permissions = func(_ context.Context, queries []mayi.Located) ([]mayi.Permission, error) {
		answers := make([]mayi.Permission, len(queries))
		for i, q := range queries {
			switch q.Resource {
			case studio1:
				answers[i] = mayi.Permitted
			case p1:
				answers[i] = mayi.NotPermitted
			case p2:
				answers[i] = 7
			}
		}
		return answers, partial
	}
	got, err := mayi.New(cat, src).CheckAll(context.Background(), []mayi.Query{
		ask(alice, membersInvite, studio1), ask(alice, projectUpdate, p1),
		ask(alice, membersInvite, studio2), ask(alice, projectUpdate, p2),
	})
	wantWritten(t, got, yes, notPermitted, noAnswer, noAnswer)
	if !errors.Is(err, partial) {
		t.Fatalf("error %v, want the source's", err)
	}
}

func TestASourceThatAnswersTheWrongNumberOfQuestionsAnswersNone(t *testing.T) {
	queries := []mayi.Query{ask(alice, membersInvite, studio1), ask(bob, membersInvite, studio2)}
	for name, breakIt := range map[string]func(*mayi.Sources){
		"too few tenants": func(src *mayi.Sources) {
			src.Tenants = func(context.Context, []mayi.Resource) ([]mayi.Tenant, error) {
				return []mayi.Tenant{"st_1"}, nil
			}
		},
		"too many tenants": func(src *mayi.Sources) {
			src.Tenants = func(context.Context, []mayi.Resource) ([]mayi.Tenant, error) {
				return []mayi.Tenant{"st_1", "st_2", "st_3"}, nil
			}
		},
		"too few permissions": func(src *mayi.Sources) {
			src.Permissions = func(context.Context, []mayi.Located) ([]mayi.Permission, error) {
				return []mayi.Permission{mayi.Permitted}, nil
			}
		},
		"too many permissions": func(src *mayi.Sources) {
			src.Permissions = func(context.Context, []mayi.Located) ([]mayi.Permission, error) {
				return []mayi.Permission{mayi.Permitted, mayi.Permitted, mayi.Permitted}, nil
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			src := newWorld().sources()
			breakIt(&src)
			got, err := mayi.New(cat, src).CheckAll(context.Background(), queries)
			wantWritten(t, got, noAnswer, noAnswer)
			if !errors.Is(err, mayi.ErrMissingInput) || !strings.Contains(err.Error(), "it answered") {
				t.Fatalf("error %v", err)
			}
		})
	}
}

func TestASourceThatReturnsNothingLeavesNoAnswer(t *testing.T) {
	for name, forget := range map[string]func(*world){
		"no standing":           func(w *world) { delete(w.standing, "st_1") },
		"no plan":               func(w *world) { delete(w.features, "st_1") },
		"no usage":              func(w *world) { delete(w.usage, "st_1") },
		"usage of other things": func(w *world) { w.usage["st_1"] = map[mayi.Limit]mayi.Usage{} },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			forget(w)
			d, err := mayi.New(cat, w.sources()).Check(context.Background(), ask(alice, ssoAndSeats, studio1))
			if d.Allowed() || d.Refused() || !errors.Is(err, mayi.ErrMissingInput) {
				t.Fatalf("decided %v (error %v), want no answer", d, err)
			}
		})
	}
}

func TestWhatTheCatalogueCannotAnswerHasNoAnswer(t *testing.T) {
	other := mayi.NewCatalogue()
	theirs := other.Action("members.invite", "studio", mayi.Read)
	for name, tc := range map[string]struct {
		query mayi.Query
		want  error
	}{
		"the zero action":            {ask(alice, mayi.Action{}, studio1), mayi.ErrUnknownAction},
		"another catalogue's action": {ask(alice, theirs, studio1), mayi.ErrUnknownAction},
		"the wrong type of resource": {ask(alice, membersInvite, p1), mayi.ErrWrongResource},
		"no subject":                 {ask(mayi.Subject{}, membersInvite, studio1), mayi.ErrNoSubject},
		"a subject with no id":       {ask(mayi.Subject{Type: "user"}, membersInvite, studio1), mayi.ErrNoSubject},
		"a subject with no type":     {ask(mayi.Subject{ID: "alice"}, membersInvite, studio1), mayi.ErrNoSubject},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			got, err := w.checker().CheckAll(context.Background(), []mayi.Query{
				ask(alice, membersInvite, studio1), tc.query, ask(bob, membersInvite, studio2),
			})
			wantWritten(t, got, yes, noAnswer, notPermitted)
			if !errors.Is(err, tc.want) || strings.Contains(err.Error(), "\n") {
				t.Fatalf("error %v, want only %v", err, tc.want)
			}
			if !strings.HasPrefix(err.Error(), "check 1, ") {
				t.Errorf("the error does not say which check: %v", err)
			}
			if len(w.askedQueries) != 2 || len(w.askedResources) != 2 {
				t.Errorf("the sources were asked about a check the catalogue cannot answer: %v %v", w.askedResources, w.askedQueries)
			}

			d, err := w.checker().Check(context.Background(), tc.query)
			if d != (mayi.Decision{}) || !errors.Is(err, tc.want) {
				t.Fatalf("Check decided %v (error %v)", d, err)
			}
		})
	}
}

func TestNoQueriesAskNothing(t *testing.T) {
	w := newWorld()
	got, err := w.checker().CheckAll(context.Background(), nil)
	if err != nil || len(got) != 0 || len(w.calls) != 0 {
		t.Fatalf("decided %v (error %v) after asking %v", got, err, w.calls)
	}
}

func TestACheckerNeedsTheSourcesItsCatalogueNeeds(t *testing.T) {
	plain := mayi.NewCatalogue()
	plain.Action("invoice.pay", "studio", mayi.Exempt)
	both := mayi.Sources{
		Tenants:     func(context.Context, []mayi.Resource) ([]mayi.Tenant, error) { return nil, nil },
		Permissions: func(context.Context, []mayi.Located) ([]mayi.Permission, error) { return nil, nil },
	}
	if mayi.New(plain, both).Catalogue() != plain {
		t.Fatal("a checker of exempt actions needs only tenants and permissions, and keeps its catalogue")
	}

	for name, make := range map[string]func(){
		"no catalogue":   func() { mayi.New(nil, newWorld().sources()) },
		"no tenants":     func() { src := newWorld().sources(); src.Tenants = nil; mayi.New(plain, src) },
		"no permissions": func() { src := newWorld().sources(); src.Permissions = nil; mayi.New(plain, src) },
		"no standing":    func() { src := newWorld().sources(); src.Standing = nil; mayi.New(cat, src) },
		"no features":    func() { src := newWorld().sources(); src.Features = nil; mayi.New(cat, src) },
		"no usage":       func() { src := newWorld().sources(); src.Usage = nil; mayi.New(cat, src) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if r := recover(); r == nil {
					t.Fatal("it was accepted")
				} else if msg, ok := r.(string); !ok || !strings.HasPrefix(msg, "mayi: ") {
					t.Fatalf("panicked with %v", r)
				}
			}()
			make()
		})
	}
}

// An action declared after the checker was made, which needs a source it was made without.
func TestAnActionWithNoSourceForWhatItNeedsHasNoAnswer(t *testing.T) {
	late := mayi.NewCatalogue()
	src := newWorld().sources()
	src.Standing, src.Features, src.Usage = nil, nil, nil
	checker := mayi.New(late, src)
	for name, a := range map[string]mayi.Action{
		"standing": late.Action("a", "studio", mayi.Write),
		"features": late.Action("b", "studio", mayi.Exempt, mayi.Needs(late.Feature("f"))),
		"usage":    late.Action("c", "studio", mayi.Exempt, mayi.Consumes(late.Limit("l"))),
	} {
		d, err := checker.Check(context.Background(), ask(alice, a, studio1))
		if d != (mayi.Decision{}) || !errors.Is(err, mayi.ErrMissingInput) || !strings.Contains(err.Error(), "the "+name+" source: there is no source for it") {
			t.Errorf("%s: decided %v (error %v)", name, d, err)
		}
	}
}

// However the checks are batched and whatever is down, each is answered as Decide answers
// it from what the sources know.
func TestCheckAllDecidesAsDecideDoes(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	pick := func(n int) int { return rng.IntN(n) }
	subjects := []mayi.Subject{alice, bob}
	resources := []mayi.Resource{studio1, studio2, missing, p1, p2}
	standings := []mayi.Standing{{}, active, readOnly, {Stage: "locked", Blocks: []mayi.Block{mayi.BlockEntitlement}}, {Stage: "odd", Blocks: []mayi.Block{"odd"}}}
	plans := []mayi.FeatureSet{{}, mayi.Features(), mayi.Features(sso)}
	usages := []mayi.Usage{{}, mayi.Used(9), mayi.Used(4).Of(5), mayi.Used(5).Of(5)}
	sources := []string{"tenants", "permissions", "standing", "features", "usage"}

	checked := 0
	for range 400 {
		w := newWorld()
		for _, tenant := range []mayi.Tenant{"st_1", "st_2"} {
			w.standing[tenant] = standings[pick(len(standings))]
			w.features[tenant] = plans[pick(len(plans))]
			w.usage[tenant] = map[mayi.Limit]mayi.Usage{seats: usages[pick(len(usages))]}
		}
		if pick(3) == 0 {
			w.down[sources[pick(len(sources))]] = errors.New("away")
		}
		queries := make([]mayi.Query, pick(30))
		for i := range queries {
			a := cat.Actions()[pick(len(cat.Actions()))]
			r := resources[pick(len(resources))]
			if pick(10) > 0 {
				for a.Resource() != r.Type {
					r = resources[pick(len(resources))]
				}
			}
			queries[i] = ask(subjects[pick(2)], a, r)
		}

		got, err := w.checker().CheckAll(context.Background(), queries)
		if len(got) != len(queries) {
			t.Fatalf("%d decisions for %d queries", len(got), len(queries))
		}
		unanswered := 0
		for i, q := range queries {
			tenant := w.tenants[q.Resource]
			in := mayi.Inputs{}
			switch {
			case w.down["tenants"] != nil, w.down["permissions"] != nil:
			case tenant == "", w.denied[q]:
				in.Permission = mayi.NotPermitted
			default:
				in.Permission = mayi.Permitted
			}
			if w.down["standing"] == nil {
				in.Standing = w.standing[tenant]
			}
			if w.down["features"] == nil {
				in.Features = w.features[tenant]
			}
			if w.down["usage"] == nil {
				in.Usage = w.usage[tenant]
			}
			want, wantErr := mayi.Decide(q.Action, q.Resource, in)
			if got[i] != want {
				t.Fatalf("check %d, %s on %v with %+v down %v: decided %v, and Decide says %v (%v)", i, q.Action.Name(), q.Resource, in, w.down, got[i], want, wantErr)
			}
			if wantErr != nil {
				unanswered++
			}
			checked++
		}
		if (err != nil) != (unanswered > 0) {
			t.Fatalf("error %v with %d checks unanswered", err, unanswered)
		}
		for source, n := range w.calls {
			if n != 1 {
				t.Fatalf("%s was asked %d times", source, n)
			}
		}
	}
	if checked < 4000 {
		t.Fatalf("only %d checks were compared", checked)
	}
}

func ExampleChecker_Check() {
	catalogue := mayi.NewCatalogue()
	seats := catalogue.Limit("seats")
	invite := catalogue.Action("members.invite", "studio", mayi.Write, mayi.Consumes(seats))

	may := mayi.New(catalogue, mayi.Sources{
		// Which tenant a resource belongs to: here a studio is its own tenant.
		Tenants: func(_ context.Context, resources []mayi.Resource) ([]mayi.Tenant, error) {
			tenants := make([]mayi.Tenant, len(resources))
			for i, r := range resources {
				tenants[i] = mayi.Tenant(r.ID)
			}
			return tenants, nil
		},
		// The app's own roles: here only u_42 may do anything.
		Permissions: func(_ context.Context, queries []mayi.Located) ([]mayi.Permission, error) {
			answers := make([]mayi.Permission, len(queries))
			for i, q := range queries {
				answers[i] = mayi.NotPermitted
				if q.Subject.ID == "u_42" {
					answers[i] = mayi.Permitted
				}
			}
			return answers, nil
		},
		Standing: func(context.Context, mayi.Tenant) (mayi.Standing, error) {
			return mayi.Standing{Stage: "active"}, nil
		},
		Usage: func(context.Context, mayi.Tenant, []mayi.Limit) (map[mayi.Limit]mayi.Usage, error) {
			return map[mayi.Limit]mayi.Usage{seats: mayi.Used(5).Of(5)}, nil
		},
	})

	studio := mayi.Resource{Type: "studio", ID: "st_9"}
	for _, id := range []string{"u_42", "u_7"} {
		d, err := may.Check(context.Background(), mayi.Query{
			Subject: mayi.Subject{Type: "user", ID: id}, Action: invite, Resource: studio,
		})
		fmt.Println(d, err)
	}
	// Output:
	// refused: quota (seats, 5 of 5) <nil>
	// refused: permission <nil>
}

// A source may sort what it is given, such as to query in order, and still answer in the
// order asked.
func TestASourceMayReorderWhatItIsGiven(t *testing.T) {
	w := newWorld()
	w.standing["st_2"] = readOnly
	src := w.sources()
	tenants, permissions := src.Tenants, src.Permissions
	src.Tenants = func(ctx context.Context, resources []mayi.Resource) ([]mayi.Tenant, error) {
		answers, err := tenants(ctx, resources)
		slices.Reverse(resources)
		return answers, err
	}
	src.Permissions = func(ctx context.Context, queries []mayi.Located) ([]mayi.Permission, error) {
		answers, err := permissions(ctx, queries)
		slices.Reverse(queries)
		return answers, err
	}
	decisions, err := mayi.New(cat, src).CheckAll(context.Background(), []mayi.Query{
		{Subject: alice, Action: membersInvite, Resource: studio1},
		{Subject: alice, Action: membersInvite, Resource: studio2},
		{Subject: bob, Action: membersInvite, Resource: studio2},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !decisions[0].Allowed() || decisions[1].Reason() != mayi.ReasonStanding || decisions[2].Reason() != mayi.ReasonPermission {
		t.Errorf("got %v, want allowed, refused by standing and refused by permission", decisions)
	}
}
