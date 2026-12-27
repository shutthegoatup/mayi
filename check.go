package mayi

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

// Subject is who is asking.
type Subject struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

// Tenant names the tenant a resource belongs to: the account whose standing, plan and
// usage a check is decided against. It is the app's own identifier.
type Tenant string

// Query is one check: may this subject do this action to this resource?
type Query struct {
	Subject  Subject
	Action   Action
	Resource Resource
}

// Located is a query with the tenant its resource belongs to, as [Sources.Tenants] found it.
type Located struct {
	Query
	Tenant Tenant
}

// Sources are where a [Checker] learns what it decides from. Each answers from what the
// server knows, never from what a client sent. A source that cannot answer returns an
// error or a zero value: either leaves the checks that need it without an answer, which is
// never a refusal.
type Sources struct {
	// Tenants finds the tenant each resource belongs to, in the order asked, and gives ""
	// for a resource it cannot find. Such a resource is never permitted.
	Tenants func(ctx context.Context, resources []Resource) ([]Tenant, error)

	// Permissions says whether each subject may do its action to its resource, in the
	// order asked. It may give answers and an error together: a zero Permission is a
	// query the error left unanswered.
	//
	// It is asked about a resource with no tenant as about any other, so that when it
	// fails, the answers do not say which resources exist. Permitted is then taken as
	// NotPermitted, and so is a zero Permission that comes with no error.
	Permissions func(ctx context.Context, queries []Located) ([]Permission, error)

	// Scopes is what the subject's token holds, or [Unscoped] if no token limits them. It is
	// needed if an action names a scope.
	Scopes func(ctx context.Context, subject Subject) (ScopeSet, error)

	// Standing is where the tenant's billing stands. It is needed unless every action is
	// Exempt.
	Standing func(ctx context.Context, tenant Tenant) (Standing, error)

	// Features is what the tenant's plan includes. It is needed if an action needs a
	// feature.
	Features func(ctx context.Context, tenant Tenant) (FeatureSet, error)

	// Usage is how much the tenant has used of each of these limits. It is needed if an
	// action counts against a limit.
	Usage func(ctx context.Context, tenant Tenant, limits []Limit) (map[Limit]Usage, error)
}

var (
	// ErrNoSubject means the query does not say who is asking.
	ErrNoSubject = errors.New("mayi: the query has no subject")

	errNoSource = errors.New("there is no source for it")
)

// Checker answers checks from its sources.
type Checker struct {
	cat *Catalogue
	src Sources
	own map[AnyRule]Source
}

// New makes a Checker for the catalogue's actions, with a source for each rule of the app's
// own that they need. It panics if a source that they need is missing.
func New(cat *Catalogue, src Sources, own ...Source) *Checker {
	if cat == nil {
		panic("mayi: a checker needs a catalogue")
	}
	if src.Tenants == nil || src.Permissions == nil {
		panic("mayi: a checker needs the Tenants and Permissions sources")
	}
	c := &Checker{cat: cat, src: src, own: map[AnyRule]Source{}}
	for _, s := range own {
		if s.byTenant == nil && s.bySubject == nil {
			panic("mayi: a source has no function to ask")
		}
		if !slices.Contains(cat.rules, s.rule) {
			panic(fmt.Sprintf("mayi: there is a source for %q, which is not a rule of the catalogue's", s.rule.reason()))
		}
		if _, twice := c.own[s.rule]; twice {
			panic(fmt.Sprintf("mayi: %q has two sources", s.rule.reason()))
		}
		c.own[s.rule] = s
	}
	for _, a := range cat.actions {
		for _, step := range a.declared.steps {
			if !c.has(step.rule) {
				panic(fmt.Sprintf("mayi: action %q needs the %s source, and there is none", a.name, inputOf(step.rule)))
			}
		}
	}
	return c
}

// has reports whether there is a source for what the rule needs to know.
func (c *Checker) has(r AnyRule) bool {
	switch r {
	case RuleScope:
		return c.src.Scopes != nil
	case RuleStanding:
		return c.src.Standing != nil
	case RuleEntitlement:
		return c.src.Features != nil
	case RuleQuota:
		return c.src.Usage != nil
	}
	_, ok := c.own[r]
	return ok
}

// Catalogue is the catalogue whose actions the checker answers.
func (c *Checker) Catalogue() *Catalogue { return c.cat }

// Check answers one query. An error means there is no answer, which is not a refusal:
// serve the request only if the decision is Allowed.
func (c *Checker) Check(ctx context.Context, q Query) (Decision, error) {
	decisions, err := c.CheckAll(ctx, []Query{q})
	return decisions[0], err
}

// question is what a rule needs to know, of a tenant or of a subject.
type question struct {
	rule    AnyRule
	tenant  Tenant
	subject Subject
}

func (c *Checker) question(r AnyRule, q Query, t Tenant) question {
	if r == RuleScope || c.own[r].bySubject != nil {
		return question{rule: r, subject: q.Subject}
	}
	return question{rule: r, tenant: t}
}

// answer is what a source said, or why it is not known.
type answer struct {
	limits []Limit
	have   any
	err    error
}

