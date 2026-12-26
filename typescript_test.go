package mayi_test

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/shutthegoatup/mayi"
	"github.com/shutthegoatup/mayi/internal/spectest"
)

// testdata/catalogue.gen.ts is the catalogue the TypeScript client's own tests compile against.
func TestACatalogueIsWrittenForTypeScriptAsItsClientReadsOne(t *testing.T) {
	_, cat, _, err := spectest.Decide("spec/cases")
	if err != nil {
		t.Fatal(err)
	}
	var got bytes.Buffer
	if err := cat.WriteTypeScript(&got); err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/catalogue.gen.ts")
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != string(want) {
		t.Fatalf("catalogue\n got %s\nwant %s", got.String(), want)
	}
}

func TestAnActionNamedForThePrototypeIsStillAKey(t *testing.T) {
	cat := mayi.NewCatalogue()
	cat.Action("__proto__", "studio", mayi.Read)
	cat.Action(`say "hi"`, "a\\b", mayi.Read)
	var got bytes.Buffer
	if err := cat.WriteTypeScript(&got); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{`  ["__proto__"]: "studio",`, `  "say \"hi\"": "a\\b",`} {
		if !strings.Contains(got.String(), line+"\n") {
			t.Errorf("no line %s in\n%s", line, got.String())
		}
	}
}

type refusesWrites struct{}

var errRefused = errors.New("refused")

func (refusesWrites) Write([]byte) (int, error) { return 0, errRefused }

func TestAWriteThatFailsIsReported(t *testing.T) {
	if err := mayi.NewCatalogue().WriteTypeScript(refusesWrites{}); !errors.Is(err, errRefused) {
		t.Fatalf("error %v, want the writer's", err)
	}
}
