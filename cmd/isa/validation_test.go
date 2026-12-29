package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
)

func TestModelKeyDigest(t *testing.T) {
	for _, test := range []struct {
		input string
		ok    bool
	}{
		{"", false}, {" secret", false}, {"secret ", false}, {"secret\r", false}, {"secret\r\n\n", false}, {"secret\nx", false}, {"secret\x00", false}, {"secret", true}, {"secret\r\n", true}, {"secret\n", true}, {strings.Repeat("x", 8193), false},
	} {
		var out bytes.Buffer
		err := keyDigest(strings.NewReader(test.input), &out)
		if (err == nil) != test.ok || (test.ok && out.String() != core.Digest([]byte("secret"))+"\n") || (!test.ok && out.Len() != 0) {
			t.Fatal("unexpected result")
		}
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatal("key in error")
		}
	}
}

func TestOfflineValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := config.InitDemo(path, "http://127.0.0.1:7310"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{nil, {"--worker"}} {
		var out bytes.Buffer
		if err := validateDeployment(path, args, &out); err != nil || !strings.Contains(out.String(), "2 workspace") {
			t.Fatal(err, out.String())
		}
	}
	if validateDeployment(path, []string{"--remote"}, &bytes.Buffer{}) == nil {
		t.Fatal("unexpected option")
	}
}
