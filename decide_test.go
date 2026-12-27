package mayi_test

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/shutthegoatup/mayi"
)

var (
	cat = mayi.NewCatalogue()

	sso   = cat.Feature("sso")
	seats = cat.Limit("seats")

	projectRead   = cat.Action("project.read", "project", mayi.Read)
	projectUpdate = cat.Action("project.update", "project", mayi.Write)
	planChange    = cat.Action("plan.change", "studio", mayi.Change)
	invoicePay    = cat.Action("invoice.pay", "studio", mayi.Exempt)
	ssoSet        = cat.Action("sso.set", "studio", mayi.Write, mayi.Needs(sso))
	membersInvite = cat.Action("members.invite", "studio", mayi.Write, mayi.Consumes(seats))
	ssoAndSeats   = cat.Action("sso.seats", "studio", mayi.Write, mayi.Needs(sso), mayi.Consumes(seats))

	studio  = mayi.Resource{Type: "studio", ID: "st_9"}
	project = mayi.Resource{Type: "project", ID: "p_7"}
	active  = mayi.Standing{Stage: "active"}
)

// Everything a check could need, all of it in the tenant's favour.
func everything() mayi.Inputs {
	return mayi.Inputs{
		Permission: mayi.Permitted,
		Standing:   active,
		Features:   mayi.Features(sso),
		Usage:      map[mayi.Limit]mayi.Usage{seats: mayi.Used(4).Of(5)},
	}
}

func TestAZeroValueIsNeverAnAnswer(t *testing.T) {
	var d mayi.Decision
	if d.Allowed() || d.Refused() || d.Reason() != "" {
		t.Fatalf("the zero Decision reads as %v", d)
	}
	if got, _ := json.Marshal(d); string(got) != `{"decision":false,"context":{"error":{"message":"no answer"}}}` {
		t.Fatalf("the zero Decision is written as %s", got)
	}

	for name, tc := range map[string]struct {
		action mayi.Action
		on     mayi.Resource
		change func(*mayi.Inputs)
		want   error
	}{
		"the zero Action":             {mayi.Action{}, studio, func(*mayi.Inputs) {}, mayi.ErrUnknownAction},
		"no permission":               {membersInvite, studio, func(in *mayi.Inputs) { in.Permission = 0 }, mayi.ErrMissingInput},
		"a permission nobody defines": {membersInvite, studio, func(in *mayi.Inputs) { in.Permission = 7 }, mayi.ErrMissingInput},
		"the zero Standing":           {membersInvite, studio, func(in *mayi.Inputs) { in.Standing = mayi.Standing{} }, mayi.ErrMissingInput},
		"blocks with no stage":        {membersInvite, studio, func(in *mayi.Inputs) { in.Standing = mayi.Standing{Blocks: []mayi.Block{mayi.BlockWrites}} }, mayi.ErrMissingInput},
		"a stage no one sends":        {membersInvite, studio, func(in *mayi.Inputs) { in.Standing = mayi.Standing{Stage: "locked\xff"} }, mayi.ErrMissingInput},
		"the zero FeatureSet":         {ssoSet, studio, func(in *mayi.Inputs) { in.Features = mayi.FeatureSet{} }, mayi.ErrMissingInput},
		"no usage at all":             {membersInvite, studio, func(in *mayi.Inputs) { in.Usage = nil }, mayi.ErrMissingInput},
		"the zero Usage":              {membersInvite, studio, func(in *mayi.Inputs) { in.Usage[seats] = mayi.Usage{} }, mayi.ErrMissingInput},
		"a negative count":            {membersInvite, studio, func(in *mayi.Inputs) { in.Usage[seats] = mayi.Used(-1).Of(5) }, mayi.ErrMissingInput},
		"a count past 2^53 - 1":       {membersInvite, studio, func(in *mayi.Inputs) { in.Usage[seats] = mayi.Used(5).Of(1 << 53) }, mayi.ErrMissingInput},
		"a count no one sends":        {membersInvite, studio, func(in *mayi.Inputs) { in.Usage[seats] = mayi.Used(math.MaxInt64) }, mayi.ErrMissingInput},
		"a negative limit":            {membersInvite, studio, func(in *mayi.Inputs) { in.Usage[seats] = mayi.Used(5).Of(-1) }, mayi.ErrMissingInput},
		"a limit on nothing":          {membersInvite, studio, func(in *mayi.Inputs) { in.Usage[seats] = mayi.Usage{}.Of(5) }, mayi.ErrMissingInput},
		"the wrong resource":          {membersInvite, project, func(*mayi.Inputs) {}, mayi.ErrWrongResource},
		"a block nobody knows": {membersInvite, studio, func(in *mayi.Inputs) {
			in.Standing = mayi.Standing{Stage: "frozen", Blocks: []mayi.Block{"frozen"}}
		}, mayi.ErrUnknownBlock},
	} {
		t.Run(name, func(t *testing.T) {
			in := everything()
			tc.change(&in)
			d, err := mayi.Decide(tc.action, tc.on, in)
			if !errors.Is(err, tc.want) {
				t.Fatalf("error %v, want %v", err, tc.want)
			}
			if d != (mayi.Decision{}) {
				t.Fatalf("decided %v with no answer", d)
			}
		})
	}
}

