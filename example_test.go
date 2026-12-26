package mayi_test

import (
	"encoding/json"
	"fmt"

	"github.com/shutthegoatup/mayi"
)

func ExampleDecide() {
	catalogue := mayi.NewCatalogue()
	seats := catalogue.Limit("seats")
	invite := catalogue.Action("members.invite", "studio", mayi.Write, mayi.Consumes(seats))

	d, err := mayi.Decide(invite, mayi.Resource{Type: "studio", ID: "st_9"}, mayi.Inputs{
		Permission: mayi.Permitted,
		Standing:   mayi.Standing{Stage: "active"},
		Usage:      map[mayi.Limit]mayi.Usage{seats: mayi.Used(5).Of(5)},
	})
	if err != nil {
		fmt.Println("no answer:", err)
		return
	}
	fmt.Println(d)
	switch d.Reason() {
	case mayi.ReasonQuota:
		q := d.Quota()
		fmt.Printf("%d of %d %s used\n", q.Used, q.HardLimit, q.Name)
	}
	wire, _ := json.Marshal(d)
	fmt.Println(string(wire))
	// Output:
	// refused: quota (seats, 5 of 5)
	// 5 of 5 seats used
	// {"decision":false,"context":{"reason":"quota","quota":{"name":"seats","used":5,"hardLimit":5}}}
}

// What is not known has no answer, which is an error and never a refusal.
func ExampleDecide_noAnswer() {
	catalogue := mayi.NewCatalogue()
	invite := catalogue.Action("members.invite", "studio", mayi.Write)

	d, err := mayi.Decide(invite, mayi.Resource{Type: "studio", ID: "st_9"}, mayi.Inputs{Permission: mayi.Permitted})
	fmt.Println(d.Allowed(), d.Refused())
	fmt.Println(err)
	// Output:
	// false false
	// mayi: an input the check needs is not known: standing
}
