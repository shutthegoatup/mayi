package overdue_test

import (
	"context"
	"fmt"
	"time"

	"github.com/shutthegoatup/mayi"
	"github.com/shutthegoatup/mayi/overdue"
)

// An invoiced tenant is a week past due, and then has until the end of the month to agree
// its renewal.
func Example() {
	terms := overdue.Policy{
		{Name: overdue.StageGrace},
		{Name: overdue.StageReadOnly, After: 7 * 24 * time.Hour, Blocks: []mayi.Block{mayi.BlockWrites, mayi.BlockChange}},
	}
	due := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	now := due.AddDate(0, 0, 10)
	var waivers []overdue.Waiver

	catalogue := mayi.NewCatalogue()
	update := catalogue.Action("project.update", "project", mayi.Write)
	may := mayi.New(catalogue, mayi.Sources{
		Tenants: func(_ context.Context, rs []mayi.Resource) ([]mayi.Tenant, error) {
			tenants := make([]mayi.Tenant, len(rs))
			for i := range rs {
				tenants[i] = "studio-9"
			}
			return tenants, nil
		},
		Permissions: func(_ context.Context, qs []mayi.Located) ([]mayi.Permission, error) {
			permissions := make([]mayi.Permission, len(qs))
			for i := range qs {
				permissions[i] = mayi.Permitted
			}
			return permissions, nil
		},
		Standing: func(context.Context, mayi.Tenant) (mayi.Standing, error) {
			return terms.At(due, now).Waive(now, waivers...).Standing, nil
		},
	})
	query := mayi.Query{
		Subject:  mayi.Subject{Type: "user", ID: "u-1"},
		Action:   update,
		Resource: mayi.Resource{Type: "project", ID: "p-7"},
	}

	fmt.Println(may.Check(context.Background(), query))
	waivers = append(waivers, overdue.Waiver{Lifts: []mayi.Block{mayi.BlockWrites}, Until: due.AddDate(0, 0, 29)})
	fmt.Println(may.Check(context.Background(), query))
	// Output:
	// refused: standing (read_only) <nil>
	// allowed <nil>
}
