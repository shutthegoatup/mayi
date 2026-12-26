package mayi_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/shutthegoatup/mayi"
	"github.com/shutthegoatup/mayi/problem"
)

type decideCases struct {
	Catalogue json.RawMessage `json:"catalogue"`
	Cases     []struct {
		Name  string `json:"name"`
		Asked struct {
			Action   string        `json:"action"`
			Resource mayi.Resource `json:"resource"`
		} `json:"asked"`
		Inputs struct {
			Permitted *bool `json:"permitted"`
			Standing  *struct {
				Stage  string       `json:"stage"`
				Blocks []mayi.Block `json:"blocks"`
			} `json:"standing"`
			Features *[]string `json:"features"`
			Limits   map[string]struct {
				Used      int64  `json:"used"`
				HardLimit *int64 `json:"hardLimit"`
			} `json:"limits"`
		} `json:"inputs"`
		Decision json.RawMessage `json:"decision"`
		Problem  json.RawMessage `json:"problem"`
	} `json:"cases"`
}

func compact(t *testing.T, data []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := json.Compact(&out, data); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// The specification's cases say what a producer decides and writes. A decision and a
// problem are compared byte for byte, so that no writer of the same bytes can drift.
func TestDecideAnswersEveryCaseAsTheSpecificationDoes(t *testing.T) {
	data, err := os.ReadFile("spec/cases/decide.json")
	if err != nil {
		t.Fatal(err)
	}
	var file decideCases
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	cat, err := mayi.ParseCatalogue(file.Catalogue)
	if err != nil {
		t.Fatal(err)
	}
	if len(file.Cases) == 0 {
		t.Fatal("no cases")
	}
	for _, c := range file.Cases {
		t.Run(c.Name, func(t *testing.T) {
			in := mayi.Inputs{Usage: map[mayi.Limit]mayi.Usage{}}
			if p := c.Inputs.Permitted; p != nil {
				in.Permission = mayi.NotPermitted
				if *p {
					in.Permission = mayi.Permitted
				}
			}
			if s := c.Inputs.Standing; s != nil {
				in.Standing = mayi.Standing{Stage: s.Stage, Blocks: s.Blocks}
			}
			if names := c.Inputs.Features; names != nil {
				var features []mayi.Feature
				for _, name := range *names {
					if f, ok := cat.FeatureNamed(name); ok {
						features = append(features, f)
					}
				}
				in.Features = mayi.Features(features...)
			}
			for name, u := range c.Inputs.Limits {
				l, ok := cat.LimitNamed(name)
				if !ok {
					continue
				}
				in.Usage[l] = mayi.Used(u.Used)
				if u.HardLimit != nil {
					in.Usage[l] = mayi.Used(u.Used).Of(*u.HardLimit)
				}
			}

			var d mayi.Decision
			err := mayi.ErrUnknownAction
			if action, ok := cat.Lookup(c.Asked.Action); ok {
				d, err = mayi.Decide(action, c.Asked.Resource, in)
			}
			got, marshalErr := json.Marshal(d)
			if marshalErr != nil {
				t.Fatal(marshalErr)
			}

			var want struct {
				Decision bool `json:"decision"`
				Context  struct {
					Error json.RawMessage `json:"error"`
				} `json:"context"`
			}
			if err := json.Unmarshal(c.Decision, &want); err != nil {
				t.Fatal(err)
			}
			if want.Context.Error != nil {
				// The content of error is not compared: only that there is no answer.
				if err == nil || d.Allowed() || d.Refused() {
					t.Fatalf("decided %v (error %v), want no answer", d, err)
				}
				if string(got) != `{"decision":false,"context":{"error":{"message":"no answer"}}}` {
					t.Fatalf("no answer is written as %s", got)
				}
			} else {
				if err != nil {
					t.Fatalf("no answer (%v), want %s", err, c.Decision)
				}
				if !bytes.Equal(got, compact(t, c.Decision)) {
					t.Fatalf("decision\n got %s\nwant %s", got, compact(t, c.Decision))
				}
				if d.Allowed() != want.Decision || d.Refused() == want.Decision {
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
			if !bytes.Equal(body, compact(t, c.Problem)) {
				t.Fatalf("problem\n got %s\nwant %s", body, compact(t, c.Problem))
			}
		})
	}
}

func TestACatalogueIsWrittenAsTheSpecificationHoldsOne(t *testing.T) {
	data, err := os.ReadFile("spec/cases/decide.json")
	if err != nil {
		t.Fatal(err)
	}
	var file decideCases
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	cat, err := mayi.ParseCatalogue(file.Catalogue)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(cat)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, compact(t, file.Catalogue)) {
		t.Fatalf("catalogue\n got %s\nwant %s", got, compact(t, file.Catalogue))
	}
}
