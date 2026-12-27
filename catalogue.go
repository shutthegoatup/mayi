package mayi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"unicode/utf8"
)

// Access is what an action does to its resource. It decides which of a billing standing's
// blocks refuse the action.
type Access uint8

const (
	_ Access = iota
	Read
	Write
	// Change is a change of plan.
	Change
	// Exempt is never refused by standing. Paying, updating a card and cancelling are how a
	// tenant gets out of one.
	Exempt
)

var accessNames = map[Access]string{Read: "read", Write: "write", Change: "change", Exempt: "exempt"}

func (a Access) String() string {
	if name, ok := accessNames[a]; ok {
		return name
	}
	return fmt.Sprintf("Access(%d)", uint8(a))
}

// Feature is something a plan includes. Only [Catalogue.Feature] makes one.
type Feature struct{ name string }

func (f Feature) Name() string { return f.name }

// Limit is something a tenant can use up. Only [Catalogue.Limit] makes one.
type Limit struct{ name string }

func (l Limit) Name() string { return l.name }

// Scope is something a person can let a token do for them. Only [Catalogue.Scope] makes one.
type Scope struct{ name string }

func (s Scope) Name() string { return s.name }

// Action is something a person does to a resource. Only [Catalogue.Action] makes one, so a
// misspelt action does not compile.
type Action struct {
	name, resource string
	access         Access
	scope          Scope
	feature        Feature
	limit          Limit
	declared       *declaration
}

// declaration is what an action needs of each rule, in the catalogue's order. An action
// points at it, so that actions compare with ==.
type declaration struct {
	needs map[AnyRule]any
	steps []step
	err   error
}

type step struct {
	rule AnyRule
	need any
}

func (a *Action) need(r AnyRule, need any) {
	if _, twice := a.declared.needs[r]; twice && a.declared.err == nil {
		a.declared.err = fmt.Errorf("action %q names two needs for the reason %q", a.name, r.reason())
	}
	a.declared.needs[r] = need
}

func (a Action) Name() string { return a.name }

// Resource is the type of resource the action is done to.
func (a Action) Resource() string { return a.resource }

func (a Action) Access() Access { return a.access }

// Scope is the scope a token must hold for the action, if it needs one.
func (a Action) Scope() (Scope, bool) { return a.scope, a.scope != Scope{} }

// Feature is the feature the action needs, if it needs one.
func (a Action) Feature() (Feature, bool) { return a.feature, a.feature != Feature{} }

// Limit is the limit the action counts against, if it counts against one.
func (a Action) Limit() (Limit, bool) { return a.limit, a.limit != Limit{} }

// Catalogue holds the actions an app declares, with the scopes, features and limits they
// name, and the rules that may refuse them.
// Declare them in package variables: a mistake in a declaration panics as the program
// starts.
type Catalogue struct {
	rules    []AnyRule
	scopes   map[string]bool
	actions  []Action
	byName   map[string]Action
	features map[string]bool
	limits   map[string]bool
}

// NewCatalogue makes a catalogue whose actions are refused by these rules, in this order,
// once the person is permitted: that always comes first. With none it has this package's
// own: [RuleScope], [RuleStanding], [RuleEntitlement] and [RuleQuota]. An app with a rule of
// its own names every rule it uses:
//
//	mayi.NewCatalogue(mayi.RuleScope, recentSignIn, mayi.RuleQuota)
//
// Without [RuleStanding] no action's [Access] refuses it. It panics if a rule is not whole,
// or two are for the same reason.
func NewCatalogue(rules ...AnyRule) *Catalogue {
	if len(rules) == 0 {
		rules = standard()
	}
	types := map[string]bool{}
	reasons := map[Reason]bool{}
	for _, r := range rules {
		if r == nil {
			panic("mayi: a rule is nil")
		}
		if err := r.check(); err != nil {
			panic("mayi: " + err.Error())
		}
		typ, _ := r.problem()
		if reasons[r.reason()] || types[typ] {
			panic(fmt.Sprintf("mayi: two rules have the reason %q or the type %q", r.reason(), typ))
		}
		reasons[r.reason()], types[typ] = true, true
	}
	return &Catalogue{rules: slices.Clone(rules), byName: map[string]Action{},
		scopes: map[string]bool{}, features: map[string]bool{}, limits: map[string]bool{}}
}

// Reasons are why the catalogue's actions may be refused, in the order they are decided. An
// app that describes them elsewhere, such as in its API's schema, tests that the two agree.
func (c *Catalogue) Reasons() []Reason {
	reasons := []Reason{ReasonPermission}
	for _, r := range c.rules {
		reasons = append(reasons, r.reason())
	}
	return reasons
}

