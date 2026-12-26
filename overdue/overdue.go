// Package overdue works out a tenant's billing standing from how long it has owed: a
// [Policy] of stages after an unpaid due date, each with what it blocks, and [Waiver]s that
// lift some of those blocks for a time.
//
// The due date is the app's to supply, from its payment provider or from its own record of
// a tenant invoiced by hand, and the policy may differ from one tenant to the next. So a
// failed payment changes nothing by itself: only time past the due date does.
//
// The blocks are those of mayi, and three follow Kill Bill's blocking states:
//
//	mayi.BlockWrites       (none)            read-only
//	mayi.BlockEntitlement  blockEntitlement  the plan grants nothing, not even reads
//	mayi.BlockChange       blockChange       no change of plan or subscription
//	mayi.BlockBilling      blockBilling      nothing accrues
//
// BlockBilling refuses nothing: an app acts on it by pausing collection at its provider.
package overdue

import (
	"cmp"
	"slices"
	"time"

	"github.com/shutthegoatup/mayi"
)

// Names for stages, shared so that a client can tell them apart without knowing the app.
const (
	// StageActive is the stage before a [Policy]'s first, and of a tenant that owes nothing.
	StageActive = "active"
	// StageGrace is owing, with nothing blocked yet.
	StageGrace = "grace"
	// StageReadOnly usually blocks writes and changes.
	StageReadOnly = "read_only"
	// StageLocked usually has every block.
	StageLocked = "locked"
)

// Stage is one step of a [Policy]: from After past the due date, its blocks apply.
type Stage struct {
	Name   string
	After  time.Duration
	Blocks []mayi.Block
}

// Policy is what happens to a tenant that has not paid by its due date. Its stages may be
// in any order, and each replaces the one before, so a stage names all it blocks. Of two
// with the same After, the later in the policy applies.
type Policy []Stage

// Standing is a tenant's standing at a moment, and when to work it out again.
type Standing struct {
	mayi.Standing
	// Next is when the standing next changes if nothing is paid, or zero if it does not.
	Next time.Time
	// Waived is what the stage blocks and a [Waiver] has lifted.
	Waived []mayi.Block
}

// At returns the standing, at now, of a tenant whose payment fell due at due. A zero due
// means nothing is owed. A zero now gives the zero Standing, which is not known.
func (p Policy) At(due, now time.Time) Standing {
	if now.IsZero() {
		return Standing{}
	}
	st := Standing{Standing: mayi.Standing{Stage: StageActive}}
	if due.IsZero() {
		return st
	}
	byAfter := func(a, b Stage) int { return cmp.Compare(a.After, b.After) }
	for _, stage := range slices.SortedStableFunc(slices.Values(p), byAfter) {
		start := due.Add(stage.After)
		if now.Before(start) {
			st.Next = start
			return st
		}
		st.Standing = mayi.Standing{Stage: stage.Name, Blocks: slices.Clone(stage.Blocks)}
	}
	return st
}

// Blocked reports whether b applies now, such as [mayi.BlockBilling] to pause collection.
func (s Standing) Blocked(b mayi.Block) bool { return slices.Contains(s.Blocks, b) }

// Waiver lifts some of a standing's blocks until a time, such as to keep a tenant out of a
// lock while its renewal is agreed. It always ends: one with a zero Until lifts nothing.
// The app stores who granted it and why.
type Waiver struct {
	Lifts []mayi.Block
	Until time.Time
}

// Waive returns s without the blocks that the waivers lift, of those not ended at now. Next
// is then when the first of those blocks returns, if that is sooner. With a zero now they lift nothing.
func (s Standing) Waive(now time.Time, waivers ...Waiver) Standing {
	var blocks []mayi.Block
	waived := slices.Clone(s.Waived)
	for _, b := range s.Blocks {
		var until time.Time
		for _, w := range waivers {
			if slices.Contains(w.Lifts, b) && w.Until.After(until) {
				until = w.Until
			}
		}
		if now.IsZero() || !now.Before(until) {
			blocks = append(blocks, b)
			continue
		}
		waived = append(waived, b)
		if s.Next.IsZero() || until.Before(s.Next) {
			s.Next = until
		}
	}
	s.Blocks, s.Waived = blocks, waived
	return s
}
