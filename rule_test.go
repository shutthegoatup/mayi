package mayi_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shutthegoatup/mayi"
)

type signInFacts struct {
	MaxAge int64 `json:"maxAge"`
}

func signIn() *mayi.Rule[time.Duration, time.Duration, signInFacts] {
	return &mayi.Rule[time.Duration, time.Duration, signInFacts]{
		Reason: "sign_in", Title: "Sign in again", Type: "https://app.example/problems/sign-in",
		Refuse: func(most, age time.Duration) (*signInFacts, error) {
			if age <= most {
				return nil, nil
			}
			return &signInFacts{int64(most.Seconds())}, nil
		},
	}
}

func region() *mayi.Rule[struct{}, bool, struct{}] {
	return &mayi.Rule[struct{}, bool, struct{}]{
		Reason: "region", Title: "Not in this region", Type: "urn:app:region",
		Refuse: func(_ struct{}, here bool) (*struct{}, error) {
			if here {
				return nil, nil
			}
			return &struct{}{}, nil
		},
	}
}

func TestAnAppsOwnRulesRefuseInItsOrder(t *testing.T) {
	signIn, region := signIn(), region()
	c := mayi.NewCatalogue(mayi.RuleScope, signIn, mayi.RuleQuota, region)
	keys := c.Limit("keys")
	remove := c.Action("key.delete", "studio", mayi.Write,
		region.Needs(struct{}{}), mayi.Consumes(keys), signIn.Needs(time.Minute), mayi.Within(c.Scope("keys:write")))
	list := c.Action("key.list", "studio", mayi.Read)

	if got, want := c.Reasons(), []mayi.Reason{"permission", "scope", "sign_in", "quota", "region"}; !slices.Equal(got, want) {
		t.Fatalf("reasons %v, want %v", got, want)
	}

	// Everything refuses, and then one thing fewer each time, from the front.
	in := mayi.Inputs{
		Permission: mayi.NotPermitted, Scopes: mayi.Scopes(),
		Usage: map[mayi.Limit]mayi.Usage{keys: mayi.Used(2).Of(2)},
		Own:   []mayi.Known{region.Known(false), signIn.Known(time.Hour)},
	}
	for _, step := range []struct {
		want  string
		allow func()
	}{
		{`{"decision":false,"context":{"reason":"permission"}}`, func() { in.Permission = mayi.Permitted }},
		{`{"decision":false,"context":{"reason":"scope","scope":{"required":"keys:write"}}}`, func() { in.Scopes = mayi.Unscoped() }},
		{`{"decision":false,"context":{"reason":"sign_in","sign_in":{"maxAge":60}}}`, func() { in.Own[1] = signIn.Known(0) }},
		{`{"decision":false,"context":{"reason":"quota","quota":{"name":"keys","used":2,"hardLimit":2}}}`, func() { in.Usage[keys] = mayi.Used(1) }},
		{`{"decision":false,"context":{"reason":"region"}}`, func() { in.Own[0] = region.Known(true) }},
		{yes, func() {}},
	} {
		d, err := mayi.Decide(remove, studio, in)
		if err != nil {
			t.Fatal(err)
		}
		wantWritten(t, []mayi.Decision{d}, step.want)
		facts, ok := signIn.Facts(d)
		if ok != (d.Reason() == "sign_in") || ok && facts.MaxAge != 60 {
			t.Errorf("%v: sign_in's facts are %v, %v", d, facts, ok)
		}
		if _, ok := region.Facts(d); ok != (d.Reason() == "region") {
			t.Errorf("%v: region says it refused: %v", d, ok)
		}
		step.allow()
	}

	// No standing is needed of a catalogue without its rule, nor anything of a rule an action
	// does not name.
	if d, err := mayi.Decide(list, studio, mayi.Inputs{Permission: mayi.Permitted}); err != nil || !d.Allowed() {
		t.Fatalf("decided %v (error %v)", d, err)
	}
}

