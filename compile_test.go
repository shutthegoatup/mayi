package mayi_test

import (
	"os/exec"
	"strings"
	"testing"
)

func TestAStringIsNotAnAction(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("the go command is not here to compile with")
	}
	out, err := exec.Command("go", "build", "./testdata/stringaction").CombinedOutput()
	if err == nil {
		t.Fatal("a string was accepted as an action")
	}
	if !strings.Contains(string(out), `cannot use "members.invite"`) {
		t.Fatalf("the build failed for another reason:\n%s", out)
	}
}
