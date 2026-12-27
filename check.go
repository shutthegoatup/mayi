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

	// Scopes is what the token the subject is acting through holds, or [Unscoped] if none
	// limits them. It is needed if an action needs a scope.
	//
	// The token of the request in ctx is the caller's, and a check may be about somebody
	// else. Give its scopes only for the subject it was issued to, and the zero ScopeSet,
	// which is not known, for anyone whose token is not to hand.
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
}

// New makes a Checker for the catalogue's actions. It panics if a source that the
// catalogue's actions need is missing.
func New(cat *Catalogue, src Sources) *Checker {
	if cat == nil {
		panic("mayi: a checker needs a catalogue")
	}
	if src.Tenants == nil || src.Permissions == nil {
		panic("mayi: a checker needs the Tenants and Permissions sources")
	}
	for _, a := range cat.actions {
		if _, ok := a.Scope(); ok && src.Scopes == nil {
			panic(fmt.Sprintf("mayi: action %q needs a scope, and there is no Scopes source", a.name))
		}
		if a.access != Exempt && src.Standing == nil {
			panic(fmt.Sprintf("mayi: action %q is not Exempt, and there is no Standing source", a.name))
		}
		if _, ok := a.Feature(); ok && src.Features == nil {
			panic(fmt.Sprintf("mayi: action %q needs a feature, and there is no Features source", a.name))
		}
		if _, ok := a.Limit(); ok && src.Usage == nil {
			panic(fmt.Sprintf("mayi: action %q counts against a limit, and there is no Usage source", a.name))
		}
	}
	return &Checker{cat: cat, src: src}
}

// Catalogue is the catalogue whose actions the checker answers.
func (c *Checker) Catalogue() *Catalogue { return c.cat }

// Check answers one query. An error means there is no answer, which is not a refusal:
// serve the request only if the decision is Allowed.
func (c *Checker) Check(ctx context.Context, q Query) (Decision, error) {
	decisions, err := c.CheckAll(ctx, []Query{q})
	return decisions[0], err
}

// subjectScopes is what the source said of one subject's token, or why it is not known.
type subjectScopes struct {
	held ScopeSet
	err  error
}

// tenantFacts is what the sources said of one tenant, and what its checks need of them.
type tenantFacts struct {
	needsStanding, needsFeatures bool
	limits                       []Limit

	in     Inputs
	causes map[input]error
}

// CheckAll answers every query, in the order asked. The error says why each query that
// has no answer has none, and is nil if all were answered: one query without an answer
// does not take the others' answers away.
//
// Whatever the number of queries, Tenants and Permissions are each asked once, Scopes
// once for each subject, and Standing, Features and Usage once for each tenant, and only for
// what permitted checks need.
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

	scopes := map[Subject]subjectScopes{}
	facts := map[Tenant]*tenantFacts{}
	var order []Tenant
	for _, i := range live {
		q := queries[i]
		if permissions[q] != Permitted {
			continue
		}
		if _, ok := q.Action.Scope(); ok {
			if _, asked := scopes[q.Subject]; !asked {
				scopes[q.Subject] = c.scopes(ctx, q.Subject)
			}
		}
		t := tenants[q.Resource]
		f := facts[t]
		if f == nil {
			f = &tenantFacts{causes: map[input]error{}}
			facts[t] = f
			order = append(order, t)
		}
		f.needsStanding = f.needsStanding || q.Action.access != Exempt
		if _, ok := q.Action.Feature(); ok {
			f.needsFeatures = true
		}
		if l, ok := q.Action.Limit(); ok && !contains(f.limits, l) {
			f.limits = append(f.limits, l)
		}
	}
	for _, t := range order {
		c.ask(ctx, t, facts[t])
	}

	for _, i := range live {
		q := queries[i]
		in := Inputs{Permission: permissions[q]}
		causes := map[input]error{inputPermission: errors.Join(tenantsErr, permissionsErr)}
		if s, ok := scopes[q.Subject]; ok {
			in.Scopes, causes[inputScopes] = s.held, s.err
		}
		if f := facts[tenants[q.Resource]]; f != nil && in.Permission == Permitted {
			in.Standing, in.Features, in.Usage = f.in.Standing, f.in.Features, f.in.Usage
			for k, v := range f.causes {
				causes[k] = v
			}
		}
		decisions[i], errs[i] = Decide(q.Action, q.Resource, in)
		var missing *missingInputError
		if errors.As(errs[i], &missing) {
			missing.cause = causes[missing.input]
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

// scopes asks what the subject's token holds. On an error it is not known.
func (c *Checker) scopes(ctx context.Context, s Subject) subjectScopes {
	err := errNoSource
	var held ScopeSet
	if c.src.Scopes != nil {
		held, err = c.src.Scopes(ctx, s)
	}
	if err != nil {
		return subjectScopes{err: fmt.Errorf("the %s source: %w", inputScopes, err)}
	}
	return subjectScopes{held: held}
}

// ask fills in what the tenant's permitted checks need. A source that fails leaves its
// input unknown, for Decide to conclude from: a check that does not need it is still
// answered.
func (c *Checker) ask(ctx context.Context, t Tenant, f *tenantFacts) {
	if f.needsStanding {
		f.causes[inputStanding] = errNoSource
		if c.src.Standing != nil {
			f.in.Standing, f.causes[inputStanding] = c.src.Standing(ctx, t)
		}
		if f.causes[inputStanding] != nil {
			f.in.Standing = Standing{}
		}
	}
	if f.needsFeatures {
		f.causes[inputFeatures] = errNoSource
		if c.src.Features != nil {
			f.in.Features, f.causes[inputFeatures] = c.src.Features(ctx, t)
		}
		if f.causes[inputFeatures] != nil {
			f.in.Features = FeatureSet{}
		}
	}
	if len(f.limits) > 0 {
		f.causes[inputUsage] = errNoSource
		if c.src.Usage != nil {
			f.in.Usage, f.causes[inputUsage] = c.src.Usage(ctx, t, f.limits)
		}
		if f.causes[inputUsage] != nil {
			f.in.Usage = nil
		}
	}
	for in, cause := range f.causes {
		if cause != nil {
			f.causes[in] = fmt.Errorf("the %s source: %w", in, cause)
		}
	}
}

func contains(limits []Limit, l Limit) bool {
	for _, have := range limits {
		if have == l {
			return true
		}
	}
	return false
}
