package billing_test

import (
	"errors"
	"testing"

	"github.com/shutthegoatup/billing/entitlement"

	"github.com/shutthegoatup/mayi"
	"github.com/shutthegoatup/mayi/adapters/billing"
)

var (
	cat    = mayi.NewCatalogue()
	read   = cat.Action("project.read", "project", mayi.Read)
	write  = cat.Action("project.update", "project", mayi.Write)
	change = cat.Action("plan.change", "project", mayi.Change)
	pay    = cat.Action("invoice.pay", "project", mayi.Exempt)
)

func decide(a mayi.Action, s entitlement.Standing) (mayi.Decision, error) {
	return mayi.Decide(a, mayi.Resource{Type: "project", ID: "p"}, mayi.Inputs{
		Permission: mayi.Permitted,
		Standing:   billing.Standing(s),
	})
}

func TestMayiRefusesWhatTheStandingBlocks(t *testing.T) {
	for b := range entitlement.Block(16) {
		s := entitlement.Standing{Stage: "stage", Block: b}
		for a, access := range map[mayi.Action]entitlement.Access{read: entitlement.Read, write: entitlement.Write, change: entitlement.Change} {
			want := "allowed"
			if !s.Allows(access) {
				want = "refused: standing (stage)"
			}
			if d, err := decide(a, s); err != nil || d.String() != want {
				t.Errorf("blocks %04b, %s: %v and error %v, want %s", b, a.Name(), d, err, want)
			}
		}
		if d, err := decide(pay, s); err != nil || !d.Allowed() {
			t.Errorf("blocks %04b, %s: %v and error %v, want allowed", b, pay.Name(), d, err)
		}
	}
}

func TestABlockMayiDoesNotKnowIsNotDropped(t *testing.T) {
	for _, unknown := range []entitlement.Block{16, 32, 64, 128} {
		s := entitlement.Standing{Stage: "stage", Block: unknown}
		for _, a := range []mayi.Action{read, write, change} {
			if d, err := decide(a, s); !errors.Is(err, mayi.ErrUnknownBlock) {
				t.Errorf("block %d, %s: %v and error %v, want no answer", unknown, a.Name(), d, err)
			}
		}
		s.Block |= entitlement.BlockWrites
		if d, err := decide(write, s); err != nil || !d.Refused() {
			t.Errorf("block %d with writes, %s: %v and error %v, want refused", unknown, write.Name(), d, err)
		}
	}
}

func TestAStandingWithNoStageIsNotKnown(t *testing.T) {
	if d, err := decide(read, entitlement.Standing{}); !errors.Is(err, mayi.ErrMissingInput) {
		t.Errorf("%v and error %v, want no answer", d, err)
	}
}
