package billing_test

import (
	"fmt"
	"log"
	"time"

	"github.com/shutthegoatup/billing/entitlement"

	"github.com/shutthegoatup/mayi"
	"github.com/shutthegoatup/mayi/adapters/billing"
)

const day = 24 * time.Hour

var policy = entitlement.Policy{
	{Name: entitlement.StageGrace},
	{Name: entitlement.StageReadOnly, After: 7 * day, Block: entitlement.BlockWrites | entitlement.BlockChange},
}

func ExampleStanding() {
	catalogue := mayi.NewCatalogue()
	update := catalogue.Action("project.update", "project", mayi.Write)

	now := time.Date(2027, time.March, 20, 9, 0, 0, 0, time.UTC)
	due := now.Add(-10 * day)
	renewing := entitlement.Waiver{Lifts: entitlement.BlockWrites, Until: now.Add(14 * day)}

	overdue := policy.At(due, now)
	for _, s := range []entitlement.Standing{overdue, overdue.Waive(now, renewing)} {
		d, err := mayi.Decide(update, mayi.Resource{Type: "project", ID: "logo"}, mayi.Inputs{
			Permission: mayi.Permitted,
			Standing:   billing.Standing(s),
		})
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(d)
	}
	// Output:
	// refused: standing (read_only)
	// allowed
}
