package mayi

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Reason is why a check was refused: the first of the five that fails, in this order.
type Reason string

const (
	// ReasonPermission: the person may not do this to the resource.
	ReasonPermission Reason = "permission"
	// ReasonScope: the caller's token does not hold the scope the action needs.
	ReasonScope Reason = "scope"
	// ReasonStanding: the tenant's billing standing blocks the action.
	ReasonStanding Reason = "standing"
	// ReasonEntitlement: the tenant's plan does not include a feature the action needs.
	ReasonEntitlement Reason = "entitlement"
	// ReasonQuota: a limit the action counts against is used up.
	ReasonQuota Reason = "quota"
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

// Has reports whether the caller is known to hold s, or to be limited by no token.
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
	state           decisionState
	reason          Reason
	name            string
	used, hardLimit int64
}

// Allowed reports whether the answer is yes. Serve a request only when it is: it is false
// for a refusal and for no answer alike.
func (d Decision) Allowed() bool { return d.state == allowed }

// Refused reports whether the answer is no. It is false when there is no answer, so it is
// for choosing what to show, not for deciding whether to serve.
func (d Decision) Refused() bool { return d.state == refused }

// Reason is why the check was refused, and empty unless it was.
func (d Decision) Reason() Reason { return d.reason }

// Scope is the scope the caller's token lacks, when the reason is [ReasonScope].
func (d Decision) Scope() string {
	if d.reason != ReasonScope {
		return ""
	}
	return d.name
}

// Stage is the billing stage that refused the check, when the reason is [ReasonStanding].
func (d Decision) Stage() string {
	if d.reason != ReasonStanding {
		return ""
	}
	return d.name
}

// Feature is the feature the plan lacks, when the reason is [ReasonEntitlement].
func (d Decision) Feature() string {
	if d.reason != ReasonEntitlement {
		return ""
	}
	return d.name
}

// Quota is the limit that is used up, when the reason is [ReasonQuota].
func (d Decision) Quota() Quota {
	if d.reason != ReasonQuota {
		return Quota{}
	}
	return Quota{d.name, d.used, d.hardLimit}
}

// Quota is a limit that is used up, named as RFC 9425 names a quota's members.
type Quota struct {
	Name      string `json:"name"`
	Used      int64  `json:"used"`
	HardLimit int64  `json:"hardLimit"`
}

// MarshalJSON returns the decision as the AuthZEN Decision the specification defines: the
// reason and its facts in the context of a refusal, and an error there when there is no
// answer. What went wrong stays on the server.
func (d Decision) MarshalJSON() ([]byte, error) {
	switch d.state {
	case allowed:
		return []byte(`{"decision":true}`), nil
	case refused:
		type scope struct {
			Required string `json:"required"`
		}
		type standing struct {
			Stage string `json:"stage"`
		}
		type entitlement struct {
			Feature string `json:"feature"`
		}
		type context struct {
			Reason      Reason       `json:"reason"`
			Scope       *scope       `json:"scope,omitempty"`
			Standing    *standing    `json:"standing,omitempty"`
			Entitlement *entitlement `json:"entitlement,omitempty"`
			Quota       *Quota       `json:"quota,omitempty"`
		}
		c := context{Reason: d.reason}
		switch d.reason {
		case ReasonScope:
			c.Scope = &scope{d.name}
		case ReasonStanding:
			c.Standing = &standing{d.name}
		case ReasonEntitlement:
			c.Entitlement = &entitlement{d.name}
		case ReasonQuota:
			c.Quota = &Quota{d.name, d.used, d.hardLimit}
		}
		return json.Marshal(struct {
			Decision bool    `json:"decision"`
			Context  context `json:"context"`
		}{Context: c})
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
	switch d.reason {
	case ReasonScope:
		return fmt.Sprintf("refused: scope (%s)", d.name)
	case ReasonStanding:
		return fmt.Sprintf("refused: standing (%s)", d.name)
	case ReasonEntitlement:
		return fmt.Sprintf("refused: entitlement (%s)", d.name)
	case ReasonQuota:
		return fmt.Sprintf("refused: quota (%s, %d of %d)", d.name, d.used, d.hardLimit)
	}
	return "refused: " + string(d.reason)
}

// Decide answers one check from what is known: section 5 of the specification. It reads
// nothing and keeps nothing. An error means there is no answer, which is not a refusal:
// the action is unknown or asked on the wrong type of resource, an input the check needs
// is not known, or the standing has a block this version does not know.
//
// A check that is refused early needs nothing later: a person who is not permitted is
// refused whatever else is not known.
func Decide(a Action, r Resource, in Inputs) (Decision, error) {
	if a == (Action{}) {
		return Decision{}, ErrUnknownAction
	}
	if r.Type != a.resource {
		return Decision{}, wrongResource(a, r)
	}
	switch in.Permission {
	case Permitted:
	case NotPermitted:
		return Decision{state: refused, reason: ReasonPermission}, nil
	default:
		return missing(inputPermission)
	}
	if s, ok := a.Scope(); ok {
		if !in.Scopes.known {
			return missing(inputScopes)
		}
		if !in.Scopes.Has(s) {
			return Decision{state: refused, reason: ReasonScope, name: s.name}, nil
		}
	}
	if a.access != Exempt {
		if !named(in.Standing.Stage) {
			return missing(inputStanding)
		}
		unknown := false
		for _, b := range in.Standing.Blocks {
			refuses, known := b.refuses(a.access)
			if refuses {
				return Decision{state: refused, reason: ReasonStanding, name: in.Standing.Stage}, nil
			}
			unknown = unknown || !known
		}
		if unknown {
			return Decision{}, ErrUnknownBlock
		}
	}
	if f, ok := a.Feature(); ok {
		if !in.Features.known {
			return missing(inputFeatures)
		}
		if !in.Features.Has(f) {
			return Decision{state: refused, reason: ReasonEntitlement, name: f.name}, nil
		}
	}
	if l, ok := a.Limit(); ok {
		u := in.Usage[l]
		if !u.known {
			return missing(inputUsage)
		}
		if u.capped && u.used >= u.hardLimit {
			return Decision{state: refused, reason: ReasonQuota, name: l.name, used: u.used, hardLimit: u.hardLimit}, nil
		}
	}
	return Decision{state: allowed}, nil
}

func wrongResource(a Action, r Resource) error {
	return fmt.Errorf("%w: %q is for %q, not %q", ErrWrongResource, a.name, a.resource, r.Type)
}

func missing(in input) (Decision, error) {
	return Decision{}, &missingInputError{input: in}
}

// Resource is what the action is done to.
type Resource struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}