func named(name string) bool { return name != "" && utf8.ValidString(name) }

// scopeToken is RFC 6749's (section 3.3).
var scopeToken = regexp.MustCompile(`^[\x21\x23-\x5B\x5D-\x7E]+$`)

// Scope declares a scope. It panics if the name is not one OAuth allows or is already
// declared.
func (c *Catalogue) Scope(name string) Scope {
	if !scopeToken.MatchString(name) {
		panic(fmt.Sprintf("mayi: %q is not a scope", name))
	}
	if c.scopes[name] {
		panic(fmt.Sprintf("mayi: scope %q is declared twice", name))
	}
	c.scopes[name] = true
	return Scope{name}
}

// Feature declares a feature. It panics if the name is empty or already declared.
func (c *Catalogue) Feature(name string) Feature {
	if !named(name) {
		panic("mayi: a feature needs a name")
	}
	if c.features[name] {
		panic(fmt.Sprintf("mayi: feature %q is declared twice", name))
	}
	c.features[name] = true
	return Feature{name}
}

// Limit declares a limit. It panics if the name is empty or already declared.
func (c *Catalogue) Limit(name string) Limit {
	if !named(name) {
		panic("mayi: a limit needs a name")
	}
	if c.limits[name] {
		panic(fmt.Sprintf("mayi: limit %q is declared twice", name))
	}
	c.limits[name] = true
	return Limit{name}
}

// ActionOption adds to an action's declaration.
type ActionOption func(*Action)

// Within says the action is refused to a token that does not hold s.
func Within(s Scope) ActionOption {
	return func(a *Action) {
		if s == (Scope{}) {
			panic(fmt.Sprintf("mayi: action %q needs a scope that was not declared", a.name))
		}
		a.need(RuleScope, s)
		a.scope = s
	}
}

// Needs says the action is refused unless the tenant's plan includes f.
func Needs(f Feature) ActionOption {
	return func(a *Action) {
		// A zero Feature would declare an action that needs nothing.
		if f == (Feature{}) {
			panic(fmt.Sprintf("mayi: action %q needs a feature that was not declared", a.name))
		}
		a.need(RuleEntitlement, f)
		a.feature = f
	}
}

// Consumes says the action is refused once the tenant has used up l.
func Consumes(l Limit) ActionOption {
	return func(a *Action) {
		if l == (Limit{}) {
			panic(fmt.Sprintf("mayi: action %q counts against a limit that was not declared", a.name))
		}
		a.need(RuleQuota, l)
		a.limit = l
	}
}

// Action declares an action on a type of resource. It panics if the name or the resource
// type is empty, the name is already declared, the access is not one of the four, or it
// names a scope, feature or limit this catalogue does not declare, or needs a rule it does
// not have.
func (c *Catalogue) Action(name, resource string, access Access, opts ...ActionOption) Action {
	a, err := c.declare(name, resource, access, opts...)
	if err != nil {
		panic("mayi: " + err.Error())
	}
	return a
}

func (c *Catalogue) declare(name, resource string, access Access, opts ...ActionOption) (Action, error) {
	switch {
	case !named(name):
		return Action{}, errors.New("an action needs a name")
	case !named(resource):
		return Action{}, fmt.Errorf("action %q needs a type of resource", name)
	case accessNames[access] == "":
		return Action{}, fmt.Errorf("action %q needs an access: Read, Write, Change or Exempt", name)
	}
	if _, dup := c.byName[name]; dup {
		return Action{}, fmt.Errorf("action %q is declared twice", name)
	}
	a := Action{name: name, resource: resource, access: access, declared: &declaration{needs: map[AnyRule]any{}}}
	for _, opt := range opts {
		opt(&a)
	}
	if err := a.declared.err; err != nil {
		return Action{}, err
	}
	for r := range a.declared.needs {
		if !slices.Contains(c.rules, r) {
			return Action{}, fmt.Errorf("action %q needs a rule for %q, which this catalogue does not have", name, r.reason())
		}
	}
	if s, ok := a.Scope(); ok && !c.scopes[s.name] {
		return Action{}, fmt.Errorf("action %q needs a scope this catalogue does not declare", name)
	}
	if f, ok := a.Feature(); ok && !c.features[f.name] {
		return Action{}, fmt.Errorf("action %q needs a feature this catalogue does not declare", name)
	}
	if l, ok := a.Limit(); ok && !c.limits[l.name] {
		return Action{}, fmt.Errorf("action %q counts against a limit this catalogue does not declare", name)
	}
	if access != Exempt {
		a.declared.needs[RuleStanding] = access
	}
	for _, r := range c.rules {
		if need, ok := a.declared.needs[r]; ok {
			a.declared.steps = append(a.declared.steps, step{r, need})
		}
	}
	c.actions = append(c.actions, a)
	c.byName[name] = a
	return a, nil
}

