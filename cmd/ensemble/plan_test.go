package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOfflineCapacityPlanning(t *testing.T) {
	t.Setenv("ENSEMBLE_CONFIG", "../../examples/sizing/accounts.json")
	t.Setenv("ENSEMBLE_DATABASE_URL", "unused")
	t.Setenv("EXAMPLE_EAST", "")
	var b bytes.Buffer
	if err := measure([]string{"plan", "../../examples/sizing/load.json"}, &b); err != nil || !strings.Contains(b.String(), "offline_configured_limits") {
		t.Fatal(err)
	}
	name := filepath.Join(t.TempDir(), "load.json")
	for _, body := range []string{`{"minutes":5,"minutes":1}`, `{"pay":true}`, `{"roles":{"lead":{"workers":5}}}`, strings.Repeat(" ", 65536) + "{}"} {
		if err := os.WriteFile(name, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		b.Reset()
		if err := measure([]string{"plan", name}, &b); err == nil || b.Len() > 0 {
			t.Fatalf("invalid load yielded %q", b.String())
		}
	}
}
