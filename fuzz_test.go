package mayi_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/shutthegoatup/mayi"
)

// Whatever parses is a catalogue that writes itself back and finds every action it holds.
func FuzzParseCatalogue(f *testing.F) {
	f.Add([]byte(`[{"name":"members.invite","resource":"studio","access":"write","limit":"seats"}]`))
	f.Add([]byte(`[{"name":"sso.set","resource":"studio","access":"write","feature":"sso"},{"name":"invoice.pay","resource":"studio","access":"exempt"}]`))
	f.Add([]byte(`[{"name":"a","resource":"b","access":"admin"}]`))
	f.Add([]byte(`[]`))
	f.Add([]byte(`null`))
	f.Fuzz(func(t *testing.T, data []byte) {
		cat, err := mayi.ParseCatalogue(data)
		if err != nil {
			return
		}
		written, err := json.Marshal(cat)
		if err != nil {
			t.Fatal(err)
		}
		again, err := mayi.ParseCatalogue(written)
		if err != nil {
			t.Fatalf("%s was written as %s, which does not parse: %v", data, written, err)
		}
		rewritten, err := json.Marshal(again)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(written, rewritten) {
			t.Fatalf("written as %s, then as %s", written, rewritten)
		}
		for _, a := range cat.Actions() {
			if found, ok := cat.Lookup(a.Name()); !ok || found != a {
				t.Fatalf("%q is held and not found", a.Name())
			}
			if f, ok := a.Feature(); ok {
				if named, ok := cat.FeatureNamed(f.Name()); !ok || named != f {
					t.Fatalf("%q needs a feature the catalogue does not know", a.Name())
				}
			}
			if l, ok := a.Limit(); ok {
				if named, ok := cat.LimitNamed(l.Name()); !ok || named != l {
					t.Fatalf("%q counts against a limit the catalogue does not know", a.Name())
				}
			}
		}
	})
}
