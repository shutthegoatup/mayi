package mayi_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/shutthegoatup/mayi"
)

func TestAScopeIsNeededOfATokenAndOfNobodyElse(t *testing.T) {
	c := mayi.NewCatalogue()
	read, write := c.Scope("read"), c.Scope("write")
	edit := c.Action("edit", "studio", mayi.Exempt, mayi.Within(write))
	for name, tc := range map[string]struct {
		held mayi.ScopeSet
		want string
	}{
		"holds it":      {mayi.Scopes(read, write), "allowed"},
		"no token":      {mayi.Unscoped(), "allowed"},
		"holds another": {mayi.Scopes(read), "refused: scope (write)"},
		"holds none":    {mayi.Scopes(), "refused: scope (write)"},
		"not known":     {mayi.ScopeSet{}, "no answer"},
	} {
		d, err := mayi.Decide(edit, studio, mayi.Inputs{Permission: mayi.Permitted, Scopes: tc.held})
		if d.String() != tc.want || errors.Is(err, mayi.ErrMissingInput) != (tc.want == "no answer") {
			t.Errorf("%s: %v (error %v), want %s", name, d, err, tc.want)
		}
		if got := d.Scope(); (got == "write") != (d.Reason() == mayi.ReasonScope) {
			t.Errorf("%s: scope %q for %v", name, got, d)
		}
	}
}

func TestACheckerAsksForScopesOncePerSubject(t *testing.T) {
	c := mayi.NewCatalogue()
	edit := c.Action("edit", "studio", mayi.Exempt, mayi.Within(c.Scope("write")))
	look := c.Action("look", "studio", mayi.Exempt)
	away := errors.New("away")
	calls := map[mayi.Subject]int{}
	carol := mayi.Subject{Type: "user", ID: "u_carol"}
	src := newWorld().sources()
	src.Permissions = func(_ context.Context, queries []mayi.Located) ([]mayi.Permission, error) {
		answers := make([]mayi.Permission, len(queries))
		for i, q := range queries {
			answers[i] = mayi.Permitted
			if q.Subject == carol && q.Action == edit {
				answers[i] = mayi.NotPermitted
			}
		}
		return answers, nil
	}
	var down bool
	src.Scopes = func(_ context.Context, s mayi.Subject) (mayi.ScopeSet, error) {
		calls[s]++
		switch {
		case s == bob:
			return mayi.Scopes(), nil
		case down:
			return mayi.Unscoped(), away
		}
		return mayi.Unscoped(), nil
	}
	checker := mayi.New(c, src)
	queries := []mayi.Query{ask(alice, edit, studio1), ask(bob, edit, studio1), ask(alice, edit, studio2),
		ask(carol, edit, studio1), ask(carol, look, studio1)}
	const scope = `{"decision":false,"context":{"reason":"scope","scope":{"required":"write"}}}`

	got, err := checker.CheckAll(context.Background(), queries)
	if err != nil {
		t.Fatal(err)
	}
	wantWritten(t, got, yes, scope, yes, notPermitted, yes)
	if len(calls) != 2 || calls[alice] != 1 || calls[bob] != 1 {
		t.Errorf("asked %v", calls)
	}

	down = true
	got, err = checker.CheckAll(context.Background(), queries)
	wantWritten(t, got, noAnswer, scope, noAnswer, notPermitted, yes)
	if !errors.Is(err, away) || !errors.Is(err, mayi.ErrMissingInput) || !strings.Contains(err.Error(), "the scopes source: away") {
		t.Errorf("error %v", err)
	}
}

func TestAScopeDeclaredWronglyPanics(t *testing.T) {
	for name, try := range map[string]func(c *mayi.Catalogue){
		"no name":           func(c *mayi.Catalogue) { c.Scope("") },
		"one OAuth refuses": func(c *mayi.Catalogue) { c.Scope(`a "b"`) },
		"declared twice":    func(c *mayi.Catalogue) { c.Scope("s"); c.Scope("s") },
		"not declared":      func(c *mayi.Catalogue) { c.Action("a", "studio", mayi.Read, mayi.Within(mayi.Scope{})) },
		"two for one action": func(c *mayi.Catalogue) {
			c.Action("a", "studio", mayi.Read, mayi.Within(c.Scope("s")), mayi.Within(c.Scope("t")))
		},
		"another catalogue's": func(c *mayi.Catalogue) {
			c.Action("a", "studio", mayi.Read, mayi.Within(mayi.NewCatalogue().Scope("s")))
		},
		"no source to ask": func(c *mayi.Catalogue) {
			c.Action("a", "studio", mayi.Read, mayi.Within(c.Scope("s")))
			mayi.New(c, newWorld().sources())
		},
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if msg, ok := recover().(string); !ok || !strings.HasPrefix(msg, "mayi: ") {
					t.Fatalf("panicked with %q", msg)
				}
			}()
			try(mayi.NewCatalogue())
		})
	}
}

func TestACatalogueThatWouldDropANeedIsNotRead(t *testing.T) {
	for _, need := range []string{
		`"scope":null`, `"feature":null`, `"limit":null`, `"scope":""`, `"scope":"a b"`, `"scope":["s"]`,
		`"scope":"s","scope":null`, `"scope":"s","SCOPE":"t"`, `"access":"exempt"`,
	} {
		data := `[{"name":"a","resource":"r","access":"write",` + need + `}]`
		if _, err := mayi.ParseCatalogue([]byte(data)); err == nil {
			t.Errorf("read %s", data)
		}
	}
}
