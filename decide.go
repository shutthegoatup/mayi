package mayi

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Block is something a billing standing stops a tenant doing.
type Block string

const (
	// BlockWrites refuses Write.
	BlockWrites Block = "writes"
	// BlockEntitlement refuses Read and Write, and leaves Change allowed, so a tenant whose
	// subscription has ended can take out another.
	BlockEntitlement Block = "entitlement"
	// BlockChange refuses Change.
	BlockChange Block = "change"
	// BlockBilling refuses nothing: it is for whoever collects payment.
	BlockBilling Block = "billing"
)

// refuses reports whether b refuses a, and whether b is a block this version knows.
func (b Block) refuses(a Access) (refuses, known bool) {
	switch b {
	case BlockWrites:
		return a == Write, true
	case BlockEntitlement:
		return a == Read || a == Write, true
	case BlockChange:
		return a == Change, true
	case BlockBilling:
		return false, true
	}
	return false, false
}

// Standing is where a tenant's billing stands: the stage the app's own policy names, and
// what that stage blocks now. A tenant in good standing has a stage and no blocks. A
// Standing with no stage, as the zero Standing is, is not known.
type Standing struct {
	Stage  string
	Blocks []Block
}

// Permission is whether the person may do the action to the resource. Its zero value is
// not known.
type Permission uint8

const (
	_ Permission = iota
	Permitted
	// NotPermitted is also the answer for a resource that cannot be found, so that a
	// refusal does not say whether one exists.
	NotPermitted
)

const maxCount = 1<<53 - 1

func count(n int64) bool { return n >= 0 && n <= maxCount }

// Usage is how much of a limit a tenant has used, and the hard limit if there is one. Its
// zero value is not known. A count below 0 or above 2^53 - 1 cannot be sent to a client,
// so a usage made with one is not known either.
type Usage struct {
	used, hardLimit int64
	known, capped   bool
}

// Used is a usage with no hard limit, which never refuses. [Usage.Of] gives it one.
func Used(n int64) Usage {
	if !count(n) {
		return Usage{}
	}
	return Usage{used: n, known: true}
}

// Of gives the usage a hard limit: Used(4).Of(5). The action is refused once the limit is
// reached, so a limit of 0 always refuses.
func (u Usage) Of(hardLimit int64) Usage {
	if !u.known || !count(hardLimit) {
		return Usage{}
	}
	u.hardLimit, u.capped = hardLimit, true
	return u
}

// FeatureSet is the features a tenant's plan includes. Its zero value is not known, which
// is not the same as a plan that includes none: use [Features] for that.
type FeatureSet struct {
	known bool
	has   map[Feature]struct{}
}

// Features is a plan that includes these features and no others.
func Features(features ...Feature) FeatureSet {
	set := FeatureSet{known: true, has: make(map[Feature]struct{}, len(features))}
	for _, f := range features {
		set.has[f] = struct{}{}
	}
	return set
}

// Has reports whether the plan is known to include f.
func (s FeatureSet) Has(f Feature) bool {
	_, ok := s.has[f]
	return ok
}

// ScopeSet is the scopes the caller's token holds. Its zero value is not known, which is
// neither a token that holds none, [Scopes] of nothing, nor a caller no token limits.
type ScopeSet struct {
	known, unlimited bool
	has              map[Scope]struct{}
}

// Scopes is a token that holds these scopes and no others.
func Scopes(scopes ...Scope) ScopeSet {
	set := ScopeSet{known: true, has: make(map[Scope]struct{}, len(scopes))}
	for _, s := range scopes {
		set.has[s] = struct{}{}
	}
	return set
}

// Unscoped is a caller whose access no token limits, such as a person signed in to the app
// itself.
func Unscoped() ScopeSet { return ScopeSet{known: true, unlimited: true} }

// Has reports whether the caller is known to hold s.
func (s ScopeSet) Has(scope Scope) bool {
	_, ok := s.has[scope]
	return ok || s.unlimited
}