func TestAnOwnRuleThatIsNotKnownIsNoAnswer(t *testing.T) {
	region, signIn, broken := region(), signIn(), errors.New("broken")
	fails := &mayi.Rule[struct{}, bool, struct{}]{Reason: "fails", Title: "Fails", Type: "urn:app:fails",
		Refuse: func(struct{}, bool) (*struct{}, error) { return &struct{}{}, broken }}
	c := mayi.NewCatalogue(region, signIn, fails)
	here := c.Action("a", "studio", mayi.Write, region.Needs(struct{}{}))
	fail := c.Action("b", "studio", mayi.Write, fails.Needs(struct{}{}))
	for name, tc := range map[string]struct {
		action mayi.Action
		own    []mayi.Known
		want   error
	}{
		"nothing known":        {here, nil, mayi.ErrMissingInput},
		"another rule's known": {here, []mayi.Known{signIn.Known(0)}, mayi.ErrMissingInput},
		"the zero Known":       {here, []mayi.Known{{}}, mayi.ErrMissingInput},
		"a rule that fails":    {fail, []mayi.Known{fails.Known(true)}, broken},
	} {
		d, err := mayi.Decide(tc.action, studio, mayi.Inputs{Permission: mayi.Permitted, Own: tc.own})
		if d != (mayi.Decision{}) || !errors.Is(err, tc.want) {
			t.Errorf("%s: decided %v (error %v), want %v", name, d, err, tc.want)
		}
	}
}

func TestACheckerAsksForAnOwnRuleOncePerTenantOrSubject(t *testing.T) {
	region, signIn := region(), signIn()
	c := mayi.NewCatalogue(mayi.RuleScope, signIn, region)
	write := c.Scope("write")
	edit := c.Action("edit", "studio", mayi.Write, mayi.Within(write), signIn.Needs(time.Minute), region.Needs(struct{}{}))
	read := c.Action("read", "studio", mayi.Read)

	calls := map[string]int{}
	away := errors.New("away")
	var down bool
	src := newWorld().sources()
	src.Permissions = func(_ context.Context, queries []mayi.Located) ([]mayi.Permission, error) {
		answers := make([]mayi.Permission, len(queries))
		for i := range answers {
			answers[i] = mayi.Permitted
		}
		return answers, nil
	}
	src.Scopes = func(_ context.Context, s mayi.Subject) (mayi.ScopeSet, error) {
		calls["scopes "+s.ID]++
		if s == bob {
			return mayi.Scopes(), nil
		}
		return mayi.Unscoped(), nil
	}
	checker := mayi.New(c, src,
		signIn.BySubject(func(_ context.Context, s mayi.Subject) (time.Duration, error) {
			calls["sign_in "+s.ID]++
			return 0, nil
		}),
		region.ByTenant(func(_ context.Context, tenant mayi.Tenant) (bool, error) {
			calls["region "+string(tenant)]++
			if down {
				return true, away
			}
			return tenant == "st_1", nil
		}))
	queries := []mayi.Query{
		ask(alice, edit, studio1), ask(alice, edit, studio2), ask(bob, edit, studio1),
		ask(alice, edit, studio1), ask(alice, read, studio2),
	}

	got, err := checker.CheckAll(context.Background(), queries)
	if err != nil {
		t.Fatal(err)
	}
	const scope = `{"decision":false,"context":{"reason":"scope","scope":{"required":"write"}}}`
	wantWritten(t, got, yes, `{"decision":false,"context":{"reason":"region"}}`, scope, yes, yes)
	for source, n := range calls {
		if n != 1 {
			t.Errorf("%s was asked %d times", source, n)
		}
	}
	if len(calls) != 6 {
		t.Errorf("asked %v", calls)
	}

	down = true
	got, err = checker.CheckAll(context.Background(), queries)
	wantWritten(t, got, noAnswer, noAnswer, scope, noAnswer, yes)
	if !errors.Is(err, away) || !errors.Is(err, mayi.ErrMissingInput) || !strings.Contains(err.Error(), "the region source: away") {
		t.Errorf("error %v", err)
	}
}

