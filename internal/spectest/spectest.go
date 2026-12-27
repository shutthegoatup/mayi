// Package spectest reads the specification's cases for this module's tests.
package spectest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"

	"github.com/shutthegoatup/mayi"
)

// DecideCase is what a producer decides and writes, given what it was asked and knows.
type DecideCase struct {
	Name  string `json:"name"`
	Asked struct {
		Action   string        `json:"action"`
		Resource mayi.Resource `json:"resource"`
	} `json:"asked"`
	Known struct {
		Permitted *bool `json:"permitted"`
		// Kept as written: null, which is no limit, is not the same as nothing.
		Scopes   json.RawMessage `json:"scopes"`
		Standing *struct {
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
}

// RequestCase is the status a decision point a browser calls answers a request with.
type RequestCase struct {
	Name     string          `json:"name"`
	Session  mayi.Subject    `json:"session"`
	Endpoint string          `json:"endpoint"`
	Request  json.RawMessage `json:"request"`
	Status   int             `json:"status"`
}

func read(dir, kind string, cases any, catalogue *json.RawMessage) error {
	data, err := fs.ReadFile(os.DirFS(dir), kind+".json")
	if err != nil {
		return err
	}
	var file struct {
		Kind      string          `json:"kind"`
		Catalogue json.RawMessage `json:"catalogue"`
		Cases     json.RawMessage `json:"cases"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return err
	}
	if file.Kind != kind {
		return fmt.Errorf("%s.json holds %q cases", kind, file.Kind)
	}
	if catalogue != nil {
		*catalogue = file.Catalogue
	}
	return json.Unmarshal(file.Cases, cases)
}

// Decide reads decide.json from dir: its catalogue as written, parsed, and its cases.
func Decide(dir string) (json.RawMessage, *mayi.Catalogue, []DecideCase, error) {
	var raw json.RawMessage
	var cases []DecideCase
	if err := read(dir, "decide", &cases, &raw); err != nil {
		return nil, nil, nil, err
	}
	cat, err := mayi.ParseCatalogue(raw)
	if err != nil {
		return nil, nil, nil, err
	}
	if len(cases) == 0 {
		return nil, nil, nil, fmt.Errorf("decide.json has no cases")
	}
	return raw, cat, cases, nil
}

// Requests reads request.json from dir.
func Requests(dir string) ([]RequestCase, error) {
	var cases []RequestCase
	if err := read(dir, "request", &cases, nil); err != nil {
		return nil, err
	}
	if len(cases) == 0 {
		return nil, fmt.Errorf("request.json has no cases")
	}
	return cases, nil
}

// Inputs is what the case says is known. What it leaves out stays zero: not known.
func (c DecideCase) Inputs(cat *mayi.Catalogue) mayi.Inputs {
	in := mayi.Inputs{Usage: map[mayi.Limit]mayi.Usage{}}
	if p := c.Known.Permitted; p != nil {
		in.Permission = mayi.NotPermitted
		if *p {
			in.Permission = mayi.Permitted
		}
	}
	if raw := c.Known.Scopes; raw != nil {
		var names []string
		if err := json.Unmarshal(raw, &names); err != nil {
			panic(err)
		}
		var scopes []mayi.Scope
		for _, name := range names {
			if s, ok := cat.ScopeNamed(name); ok {
				scopes = append(scopes, s)
			}
		}
		in.Scopes = mayi.Scopes(scopes...)
		if names == nil {
			in.Scopes = mayi.Unscoped()
		}
	}
	if s := c.Known.Standing; s != nil {
		in.Standing = mayi.Standing{Stage: s.Stage, Blocks: s.Blocks}
	}
	if names := c.Known.Features; names != nil {
		var features []mayi.Feature
		for _, name := range *names {
			if f, ok := cat.FeatureNamed(name); ok {
				features = append(features, f)
			}
		}
		in.Features = mayi.Features(features...)
	}
	for name, u := range c.Known.Limits {
		l, ok := cat.LimitNamed(name)
		if !ok {
			continue
		}
		in.Usage[l] = mayi.Used(u.Used)
		if u.HardLimit != nil {
			in.Usage[l] = mayi.Used(u.Used).Of(*u.HardLimit)
		}
	}
	return in
}

// Sources know what the case says is known, of every resource and tenant.
func (c DecideCase) Sources(cat *mayi.Catalogue) mayi.Sources {
	in := c.Inputs(cat)
	return mayi.Sources{
		Tenants: func(_ context.Context, resources []mayi.Resource) ([]mayi.Tenant, error) {
			tenants := make([]mayi.Tenant, len(resources))
			for i := range tenants {
				tenants[i] = "t_1"
			}
			return tenants, nil
		},
		Permissions: func(_ context.Context, queries []mayi.Located) ([]mayi.Permission, error) {
			answers := make([]mayi.Permission, len(queries))
			for i := range answers {
				answers[i] = in.Permission
			}
			return answers, nil
		},
		Scopes:   func(context.Context, mayi.Subject) (mayi.ScopeSet, error) { return in.Scopes, nil },
		Standing: func(context.Context, mayi.Tenant) (mayi.Standing, error) { return in.Standing, nil },
		Features: func(context.Context, mayi.Tenant) (mayi.FeatureSet, error) { return in.Features, nil },
		Usage: func(context.Context, mayi.Tenant, []mayi.Limit) (map[mayi.Limit]mayi.Usage, error) {
			return in.Usage, nil
		},
	}
}

// NoAnswer reports whether the case's decision is no answer: it carries an error.
func (c DecideCase) NoAnswer() bool {
	var d struct {
		Context struct {
			Error json.RawMessage `json:"error"`
		} `json:"context"`
	}
	return json.Unmarshal(c.Decision, &d) == nil && d.Context.Error != nil
}

// Compact is JSON with its insignificant space taken out, for comparing byte for byte.
func Compact(data []byte) string {
	var out bytes.Buffer
	if err := json.Compact(&out, data); err != nil {
		return "not JSON: " + err.Error()
	}
	return out.String()
}

// WrittenNoAnswer is how this module writes a decision that has no answer.
const WrittenNoAnswer = `{"decision":false,"context":{"error":{"message":"no answer"}}}`
