package mayi

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"
)

// Reason is why a check was refused: the first that fails, in the catalogue's order.
type Reason string

const (
	// ReasonPermission: the person may not do this to the resource. It always comes first.
	ReasonPermission Reason = "permission"
	// ReasonScope: the caller's token does not hold a scope the action needs.
	ReasonScope Reason = "scope"
	// ReasonStanding: the tenant's billing standing blocks the action.
	ReasonStanding Reason = "standing"
	// ReasonEntitlement: the tenant's plan does not include a feature the action needs.
	ReasonEntitlement Reason = "entitlement"
	// ReasonQuota: a limit the action counts against is used up.
	ReasonQuota Reason = "quota"
)

// ProblemTypePrefix starts the RFC 9457 type of every problem the specification defines.
// The reason follows it.
const ProblemTypePrefix = "https://shutthegoatup.com/mayi/problems/"

// Rule refuses an action for a reason of the app's own. Need is what an action declares of
// it, Have what the server knows when the check is made, and Facts what a refusal tells the
// client: a struct, written as JSON, or struct{} for none.
//
// Give it to [NewCatalogue] in its place among the others. An action asks for it with
// [Rule.Needs], and a [Checker] learns what it needs from [Rule.ByTenant] or
// [Rule.BySubject].
type Rule[Need, Have any, Facts comparable] struct {
	Reason Reason
	// Title and Type are its problem's: a fixed label, and an absolute URI of the app's own.
	Title, Type string
	// Refuse gives the facts of a refusal, and nil if the action is not refused. An error is
	// no answer.
	Refuse func(Need, Have) (*Facts, error)
}

// AnyRule is a [Rule] of any types, or one of the four this package has.
type AnyRule interface {
	reason() Reason
	problem() (typ, title string)
	refuse(need, have any) (facts any, refused bool, err error)
	check() error
}

func (r *Rule[Need, Have, Facts]) reason() Reason            { return r.Reason }
func (r *Rule[Need, Have, Facts]) problem() (string, string) { return r.Type, r.Title }

func (r *Rule[Need, Have, Facts]) refuse(need, have any) (any, bool, error) {
	// The methods that take a Need or a Have are typed, so only a nil interface fails these.
	n, _ := need.(Need)
	h, _ := have.(Have)
	facts, err := r.Refuse(n, h)
	if err != nil || facts == nil {
		return nil, false, err
	}
	if reflect.TypeFor[Facts]().NumField() == 0 {
		return nil, true, nil
	}
	return *facts, true, nil
}

// Needs says that an action is refused when the rule refuses this need.
func (r *Rule[Need, Have, Facts]) Needs(need Need) ActionOption {
	return func(a *Action) { a.need(r, need) }
}

// Known is what is known for the rule, for [Inputs].
func (r *Rule[Need, Have, Facts]) Known(have Have) Known { return Known{r, have} }

// ByTenant is where a [Checker] learns what is known of a tenant for the rule. It is asked
// once for each tenant whose permitted checks need it.
func (r *Rule[Need, Have, Facts]) ByTenant(of func(context.Context, Tenant) (Have, error)) Source {
	if of == nil {
		return Source{rule: r}
	}
	return Source{rule: r, byTenant: func(ctx context.Context, t Tenant) (any, error) { return of(ctx, t) }}
}

// BySubject is where a [Checker] learns what is known of who is asking for the rule. It is
// asked once for each subject whose permitted checks need it.
func (r *Rule[Need, Have, Facts]) BySubject(of func(context.Context, Subject) (Have, error)) Source {
	if of == nil {
		return Source{rule: r}
	}
	return Source{rule: r, bySubject: func(ctx context.Context, s Subject) (any, error) { return of(ctx, s) }}
}

// Facts are the refusal's, if the rule is what refused it.
func (r *Rule[Need, Have, Facts]) Facts(d Decision) (Facts, bool) {
	facts, _ := d.facts.(Facts)
	return facts, d.state == refused && d.rule == AnyRule(r)
}

// Known is what is known for one rule of the app's own. Only [Rule.Known] makes one.
type Known struct {
	rule AnyRule
	have any
}

// Source is where a [Checker] learns what a rule of the app's own needs. [Rule.ByTenant]
// and [Rule.BySubject] make one.
type Source struct {
	rule      AnyRule
	byTenant  func(context.Context, Tenant) (any, error)
	bySubject func(context.Context, Subject) (any, error)
}

