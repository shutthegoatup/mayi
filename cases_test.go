package mayi_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/shutthegoatup/mayi"
	"github.com/shutthegoatup/mayi/internal/spectest"
	"github.com/shutthegoatup/mayi/problem"
)

// The specification's cases say what a producer decides and writes. A decision and a
// problem are compared byte for byte, so that no writer of the same bytes can drift. Each
// case is answered twice: by Decide from the inputs, and by a Checker whose sources know
// them.
func TestEveryDecideCaseIsAnsweredAsTheSpecificationSays(t *testing.T) {
	_, cat, cases, err := spectest.Decide("spec/cases")
	if err != nil {
		t.Fatal(err)
	}
	someone := mayi.Subject{Type: "user", ID: "u_42"}
	for _, c := range cases {
		action, _ := cat.Lookup(c.Asked.Action)
		answers := map[string]func() (mayi.Decision, error){
			"Decide": func() (mayi.Decision, error) {
				if action == (mayi.Action{}) {
					return mayi.Decision{}, mayi.ErrUnknownAction
				}
				return mayi.Decide(action, c.Asked.Resource, c.Inputs(cat))
			},
			"Check": func() (mayi.Decision, error) {
				return mayi.New(cat, c.Sources(cat)).Check(context.Background(),
					mayi.Query{Subject: someone, Action: action, Resource: c.Asked.Resource})
			},
		}
		for by, answer := range answers {
			t.Run(by+"/"+c.Name, func(t *testing.T) {
				d, err := answer()
				got, marshalErr := json.Marshal(d)
				if marshalErr != nil {
					t.Fatal(marshalErr)
				}
				if c.NoAnswer() {
					// The specification defines no members of error, so only its presence is compared.
					if err == nil || d != (mayi.Decision{}) || string(got) != spectest.WrittenNoAnswer {
						t.Fatalf("decided %v (error %v), written %s, want no answer", d, err, got)
					}
				} else {
					if err != nil {
						t.Fatalf("no answer (%v), want %s", err, c.Decision)
					}
					if want := spectest.Compact(c.Decision); string(got) != want {
						t.Fatalf("decision\n got %s\nwant %s", got, want)
					}
					if d.Allowed() == d.Refused() || d.Refused() != (c.Problem != nil) {
						t.Fatalf("Allowed %v, Refused %v for %s", d.Allowed(), d.Refused(), c.Decision)
					}
				}

				body, err := json.Marshal(problem.Problem{Decision: d})
				if c.Problem == nil {
					if !errors.Is(err, problem.ErrNotRefused) {
						t.Fatalf("a problem was written for a decision that is not a refusal: %s (error %v)", body, err)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if want := spectest.Compact(c.Problem); string(body) != want {
					t.Fatalf("problem\n got %s\nwant %s", body, want)
				}
			})
		}
	}
}

func TestACatalogueIsWrittenAsTheSpecificationHoldsOne(t *testing.T) {
	raw, cat, _, err := spectest.Decide("spec/cases")
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(cat)
	if err != nil {
		t.Fatal(err)
	}
	if want := spectest.Compact(raw); string(got) != want {
		t.Fatalf("catalogue\n got %s\nwant %s", got, want)
	}
}