// Inputs are what is known when a check is decided. A zero field is not known.
type Inputs struct {
	Permission Permission
	Scopes     ScopeSet
	Standing   Standing
	Features   FeatureSet
	Usage      map[Limit]Usage
	// Own is what is known for the app's own rules: [Rule.Known].
	Own []Known
}

var (
	// ErrUnknownAction means the action is the zero Action or is not in the catalogue.
	ErrUnknownAction = errors.New("mayi: the action is not in the catalogue")
	// ErrWrongResource means the action was asked on a type of resource it is not declared for.
	ErrWrongResource = errors.New("mayi: the action is not declared for this type of resource")
	// ErrMissingInput means something the check needs is not known.
	ErrMissingInput = errors.New("mayi: an input the check needs is not known")
	// ErrUnknownBlock means the standing has a block this version does not know, which might
	// refuse the action.
	ErrUnknownBlock = errors.New("mayi: the standing has a block this version does not know")
)

type input string

const (
	inputPermission input = "permission"
	inputScopes     input = "scopes"
	inputStanding   input = "standing"
	inputFeatures   input = "features"
	inputUsage      input = "usage"
)

// inputOf names what a rule needs to know.
func inputOf(r AnyRule) input {
	switch r {
	case RuleScope:
		return inputScopes
	case RuleStanding:
		return inputStanding
	case RuleEntitlement:
		return inputFeatures
	case RuleQuota:
		return inputUsage
	}
	return input(r.reason())
}

// known is false for the zero value of this package's inputs, which is not known.
func known(have any) bool {
	switch h := have.(type) {
	case unknown:
		return false
	case ScopeSet:
		return h.known
	case Standing:
		return named(h.Stage)
	case FeatureSet:
		return h.known
	case Usage:
		return h.known
	}
	return true
}

// missingInputError is ErrMissingInput for one input, with why it is not known when a
// source said why.
type missingInputError struct {
	input input
	cause error
}

func (e *missingInputError) Error() string {
	msg := ErrMissingInput.Error() + ": " + string(e.input)
	if e.cause != nil {
		msg += ": " + e.cause.Error()
	}
	return msg
}

func (e *missingInputError) Unwrap() []error {
	if e.cause == nil {
		return []error{ErrMissingInput}
	}
	return []error{ErrMissingInput, e.cause}
}

type decisionState uint8

const (
	noAnswer decisionState = iota
	allowed
	refused
)

// Decision is the answer to a check: allowed, or refused for a reason with the facts of
// that reason. Its zero value is no answer, which is neither.
type Decision struct {
	state decisionState
	rule  AnyRule
	facts any
}

// Allowed reports whether the answer is yes. Serve a request only when it is: it is false
// for a refusal and for no answer alike.
func (d Decision) Allowed() bool { return d.state == allowed }

// Refused reports whether the answer is no. It is false when there is no answer, so it is
// for choosing what to show, not for deciding whether to serve.
func (d Decision) Refused() bool { return d.state == refused }

// Reason is why the check was refused, and empty unless it was.
func (d Decision) Reason() Reason {
	if d.rule == nil {
		return ""
	}
	return d.rule.reason()
}

// Scope is the scope the caller's token lacks, when the reason is [ReasonScope].
func (d Decision) Scope() string {
	f, _ := d.facts.(ScopeFacts)
	return f.Required
}

// Stage is the billing stage that refused the check, when the reason is [ReasonStanding].
func (d Decision) Stage() string {
	f, _ := d.facts.(standingFacts)
	return f.Stage
}

// Feature is the feature the plan lacks, when the reason is [ReasonEntitlement].
func (d Decision) Feature() string {
	f, _ := d.facts.(entitlementFacts)
	return f.Feature
}

// Quota is the limit that is used up, when the reason is [ReasonQuota].
func (d Decision) Quota() Quota {
	if d.Reason() != ReasonQuota {
		return Quota{}
	}
	f, _ := d.facts.(Quota)
	return f
}

// Problem is the type and title of the RFC 9457 problem that refuses a request for the
// decision's reason, and empty unless it is a refusal. Package problem writes the whole.
func (d Decision) Problem() (typ, title string) {
	if d.rule == nil {
		return "", ""
	}
	return d.rule.problem()
}

