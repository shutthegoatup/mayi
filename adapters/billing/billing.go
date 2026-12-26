// Package billing answers mayi's Standing source from the [billing] library, whose
// entitlement package works out the stage a tenant's unpaid invoices have brought it to
// and what that stage blocks.
//
// [billing]: https://github.com/shutthegoatup/billing
package billing

import (
	"fmt"

	"github.com/shutthegoatup/billing/entitlement"

	"github.com/shutthegoatup/mayi"
)

var names = map[entitlement.Block]mayi.Block{
	entitlement.BlockWrites:      mayi.BlockWrites,
	entitlement.BlockEntitlement: mayi.BlockEntitlement,
	entitlement.BlockChange:      mayi.BlockChange,
	entitlement.BlockBilling:     mayi.BlockBilling,
}

// Standing is s for the source of that name in [mayi.Sources]: its stage, and what it
// blocks now that its waivers have lifted what they lift.
//
// Two standings leave a check without an answer, which is not a refusal. One has no stage,
// as a zero Standing has none: a tenant that owes nothing is at [entitlement.StageActive].
// The other has a block that this version of mayi does not know and that might refuse the
// check.
func Standing(s entitlement.Standing) mayi.Standing {
	out := mayi.Standing{Stage: s.Stage}
	for bit := entitlement.Block(1); bit != 0; bit <<= 1 {
		if !s.Blocks(bit) {
			continue
		}
		name, ok := names[bit]
		if !ok {
			name = mayi.Block(fmt.Sprintf("billing's %#x", uint8(bit)))
		}
		out.Blocks = append(out.Blocks, name)
	}
	return out
}