func TestADecisionGivesBackOnlyItsOwnFacts(t *testing.T) {
	refuse := func(a mayi.Action, change func(*mayi.Inputs)) mayi.Decision {
		t.Helper()
		in := everything()
		change(&in)
		d, err := mayi.Decide(a, studio, in)
		if err != nil || !d.Refused() {
			t.Fatalf("decided %v (error %v), want a refusal", d, err)
		}
		return d
	}
	type facts struct {
		reason         mayi.Reason
		stage, feature string
		quota          mayi.Quota
		text           string
	}
	for name, tc := range map[string]struct {
		d    mayi.Decision
		want facts
	}{
		"permission": {refuse(membersInvite, func(in *mayi.Inputs) { in.Permission = mayi.NotPermitted }),
			facts{reason: mayi.ReasonPermission, text: "refused: permission"}},
		"standing": {refuse(membersInvite, func(in *mayi.Inputs) {
			in.Standing = mayi.Standing{Stage: "read_only", Blocks: []mayi.Block{mayi.BlockWrites}}
		}), facts{reason: mayi.ReasonStanding, stage: "read_only", text: "refused: standing (read_only)"}},
		"entitlement": {refuse(ssoSet, func(in *mayi.Inputs) { in.Features = mayi.Features() }),
			facts{reason: mayi.ReasonEntitlement, feature: "sso", text: "refused: entitlement (sso)"}},
		"quota": {refuse(membersInvite, func(in *mayi.Inputs) { in.Usage[seats] = mayi.Used(5).Of(5) }),
			facts{reason: mayi.ReasonQuota, quota: mayi.Quota{Name: "seats", Used: 5, HardLimit: 5}, text: "refused: quota (seats, 5 of 5)"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := facts{tc.d.Reason(), tc.d.Stage(), tc.d.Feature(), tc.d.Quota(), tc.d.String()}
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

// What section 5 promises whatever the inputs, over every combination of them.
func TestDecideHoldsItsPromisesForEveryInput(t *testing.T) {
	permissions := []mayi.Permission{0, mayi.Permitted, mayi.NotPermitted}
	standings := []mayi.Standing{{}, active}
	for _, b := range []mayi.Block{mayi.BlockWrites, mayi.BlockEntitlement, mayi.BlockChange, mayi.BlockBilling, "frozen"} {
		standings = append(standings, mayi.Standing{Stage: "s", Blocks: []mayi.Block{b}}, mayi.Standing{Stage: "s", Blocks: []mayi.Block{b, mayi.BlockWrites}})
	}
	features := []mayi.FeatureSet{{}, mayi.Features(), mayi.Features(sso)}
	usages := []mayi.Usage{{}, mayi.Used(9), mayi.Used(4).Of(5), mayi.Used(5).Of(5), mayi.Used(6).Of(5), mayi.Used(0).Of(0)}
	actions := []mayi.Action{projectRead, projectUpdate, planChange, invoicePay, ssoSet, membersInvite, ssoAndSeats}

	checked := 0
	for _, a := range actions {
		on := mayi.Resource{Type: a.Resource(), ID: "x"}
		for _, p := range permissions {
			for _, s := range standings {
				for _, f := range features {
					for _, u := range usages {
						in := mayi.Inputs{Permission: p, Standing: s, Features: f, Usage: map[mayi.Limit]mayi.Usage{seats: u}}
						d, err := mayi.Decide(a, on, in)
						checked++
						fail := func(format string, args ...any) {
							t.Helper()
							t.Fatalf("%s with %+v: decided %v (error %v): "+format, append([]any{a.Name(), in, d, err}, args...)...)
						}
						if (err != nil) == (d.Allowed() || d.Refused()) {
							fail("an error and an answer go together")
						}
						switch {
						case p == 0 && err == nil:
							fail("answered without knowing the permission")
						case p == mayi.NotPermitted && d.Reason() != mayi.ReasonPermission:
							fail("someone not permitted is refused with permission, whatever else is known")
						case p == mayi.Permitted && d.Reason() == mayi.ReasonPermission:
							fail("someone permitted is not refused with permission")
						}
						if a.Access() == mayi.Exempt && (d.Reason() == mayi.ReasonStanding || errors.Is(err, mayi.ErrUnknownBlock)) {
							fail("standing touched an exempt action")
						}
						if d.Allowed() {
							if _, needs := a.Feature(); needs && !f.Has(sso) {
								fail("allowed without the feature")
							}
							if _, counts := a.Limit(); counts && u == mayi.Used(5).Of(5) {
								fail("allowed at the limit")
							}
						}
						if d.Reason() == mayi.ReasonQuota && d.Quota().Used < d.Quota().HardLimit {
							fail("refused under the limit")
						}
					}
				}
			}
		}
	}
	if want := len(actions) * len(permissions) * len(standings) * len(features) * len(usages); checked != want || want < 3000 {
		t.Fatalf("%d combinations were checked, of %d", checked, want)
	}
}

func TestADeclarationThatIsWrongPanics(t *testing.T) {
	other := mayi.NewCatalogue()
	for name, declare := range map[string]func(c *mayi.Catalogue){
		"an action with no name":   func(c *mayi.Catalogue) { c.Action("", "studio", mayi.Write) },
		"an action on nothing":     func(c *mayi.Catalogue) { c.Action("a", "", mayi.Write) },
		"an action with no access": func(c *mayi.Catalogue) { c.Action("a", "studio", 0) },
		"an access nobody defines": func(c *mayi.Catalogue) { c.Action("a", "studio", 9) },
		"an action declared twice": func(c *mayi.Catalogue) { c.Action("a", "studio", mayi.Read); c.Action("a", "project", mayi.Write) },
		"a feature declared twice": func(c *mayi.Catalogue) { c.Feature("f"); c.Feature("f") },
		"a feature with no name":   func(c *mayi.Catalogue) { c.Feature("") },
		"a limit declared twice":   func(c *mayi.Catalogue) { c.Limit("l"); c.Limit("l") },
		"a limit with no name":     func(c *mayi.Catalogue) { c.Limit("") },
		"a name that is not UTF-8": func(c *mayi.Catalogue) { c.Action("a\xff", "studio", mayi.Write) },
		"two features": func(c *mayi.Catalogue) {
			c.Action("a", "studio", mayi.Write, mayi.Needs(c.Feature("f")), mayi.Needs(c.Feature("g")))
		},
		"two limits": func(c *mayi.Catalogue) {
			c.Action("a", "studio", mayi.Write, mayi.Consumes(c.Limit("l")), mayi.Consumes(c.Limit("m")))
		},
		"a feature only another declares": func(c *mayi.Catalogue) { c.Action("a", "studio", mayi.Write, mayi.Needs(other.Feature("theirs"))) },
		"a limit only another declares":   func(c *mayi.Catalogue) { c.Action("a", "studio", mayi.Write, mayi.Consumes(other.Limit("theirs"))) },
		"a feature that was not declared": func(c *mayi.Catalogue) { c.Action("a", "studio", mayi.Write, mayi.Needs(mayi.Feature{})) },
		"a limit that was not declared":   func(c *mayi.Catalogue) { c.Action("a", "studio", mayi.Write, mayi.Consumes(mayi.Limit{})) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if r := recover(); r == nil {
					t.Fatal("it was accepted")
				} else if msg, ok := r.(string); !ok || !strings.HasPrefix(msg, "mayi: ") {
					t.Fatalf("panicked with %v", r)
				}
			}()
			declare(mayi.NewCatalogue())
		})
	}
}

func TestACatalogueThatIsWrongIsNotParsed(t *testing.T) {
	for name, data := range map[string]string{
		"not JSON":              `[`,
		"no access":             `[{"name": "a", "resource": "studio"}]`,
		"an unknown access":     `[{"name": "a", "resource": "studio", "access": "admin"}]`,
		"no resource":           `[{"name": "a", "access": "read"}]`,
		"no name":               `[{"resource": "studio", "access": "read"}]`,
		"one name for two":      `[{"name": "a", "resource": "studio", "access": "read"}, {"name": "a", "resource": "studio", "access": "write"}]`,
		"an object, not a list": `{"name": "a", "resource": "studio", "access": "read"}`,
		"a misspelt feature":    `[{"name": "a", "resource": "studio", "access": "read", "featrue": "sso"}]`,
		"an empty feature":      `[{"name": "a", "resource": "studio", "access": "read", "feature": ""}]`,
		"an empty limit":        `[{"name": "a", "resource": "studio", "access": "read", "limit": ""}]`,
		"a second value":        `[] []`,
	} {
		t.Run(name, func(t *testing.T) {
			if c, err := mayi.ParseCatalogue([]byte(data)); err == nil {
				t.Fatalf("parsed as %v", c.Actions())
			}
		})
	}
}

func TestACatalogueFindsWhatItDeclared(t *testing.T) {
	if a, ok := cat.Lookup("members.invite"); !ok || a != membersInvite {
		t.Fatalf("Lookup gave %v, %v", a, ok)
	}
	if a, ok := cat.Lookup("members.invit"); ok || a != (mayi.Action{}) {
		t.Fatalf("Lookup found %v for a name that was not declared", a)
	}
	if f, ok := cat.FeatureNamed("sso"); !ok || f != sso {
		t.Fatalf("FeatureNamed gave %v, %v", f, ok)
	}
	if f, ok := cat.FeatureNamed("nope"); ok || f != (mayi.Feature{}) {
		t.Fatalf("FeatureNamed found %v", f)
	}
	if l, ok := cat.LimitNamed("seats"); !ok || l != seats {
		t.Fatalf("LimitNamed gave %v, %v", l, ok)
	}
	if l, ok := cat.LimitNamed("nope"); ok || l != (mayi.Limit{}) {
		t.Fatalf("LimitNamed found %v", l)
	}
	got := cat.Actions()
	if len(got) != 7 || got[0] != projectRead || got[5] != membersInvite {
		t.Fatalf("Actions gave %v", got)
	}
	got[0] = membersInvite
	if cat.Actions()[0] != projectRead {
		t.Fatal("writing to what Actions gave changed the catalogue")
	}
	if f, ok := ssoSet.Feature(); !ok || f.Name() != "sso" {
		t.Fatalf("sso.set needs %v, %v", f, ok)
	}
	if l, ok := membersInvite.Limit(); !ok || l.Name() != "seats" {
		t.Fatalf("members.invite counts against %v, %v", l, ok)
	}
	if _, ok := projectRead.Feature(); ok {
		t.Fatal("project.read needs a feature")
	}
	if got := mayi.Exempt.String() + " " + mayi.Access(0).String(); got != "exempt Access(0)" {
		t.Fatalf("accesses print as %q", got)
	}
}
