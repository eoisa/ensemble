package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Include the individual mission collections behind the wildcard, so adding
// a collection also requires documenting it and exporting a named method.
func TestCoverage(t *testing.T) {
	source, err := os.ReadFile("../../internal/httpapi/server.go")
	if err != nil {
		t.Fatal(err)
	}
	wanted := map[string]bool{}
	for _, pair := range regexp.MustCompile(`mux.HandleFunc\("((?:GET|POST) /[^"]+)"`).FindAllSubmatch(source, -1) {
		wanted[string(pair[1])] = true
	}
	delete(wanted, "GET "+m+"{collection}")
	_, part, ok := strings.Cut(string(source), `switch r.PathValue("collection") {`)
	if !ok {
		t.Fatal("missing collection handler")
	}
	part, _, _ = strings.Cut(part, "default:")
	for _, line := range strings.Split(part, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "case ") {
			for _, name := range regexp.MustCompile(`"([a-z-]+)"`).FindAllStringSubmatch(line, -1) {
				wanted["GET "+m+name[1]] = true
			}
		}
	}
	names := map[string]bool{}
	for _, r := range routes {
		key := "GET " + r.Path
		if r.Body != nil {
			key = "POST " + r.Path
		}
		if !wanted[key] || names[r.Name] {
			t.Errorf("unknown or duplicate %s %s", key, r.Name)
		}
		delete(wanted, key)
		names[r.Name] = true
	}
	for missing := range wanted {
		t.Errorf("no SDK operation for %s", missing)
	}
}
func TestOperationDirectory(t *testing.T) {
	guide, err := os.ReadFile("../../docs/applications.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, _ := strings.Cut(string(guide), "## SDK operation directory")
	section, _, _ = strings.Cut(section, "\n## ")
	listed := map[string]int{}
	method := regexp.MustCompile("`([a-zA-Z0-9]+)`")
	for line := range strings.SplitSeq(section, "\n") {
		if strings.HasPrefix(line, "|") {
			for _, m := range method.FindAllStringSubmatch(line, -1) {
				listed[m[1]]++
			}
		}
	}
	for _, route := range routes {
		if listed[route.Name] != 1 {
			t.Errorf("expected one directory entry for %s, got %d", route.Name, listed[route.Name])
		}
		delete(listed, route.Name)
	}
	for name := range listed {
		t.Errorf("unknown SDK operation in directory: %s", name)
	}
}

func TestCurrent(t *testing.T) {
	files, err := generate()
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range files {
		file, err := os.ReadFile(filepath.Join("../..", name))
		if err != nil || !bytes.Equal(file, data) {
			t.Errorf("stale %s, run go run ./cmd/sdkgen", name)
		}
	}
}