// CheckAll answers every query, in the order asked. The error says why each query that
// has no answer has none, and is nil if all were answered: one query without an answer
// does not take the others' answers away.
//
// Whatever the number of queries, Tenants and Permissions are each asked once. Every other
// source is asked once for each tenant, or for each subject if it is about them, and only
// for what permitted checks need.
func (c *Checker) CheckAll(ctx context.Context, queries []Query) ([]Decision, error) {
	decisions := make([]Decision, len(queries))
	errs := make([]error, len(queries))

	var live []int
	for i, q := range queries {
		switch {
		case !c.cat.holds(q.Action):
			errs[i] = ErrUnknownAction
		case q.Resource.Type != q.Action.resource:
			errs[i] = wrongResource(q.Action, q.Resource)
		case q.Subject.Type == "" || q.Subject.ID == "":
			errs[i] = ErrNoSubject
		default:
			live = append(live, i)
		}
	}

	tenants, tenantsErr := c.tenants(ctx, queries, live)
	permissions, permissionsErr := c.permissions(ctx, queries, live, tenants)

	answers := map[question]*answer{}
	var order []question
	for _, i := range live {
		q := queries[i]
		if permissions[q] != Permitted {
			continue
		}
		for _, step := range q.Action.declared.steps {
			ask := c.question(step.rule, q, tenants[q.Resource])
			a := answers[ask]
			if a == nil {
				a = &answer{}
				answers[ask] = a
				order = append(order, ask)
			}
			if l, ok := step.need.(Limit); ok && step.rule == RuleQuota && !slices.Contains(a.limits, l) {
				a.limits = append(a.limits, l)
			}
		}
	}
	for _, ask := range order {
		c.ask(ctx, ask, answers[ask])
	}

	for _, i := range live {
		q := queries[i]
		cause := errors.Join(tenantsErr, permissionsErr)
		decisions[i], errs[i] = decide(q.Action, q.Resource, permissions[q], func(r AnyRule, need any) any {
			a := answers[c.question(r, q, tenants[q.Resource])]
			cause = a.err
			if usage, ok := a.have.(map[Limit]Usage); ok && r == RuleQuota {
				return usage[need.(Limit)]
			}
			return a.have
		})
		var missing *missingInputError
		if errors.As(errs[i], &missing) {
			missing.cause = cause
		}
	}

	for i, q := range queries {
		if errs[i] != nil {
			errs[i] = fmt.Errorf("check %d, %q on %s %q: %w", i, q.Action.name, q.Resource.Type, q.Resource.ID, errs[i])
		}
	}
	return decisions, errors.Join(errs...)
}

// tenants finds the tenant of each live query's resource. On an error none is known.
func (c *Checker) tenants(ctx context.Context, queries []Query, live []int) (map[Resource]Tenant, error) {
	var resources []Resource
	seen := map[Resource]bool{}
	for _, i := range live {
		if r := queries[i].Resource; !seen[r] {
			seen[r] = true
			resources = append(resources, r)
		}
	}
	if len(resources) == 0 {
		return nil, nil
	}
	// A copy, since the source may reorder what it is given and the answers go by place.
	found, err := c.src.Tenants(ctx, slices.Clone(resources))
	if err == nil && len(found) != len(resources) {
		err = fmt.Errorf("it answered for %d of %d resources", len(found), len(resources))
	}
	if err != nil {
		return nil, fmt.Errorf("the tenants source: %w", err)
	}
	tenants := make(map[Resource]Tenant, len(resources))
	for i, r := range resources {
		tenants[r] = found[i]
	}
	return tenants, nil
}

// permissions asks once for the distinct live queries. A resource with no tenant was not
// found, and nobody is permitted anything on it. A nil tenants map means the tenants are not
// known, and then neither is any permission.
func (c *Checker) permissions(ctx context.Context, queries []Query, live []int, tenants map[Resource]Tenant) (map[Query]Permission, error) {
	permissions := map[Query]Permission{}
	if tenants == nil {
		return permissions, nil
	}
	var asked []Located
	for _, i := range live {
		q := queries[i]
		if _, seen := permissions[q]; seen {
			continue
		}
		permissions[q] = 0
		asked = append(asked, Located{Query: q, Tenant: tenants[q.Resource]})
	}
	if len(asked) == 0 {
		return permissions, nil
	}
	answers, err := c.src.Permissions(ctx, slices.Clone(asked))
	if len(answers) != len(asked) {
		if err == nil {
			err = fmt.Errorf("it answered %d of %d queries", len(answers), len(asked))
		}
		answers = nil
	}
	for i, answer := range answers {
		if asked[i].Tenant == "" && (answer == Permitted || err == nil) {
			answer = NotPermitted
		}
		permissions[asked[i].Query] = answer
	}
	if err != nil {
		err = fmt.Errorf("the permissions source: %w", err)
	}
	return permissions, err
}

// ask asks the source of one question. One that fails leaves its answer unknown, for decide
// to conclude from: a check refused before it is needed is still answered.
func (c *Checker) ask(ctx context.Context, q question, a *answer) {
	own := c.own[q.rule]
	switch {
	case !c.has(q.rule):
		a.err = errNoSource
	case q.rule == RuleScope:
		a.have, a.err = c.src.Scopes(ctx, q.subject)
	case q.rule == RuleStanding:
		a.have, a.err = c.src.Standing(ctx, q.tenant)
	case q.rule == RuleEntitlement:
		a.have, a.err = c.src.Features(ctx, q.tenant)
	case q.rule == RuleQuota:
		a.have, a.err = c.src.Usage(ctx, q.tenant, a.limits)
	case own.bySubject != nil:
		a.have, a.err = own.bySubject(ctx, q.subject)
	default:
		a.have, a.err = own.byTenant(ctx, q.tenant)
	}
	if a.err != nil {
		a.have, a.err = unknown{}, fmt.Errorf("the %s source: %w", inputOf(q.rule), a.err)
	}
}