// The rules this package has, for a catalogue that puts them in an order of its own or
// leaves some out. How an action needs one, and how it is known, is in the names beside it.
var (
	// RuleScope is [Within] and [Sources].Scopes.
	RuleScope AnyRule = &Rule[Scope, ScopeSet, ScopeFacts]{
		Reason: ReasonScope, Title: "Not in the token's scope", Type: ProblemTypePrefix + "scope",
		Refuse: func(s Scope, held ScopeSet) (*ScopeFacts, error) {
			if held.Has(s) {
				return nil, nil
			}
			return &ScopeFacts{s.name}, nil
		},
	}
	// RuleStanding is an action's [Access] and [Sources].Standing.
	RuleStanding AnyRule = &Rule[Access, Standing, standingFacts]{
		Reason: ReasonStanding, Title: "Billing standing does not allow this", Type: ProblemTypePrefix + "standing",
		Refuse: func(a Access, s Standing) (*standingFacts, error) {
			var unknown error
			for _, b := range s.Blocks {
				refuses, known := b.refuses(a)
				if refuses {
					return &standingFacts{s.Stage}, nil
				}
				if !known {
					unknown = ErrUnknownBlock
				}
			}
			return nil, unknown
		},
	}
	// RuleEntitlement is [Needs] and [Sources].Features.
	RuleEntitlement AnyRule = &Rule[Feature, FeatureSet, entitlementFacts]{
		Reason: ReasonEntitlement, Title: "Not included in the plan", Type: ProblemTypePrefix + "entitlement",
		Refuse: func(f Feature, plan FeatureSet) (*entitlementFacts, error) {
			if plan.Has(f) {
				return nil, nil
			}
			return &entitlementFacts{f.name}, nil
		},
	}
	// RuleQuota is [Consumes] and [Sources].Usage.
	RuleQuota AnyRule = &Rule[Limit, Usage, Quota]{
		Reason: ReasonQuota, Title: "Limit reached", Type: ProblemTypePrefix + "quota",
		Refuse: func(l Limit, u Usage) (*Quota, error) {
			if !u.capped || u.used < u.hardLimit {
				return nil, nil
			}
			return &Quota{l.name, u.used, u.hardLimit}, nil
		},
	}

	// permission is not a rule an app can place: it comes before them all.
	permission AnyRule = &Rule[struct{}, Permission, struct{}]{
		Reason: ReasonPermission, Title: "Not permitted", Type: ProblemTypePrefix + "permission",
	}
)

func standard() []AnyRule { return []AnyRule{RuleScope, RuleStanding, RuleEntitlement, RuleQuota} }

type standingFacts struct {
	Stage string `json:"stage"`
}

type entitlementFacts struct {
	Feature string `json:"feature"`
}

// ScopeFacts is a scope the caller's token lacks.
type ScopeFacts struct {
	Required string `json:"required"`
}

// Quota is a limit that is used up, named as RFC 9425 names a quota's members.
type Quota struct {
	Name      string `json:"name"`
	Used      int64  `json:"used"`
	HardLimit int64  `json:"hardLimit"`
}

var reasonName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)

// taken are the names section 2.7 of the specification keeps from an app's own reasons.
var taken = []Reason{
	ReasonPermission, ReasonScope, ReasonStanding, ReasonEntitlement, ReasonQuota,
	"allowed", "children", "context", "decision", "detail", "do", "error", "instance", "key",
	"metadata", "on", "reason", "ref", "status", "title", "type",
}

func (r *Rule[Need, Have, Facts]) check() error {
	if r == nil {
		return errors.New("a rule is nil")
	}
	if slices.Contains(standard(), AnyRule(r)) {
		return nil
	}
	uri, err := url.Parse(r.Type)
	facts := reflect.TypeFor[Facts]()
	switch {
	case !reasonName.MatchString(string(r.Reason)):
		return fmt.Errorf("the reason %q is not a letter followed by letters, digits and _", r.Reason)
	case slices.Contains(taken, r.Reason):
		return fmt.Errorf("the name %q is taken, and cannot be a reason of the app's own", r.Reason)
	case r.Refuse == nil:
		return fmt.Errorf("the rule for %q has no Refuse", r.Reason)
	case !named(r.Title):
		return fmt.Errorf("the rule for %q has no Title", r.Reason)
	case err != nil || !uri.IsAbs() || strings.HasPrefix(r.Type, ProblemTypePrefix):
		return fmt.Errorf("the rule for %q needs a Type that is an absolute URI of the app's own", r.Reason)
	case facts.Kind() != reflect.Struct:
		return fmt.Errorf("the facts of %q are a %s, not a struct", r.Reason, facts)
	}
	return nil
}
