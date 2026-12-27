package mayi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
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
// name.
// Declare them in package variables: a mistake in a declaration panics as the program
// starts.
type Catalogue struct {
	actions  []Action
	byName   map[string]Action
	scopes   map[string]bool
	features map[string]bool
	limits   map[string]bool
}

func NewCatalogue() *Catalogue {
	return &Catalogue{byName: map[string]Action{}, scopes: map[string]bool{}, features: map[string]bool{}, limits: map[string]bool{}}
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
		if a.scope != (Scope{}) {
			panic(fmt.Sprintf("mayi: action %q needs two scopes", a.name))
		}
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
		if a.feature != (Feature{}) {
			panic(fmt.Sprintf("mayi: action %q needs two features", a.name))
		}
		a.feature = f
	}
}

// Consumes says the action is refused once the tenant has used up l.
func Consumes(l Limit) ActionOption {
	return func(a *Action) {
		if l == (Limit{}) {
			panic(fmt.Sprintf("mayi: action %q counts against a limit that was not declared", a.name))
		}
		if a.limit != (Limit{}) {
			panic(fmt.Sprintf("mayi: action %q counts against two limits", a.name))
		}
		a.limit = l
	}
}

// Action declares an action on a type of resource. It panics if the name or the resource
// type is empty, the name is already declared, the access is not one of the four, or it
// names a scope, feature or limit this catalogue does not declare.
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
	a := Action{name: name, resource: resource, access: access}
	for _, opt := range opts {
		opt(&a)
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
	Name     member `json:"name"`
	Resource member `json:"resource"`
	Access   member `json:"access"`
	Scope    member `json:"scope,omitempty"`
	Feature  member `json:"feature,omitempty"`
	Limit    member `json:"limit,omitempty"`
}

// member is a string that is empty only if it was left out. Read as an ordinary one, a null
// or a second member of the same name would drop what an action needs, and allow it.
type member string

func (m *member) UnmarshalJSON(data []byte) error {
	var s *string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	switch {
	case s == nil || *s == "":
		return errors.New("a member of an action is null or empty")
	case *m != "":
		return fmt.Errorf("an action gives one member twice, as %q and %q", *m, *s)
	}
	*m = member(*s)
	return nil
}

// MarshalJSON writes the catalogue as the specification's cases hold one: its actions, each
// with the scope, feature and limit it names.
func (c *Catalogue) MarshalJSON() ([]byte, error) {
	out := make([]actionJSON, len(c.actions))
	for i, a := range c.actions {
		out[i] = actionJSON{
			Name: member(a.name), Resource: member(a.resource), Access: member(a.access.String()),
			Scope: member(a.scope.name), Feature: member(a.feature.name), Limit: member(a.limit.name),
		}
	}
	return json.Marshal(out)
}

// ParseCatalogue reads a catalogue as [Catalogue.MarshalJSON] writes one. The scopes,
// features and limits its actions name are declared with them. A member it does not know,
// one that is null and one given twice are errors: each could leave an action that needs
// less than was meant.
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
			if name == string(a.Access) {
				access = value
			}
		}
		var opts []ActionOption
		if a.Scope != "" {
			if !scopeToken.MatchString(string(a.Scope)) {
				return nil, fmt.Errorf("mayi: action %q names %q, which is not a scope", a.Name, a.Scope)
			}
			c.scopes[string(a.Scope)] = true
			opts = append(opts, Within(Scope{string(a.Scope)}))
		}
		if a.Feature != "" {
			c.features[string(a.Feature)] = true
			opts = append(opts, Needs(Feature{string(a.Feature)}))
		}
		if a.Limit != "" {
			c.limits[string(a.Limit)] = true
			opts = append(opts, Consumes(Limit{string(a.Limit)}))
		}
		if _, err := c.declare(string(a.Name), string(a.Resource), access, opts...); err != nil {
			return nil, fmt.Errorf("mayi: %w", err)
		}
	}
	return c, nil
}
