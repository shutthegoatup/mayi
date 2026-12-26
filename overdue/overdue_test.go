package overdue_test

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/shutthegoatup/mayi"
	"github.com/shutthegoatup/mayi/overdue"
)

const day = 24 * time.Hour

var (
	due      = time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	every    = []mayi.Block{mayi.BlockWrites, mayi.BlockEntitlement, mayi.BlockChange, mayi.BlockBilling}
	readOnly = []mayi.Block{mayi.BlockWrites, mayi.BlockChange}
	policy   = overdue.Policy{
		{Name: overdue.StageLocked, After: 37 * day, Blocks: every},
		{Name: overdue.StageGrace},
		{Name: overdue.StageReadOnly, After: 7 * day, Blocks: readOnly},
	}
)

func standing(stage string, next time.Time, blocks ...mayi.Block) overdue.Standing {
	return overdue.Standing{Standing: mayi.Standing{Stage: stage, Blocks: blocks}, Next: next}
}

func same(a, b overdue.Standing) bool {
	return a.Stage == b.Stage && a.Next.Equal(b.Next) && slices.Equal(a.Blocks, b.Blocks) && slices.Equal(a.Waived, b.Waived)
}

func TestEachStageStartsOnItsMoment(t *testing.T) {
	for _, tc := range []struct {
		name     string
		due, now time.Time
		want     overdue.Standing
	}{
		{"nothing owed", time.Time{}, due, standing("active", time.Time{})},
		{"not yet due", due, due.Add(-1), standing("active", due)},
		{"due", due, due, standing("grace", due.Add(7*day))},
		{"last of grace", due, due.Add(7*day - 1), standing("grace", due.Add(7*day))},
		{"read-only", due, due.Add(7 * day), standing("read_only", due.Add(37*day), readOnly...)},
		{"locked", due, due.Add(37 * day), standing("locked", time.Time{}, every...)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := policy.At(tc.due, tc.now); !same(got, tc.want) {
				t.Errorf("At = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestOfStagesAtTheSameTimeTheLaterApplies(t *testing.T) {
	p := overdue.Policy{{Name: "first"}, {Name: "second"}}
	if got := p.At(due, due); got.Stage != "second" {
		t.Errorf("Stage = %q, want second", got.Stage)
	}
}

func TestAWaiverLiftsWhatItNamesUntilItEnds(t *testing.T) {
	now := due.Add(40 * day)
	soon, later := now.Add(3*day), now.Add(10*day)
	locked := policy.At(due, now)
	lift := func(until time.Time, blocks ...mayi.Block) overdue.Waiver {
		return overdue.Waiver{Lifts: blocks, Until: until}
	}
	waived := func(st overdue.Standing, blocks ...mayi.Block) overdue.Standing {
		st.Waived = blocks
		return st
	}
	for _, tc := range []struct {
		name    string
		from    overdue.Standing
		waivers []overdue.Waiver
		want    overdue.Standing
	}{
		{"one block", locked, []overdue.Waiver{lift(later, mayi.BlockEntitlement)},
			waived(standing("locked", later, mayi.BlockWrites, mayi.BlockChange, mayi.BlockBilling), mayi.BlockEntitlement)},
		{"every block", locked, []overdue.Waiver{lift(later, every...)}, waived(standing("locked", later), every...)},
		{"ending now", locked, []overdue.Waiver{lift(now, every...)}, locked},
		{"with no end", locked, []overdue.Waiver{lift(time.Time{}, every...)}, locked},
		{"two, by the sooner end", locked, []overdue.Waiver{lift(later, mayi.BlockWrites), lift(soon, mayi.BlockWrites, mayi.BlockChange)},
			waived(standing("locked", soon, mayi.BlockEntitlement, mayi.BlockBilling), mayi.BlockWrites, mayi.BlockChange)},
		{"two of the same block, by the later end", locked, []overdue.Waiver{lift(later, every...), lift(soon, every...)},
			waived(standing("locked", later), every...)},
		{"after the next stage", standing("read_only", soon, readOnly...), []overdue.Waiver{lift(later, readOnly...)},
			waived(standing("read_only", soon), readOnly...)},
		{"a block the stage does not have", standing("grace", later), []overdue.Waiver{lift(soon, every...)}, standing("grace", later)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.from.Waive(now, tc.waivers...); !same(got, tc.want) {
				t.Errorf("Waive = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestWaivingAgainKeepsWhatWasWaived(t *testing.T) {
	now, until := due.Add(40*day), due.Add(50*day)
	got := policy.At(due, now).
		Waive(now, overdue.Waiver{Lifts: every[:1], Until: until}).
		Waive(now, overdue.Waiver{Lifts: every[1:], Until: until})
	if len(got.Blocks) != 0 || !slices.Equal(got.Waived, every) {
		t.Errorf("Waive twice = %+v", got)
	}
}

func TestAStandingDoesNotShareThePolicysBlocks(t *testing.T) {
	p := overdue.Policy{{Name: "locked", Blocks: []mayi.Block{mayi.BlockWrites}}}
	p.At(due, due).Blocks[0] = mayi.BlockBilling
	if p[0].Blocks[0] != mayi.BlockWrites {
		t.Error("changing a standing changed the policy it came from")
	}
}

func TestBlocked(t *testing.T) {
	now := due.Add(40 * day)
	st := policy.At(due, now)
	if !st.Blocked(mayi.BlockBilling) {
		t.Error("a locked tenant's billing is not blocked")
	}
	if st = st.Waive(now, overdue.Waiver{Lifts: every, Until: now.Add(day)}); st.Blocked(mayi.BlockBilling) {
		t.Error("a waived block is still blocked")
	}
}

// Next is the moment the standing next changes: not before it, and not after.
func TestNextIsWhenTheStandingChanges(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	some := func() []mayi.Block {
		return slices.DeleteFunc(slices.Clone(every), func(mayi.Block) bool { return r.IntN(2) == 0 })
	}
	for range 2000 {
		p := make(overdue.Policy, r.IntN(5))
		for i := range p {
			p[i] = overdue.Stage{Name: string(rune('a' + i)), After: time.Duration(r.IntN(60)) * day, Blocks: some()}
		}
		w := make([]overdue.Waiver, r.IntN(4))
		for i := range w {
			w[i] = overdue.Waiver{Lifts: some(), Until: due.Add(time.Duration(r.IntN(60*24)) * time.Hour)}
		}
		at := func(now time.Time) overdue.Standing { return p.At(due, now).Waive(now, w...) }
		now := due.Add(time.Duration(r.IntN(70*24)-48) * time.Hour)
		st := at(now)
		if st.Next.IsZero() {
			if end := at(now.Add(1000 * day)); !reflect.DeepEqual(end, st) {
				t.Fatalf("%v waived by %v: at %v there is no Next, and later %+v became %+v", p, w, now, st, end)
			}
			continue
		}
		if !st.Next.After(now) {
			t.Fatalf("%v waived by %v: at %v Next is %v", p, w, now, st.Next)
		}
		if before := at(st.Next.Add(-1)); !reflect.DeepEqual(before, st) {
			t.Fatalf("%v waived by %v: %+v became %+v before Next", p, w, st, before)
		}
		if after := at(st.Next); reflect.DeepEqual(after, st) {
			t.Fatalf("%v waived by %v: %+v did not change at Next", p, w, st)
		}
	}
}

func TestAnUnsetNowGivesNothingAway(t *testing.T) {
	if got := policy.At(due, time.Time{}); !same(got, overdue.Standing{}) {
		t.Errorf("At = %+v, want a standing that is not known", got)
	}
	locked := policy.At(due, due.Add(40*day))
	if got := locked.Waive(time.Time{}, overdue.Waiver{Lifts: every, Until: due}); !same(got, locked) {
		t.Errorf("Waive = %+v, want it unchanged", got)
	}
}
