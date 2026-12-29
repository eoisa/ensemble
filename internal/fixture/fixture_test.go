package fixture

import (
	"strings"
	"testing"
)

func TestSealedProduct(t *testing.T) {
	base := Source()
	if err := base.Validate(); err != nil {
		t.Fatal(err)
	}
	start, err := Check(base)
	if err != nil || start != (Result{Invitations: 6, Denials: 8, Regression: 8}) {
		t.Fatal(start, err)
	}
	after, diff, err := base.Apply(Patch())
	if err != nil || !strings.Contains(diff, "-"+badLine) {
		t.Fatal(diff, err)
	}
	end, err := Check(after)
	if err != nil || !end.Pass() {
		t.Fatal(end, err)
	}
	after.Files[File] = "while(true){}"
	if _, err = Check(after); err == nil {
		t.Fatal("untrusted program allowed")
	}
	if text, err := Baseline(base); err != nil || !strings.Contains(text, "35%") {
		t.Fatal(text, err)
	}
}