func TestARuleThatIsNotWholePanics(t *testing.T) {
	type rule = mayi.Rule[struct{}, bool, struct{}]
	with := func(change func(*rule)) func() {
		return func() { r := region(); change(r); mayi.NewCatalogue(r) }
	}
	other := region()
	own := func(own ...mayi.Source) func() {
		return func() {
			c := mayi.NewCatalogue(other)
			c.Action("a", "studio", mayi.Write, other.Needs(struct{}{}))
			mayi.New(c, newWorld().sources(), own...)
		}
	}
	here := func(context.Context, mayi.Tenant) (bool, error) { return true, nil }
	tests := map[string]func(){
		"no rule":                  func() { mayi.NewCatalogue(nil) },
		"a nil rule":               func() { mayi.NewCatalogue((*rule)(nil)) },
		"no reason":                with(func(r *rule) { r.Reason = "" }),
		"a reason with a dash":     with(func(r *rule) { r.Reason = "two-factor" }),
		"no title":                 with(func(r *rule) { r.Title = "" }),
		"no type":                  with(func(r *rule) { r.Type = "" }),
		"a relative type":          with(func(r *rule) { r.Type = "/problems/region" }),
		"a type of mayi's":         with(func(r *rule) { r.Type = mayi.ProblemTypePrefix + "region" }),
		"nothing to refuse with":   with(func(r *rule) { r.Refuse = nil }),
		"one rule twice":           func() { mayi.NewCatalogue(mayi.RuleQuota, mayi.RuleQuota) },
		"one reason for two rules": func() { mayi.NewCatalogue(region(), region()) },
		"one type for two rules": func() {
			r := region()
			r.Reason = "elsewhere"
			mayi.NewCatalogue(region(), r)
		},
		"facts that are not a struct": func() {
			mayi.NewCatalogue(&mayi.Rule[struct{}, bool, string]{Reason: "x", Title: "X", Type: "urn:x",
				Refuse: func(struct{}, bool) (*string, error) { return nil, nil }})
		},
		"an action that needs a rule left out": func() {
			mayi.NewCatalogue().Action("a", "studio", mayi.Write, region().Needs(struct{}{}))
		},
		"an action that needs one of mayi's left out": func() {
			c := mayi.NewCatalogue(mayi.RuleStanding)
			c.Action("a", "studio", mayi.Write, mayi.Consumes(c.Limit("l")))
		},
		"two needs of one rule": func() {
			r := region()
			mayi.NewCatalogue(r).Action("a", "studio", mayi.Write, r.Needs(struct{}{}), r.Needs(struct{}{}))
		},
		"a scope OAuth does not allow": func() { mayi.NewCatalogue().Scope(`a "b"`) },
		"a scope declared twice":       func() { c := mayi.NewCatalogue(); c.Scope("s"); c.Scope("s") },
		"a scope not declared":         func() { mayi.NewCatalogue().Action("a", "studio", mayi.Write, mayi.Within(mayi.Scope{})) },
		"a scope of another catalogue": func() {
			mayi.NewCatalogue().Action("a", "studio", mayi.Write, mayi.Within(mayi.NewCatalogue().Scope("s")))
		},
		"no scopes source": func() {
			c := mayi.NewCatalogue()
			c.Action("a", "studio", mayi.Write, mayi.Within(c.Scope("s")))
			mayi.New(c, newWorld().sources())
		},
		"no source":                    own(),
		"two sources":                  own(other.ByTenant(here), other.ByTenant(here)),
		"a source with no function":    own(other.ByTenant(nil)),
		"a subject source with none":   own(other.BySubject(nil)),
		"the zero Source":              own(mayi.Source{}),
		"a source for a rule left out": own(other.ByTenant(here), region().ByTenant(here)),
	}
	for _, name := range []string{"permission", "quota", "allowed", "children", "context", "decision", "detail", "do", "error",
		"instance", "key", "metadata", "on", "reason", "ref", "status", "title", "type"} {
		tests["a reason named "+name] = with(func(r *rule) { r.Reason = mayi.Reason(name) })
	}
	for name, try := range tests {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if msg, ok := recover().(string); !ok || !strings.HasPrefix(msg, "mayi: ") {
					t.Fatalf("panicked with %q", msg)
				}
			}()
			try()
		})
	}
}

// Whoever read the JSON back would allow what a rule that is not in it refuses.
func TestACatalogueWithRulesOfItsOwnIsNotWritten(t *testing.T) {
	for _, c := range []*mayi.Catalogue{mayi.NewCatalogue(region()), mayi.NewCatalogue(mayi.RuleQuota, mayi.RuleStanding)} {
		if b, err := json.Marshal(c); err == nil {
			t.Errorf("written as %s", b)
		}
	}
}

// An app's own reason: some actions need a recent sign-in.
func ExampleRule() {
	recent := &mayi.Rule[time.Duration, time.Duration, struct{}]{
		Reason: "sign_in",
		Title:  "Sign in again",
		Type:   "https://app.example/problems/sign-in",
		Refuse: func(most, since time.Duration) (*struct{}, error) {
			if since <= most {
				return nil, nil
			}
			return &struct{}{}, nil
		},
	}
	catalogue := mayi.NewCatalogue(recent, mayi.RuleStanding)
	remove := catalogue.Action("studio.delete", "studio", mayi.Write, recent.Needs(10*time.Minute))

	d, err := mayi.Decide(remove, mayi.Resource{Type: "studio", ID: "st_9"}, mayi.Inputs{
		Permission: mayi.Permitted,
		Standing:   mayi.Standing{Stage: "active"},
		Own:        []mayi.Known{recent.Known(time.Hour)},
	})
	fmt.Println(d, err)
	fmt.Println(catalogue.Reasons())
	// Output:
	// refused: sign_in <nil>
	// [permission sign_in standing]
}