// Lookup finds an action by the name a client sent.
func (c *Catalogue) Lookup(name string) (Action, bool) {
	a, ok := c.byName[name]
	return a, ok
}

// ScopeNamed finds a scope by name, such as one a token holds.
func (c *Catalogue) ScopeNamed(name string) (Scope, bool) {
	if !c.scopes[name] {
		return Scope{}, false
	}
	return Scope{name}, true
}

// FeatureNamed finds a feature by name, such as one a plan stores.
func (c *Catalogue) FeatureNamed(name string) (Feature, bool) {
	if !c.features[name] {
		return Feature{}, false
	}
	return Feature{name}, true
}

// LimitNamed finds a limit by name.
func (c *Catalogue) LimitNamed(name string) (Limit, bool) {
	if !c.limits[name] {
		return Limit{}, false
	}
	return Limit{name}, true
}

func (c *Catalogue) holds(a Action) bool {
	declared, ok := c.byName[a.name]
	return ok && declared == a
}

// Actions lists the actions in the order they were declared.
func (c *Catalogue) Actions() []Action { return append([]Action(nil), c.actions...) }

type actionJSON struct {
	Name     string `json:"name"`
	Resource string `json:"resource"`
	Access   string `json:"access"`
	// Pointers, so that an empty name is told from none.
	Scope   *string `json:"scope,omitempty"`
	Feature *string `json:"feature,omitempty"`
	Limit   *string `json:"limit,omitempty"`
}

// MarshalJSON writes the catalogue as the specification's cases hold one: its actions, each
// with the scope, feature and limit it names. It fails for a catalogue with rules other than
// this package's own, in their order: the form does not hold them, and whoever read it back
// would allow what they refuse.
func (c *Catalogue) MarshalJSON() ([]byte, error) {
	if !slices.Equal(c.rules, standard()) {
		return nil, errors.New("mayi: a catalogue with rules of its own has no JSON form")
	}
	out := make([]actionJSON, len(c.actions))
	for i, a := range c.actions {
		out[i] = actionJSON{Name: a.name, Resource: a.resource, Access: a.access.String()}
		if s, ok := a.Scope(); ok {
			out[i].Scope = &s.name
		}
		if f, ok := a.Feature(); ok {
			out[i].Feature = &f.name
		}
		if l, ok := a.Limit(); ok {
			out[i].Limit = &l.name
		}
	}
	return json.Marshal(out)
}

// ParseCatalogue reads a catalogue as [Catalogue.MarshalJSON] writes one. The scopes,
// features and limits its actions name are declared with them. A member it does not know is an error: a
// misspelt "feature" would leave an action that needs none.
func ParseCatalogue(data []byte) (*Catalogue, error) {
	var in []actionJSON
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return nil, fmt.Errorf("mayi: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("mayi: the catalogue is more than one JSON value")
	}
	c := NewCatalogue()
	for _, a := range in {
		var access Access
		for value, name := range accessNames {
			if name == a.Access {
				access = value
			}
		}
		var opts []ActionOption
		if a.Scope != nil {
			if !scopeToken.MatchString(*a.Scope) {
				return nil, fmt.Errorf("mayi: action %q names %q, which is not a scope", a.Name, *a.Scope)
			}
			c.scopes[*a.Scope] = true
			opts = append(opts, Within(Scope{*a.Scope}))
		}
		if a.Feature != nil {
			if !named(*a.Feature) {
				return nil, fmt.Errorf("mayi: action %q names a feature with no name", a.Name)
			}
			c.features[*a.Feature] = true
			opts = append(opts, Needs(Feature{*a.Feature}))
		}
		if a.Limit != nil {
			if !named(*a.Limit) {
				return nil, fmt.Errorf("mayi: action %q names a limit with no name", a.Name)
			}
			c.limits[*a.Limit] = true
			opts = append(opts, Consumes(Limit{*a.Limit}))
		}
		if _, err := c.declare(a.Name, a.Resource, access, opts...); err != nil {
			return nil, fmt.Errorf("mayi: %w", err)
		}
	}
	return c, nil
}