// Facts are what a refusal tells the client, as a struct to write as JSON, and nil if it is
// not a refusal or its reason has none. [Rule.Facts] gives an app its own, typed.
func (d Decision) Facts() any { return d.facts }

// MarshalJSON returns the decision as the AuthZEN Decision the specification defines: the
// reason and its facts in the context of a refusal, and an error there when there is no
// answer. What went wrong stays on the server.
func (d Decision) MarshalJSON() ([]byte, error) {
	switch d.state {
	case allowed:
		return []byte(`{"decision":true}`), nil
	case refused:
		reason := string(d.Reason())
		if d.facts == nil {
			return fmt.Appendf(nil, `{"decision":false,"context":{"reason":%q}}`, reason), nil
		}
		facts, err := json.Marshal(d.facts)
		if err != nil {
			return nil, err
		}
		return fmt.Appendf(nil, `{"decision":false,"context":{"reason":%q,%q:%s}}`, reason, reason, facts), nil
	}
	return []byte(`{"decision":false,"context":{"error":{"message":"no answer"}}}`), nil
}

func (d Decision) String() string {
	switch {
	case d.Allowed():
		return "allowed"
	case !d.Refused():
		return "no answer"
	}
	switch f := d.facts.(type) {
	case nil:
		return "refused: " + string(d.Reason())
	case ScopeFacts:
		return fmt.Sprintf("refused: scope (%s)", f.Required)
	case standingFacts:
		return fmt.Sprintf("refused: standing (%s)", f.Stage)
	case entitlementFacts:
		return fmt.Sprintf("refused: entitlement (%s)", f.Feature)
	case Quota:
		return fmt.Sprintf("refused: quota (%s, %d of %d)", f.Name, f.Used, f.HardLimit)
	default:
		return fmt.Sprintf("refused: %s %+v", d.Reason(), f)
	}
}

// Decide answers one check from what is known: section 5 of the specification. It reads
// nothing and keeps nothing. An error means there is no answer, which is not a refusal:
// the action is unknown or asked on the wrong type of resource, an input the check needs
// is not known, or the standing has a block this version does not know.
//
// A check that is refused early needs nothing later: a person who is not permitted is
// refused whatever else is not known.
func Decide(a Action, r Resource, in Inputs) (Decision, error) {
	return decide(a, r, in.Permission, func(rule AnyRule, need any) any {
		switch rule {
		case RuleScope:
			return in.Scopes
		case RuleStanding:
			return in.Standing
		case RuleEntitlement:
			return in.Features
		case RuleQuota:
			return in.Usage[need.(Limit)]
		}
		for _, k := range in.Own {
			if k.rule == rule {
				return k.have
			}
		}
		return unknown{}
	})
}

// unknown stands for what is not known of a rule whose Have may have a zero value that is.
type unknown struct{}

// decide takes what is known from have, which gives unknown for what is not.
func decide(a Action, r Resource, permitted Permission, have func(rule AnyRule, need any) any) (Decision, error) {
	if a == (Action{}) {
		return Decision{}, ErrUnknownAction
	}
	if r.Type != a.resource {
		return Decision{}, wrongResource(a, r)
	}
	switch permitted {
	case Permitted:
	case NotPermitted:
		return Decision{state: refused, rule: permission}, nil
	default:
		return Decision{}, &missingInputError{input: inputPermission}
	}
	for _, step := range a.declared.steps {
		h := have(step.rule, step.need)
		if !known(h) {
			return Decision{}, &missingInputError{input: inputOf(step.rule)}
		}
		facts, no, err := step.rule.refuse(step.need, h)
		if err != nil {
			return Decision{}, err
		}
		if no {
			return Decision{state: refused, rule: step.rule, facts: facts}, nil
		}
	}
	return Decision{state: allowed}, nil
}

func wrongResource(a Action, r Resource) error {
	return fmt.Errorf("%w: %q is for %q, not %q", ErrWrongResource, a.name, a.resource, r.Type)
}

// Resource is what the action is done to.
type Resource struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}
