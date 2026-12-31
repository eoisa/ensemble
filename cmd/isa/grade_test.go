package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/sandbox"
	"github.com/eoisa/isa-harness/internal/workset"
)

func expectLocalGrade(t *testing.T, ctx context.Context, valid bool, input string, flags ...string) localGrade {
	t.Helper()
	var b bytes.Buffer
	args := append([]string{"grade"}, flags...)
	err := corpusCommand(ctx, append(args, input), &b)
	if !valid {
		if err == nil || b.Len() != 0 {
			t.Fatal("emitted unapproved or partial grade", err, b.Len())
		}
		return localGrade{}
	}
	var out localGrade
	if err != nil || json.Unmarshal(b.Bytes(), &out) != nil {
		t.Fatal("missing local grade", err)
	}
	for _, s := range []string{"example", "files", "fingerprint", "mission", "provenance", "private", "window", "function", "worker", "body", "trace", "grantEnd"} {
		if strings.Contains(b.String(), s) {
			t.Fatal("unexpected local output", s)
		}
	}
	return out
}

func TestLocalCorpusPolicy(t *testing.T) {
	b, err := os.ReadFile("../../web/public/private-policy.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	b = bytes.Replace(b, []byte("now < grantEnd"), []byte("now <= grantEnd"), 1)
	set, err := workset.Parse(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	file := filepath.Join(t.TempDir(), "one.ndjson")
	if err = os.WriteFile(file, b, 0600); err != nil {
		t.Fatal(err)
	}
	id := set.Manifest().Digest
	digest, err := sandbox.PolicyDigest()
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"--manifest-id", id, "--checker-id", digest, "--job", "2"}
	a := expectLocalGrade(t, ctx, true, file, args...)
	e, _ := set.Entry(2)
	if a.Source != "local_job" || a.Manifest != id || a.Grade.Entry != e || a.Grade.Checker != digest || a.Grade.Passed != 255 || a.Differences != 1 {
		t.Fatal(a)
	}
	receipt := file + ".json"
	mismatch := core.Mismatches{Mission: core.ID("mission"), Items: []core.Mismatch{{Task: core.ID("task"), Attempt: core.ID("attempt"), Grade: a.Grade}}}
	save := func() {
		raw, err := json.Marshal(mismatch)
		if err != nil || os.WriteFile(receipt, raw, 0600) != nil {
			t.Fatal("receipt")
		}
	}
	save()
	full := append(append([]string{}, args...), "--receipt", receipt)
	matched := expectLocalGrade(t, ctx, true, file, full...)
	if matched.Source != "local_job_matches_supplied_grade" || matched.Grade != a.Grade {
		t.Fatal(matched)
	}
	mismatch.Items[0].Grade.Passed--
	save()
	expectLocalGrade(t, ctx, false, file, full...)
	for _, bad := range [][]string{
		nil, args[2:], args[:4],
		{"--manifest-id", core.Digest(nil), "--checker-id", digest, "--job", "2"},
		{"--manifest-id", id, "--checker-id", core.Digest(nil), "--job", "2"},
		{"--manifest-id", id, "--checker-id", digest, "--job", "0"},
		{"--manifest-id", id, "--checker-id", digest, "--job", "99999999"},
		append(args, "--receipt", ""),
		append(args, "--module", ""),
		append(args, "--module", "unused.wasm"),
	} {
		expectLocalGrade(t, ctx, false, file, bad...)
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	expectLocalGrade(t, stopped, false, file, args...)
}

func TestLocalCorpusWASI(t *testing.T) {
	_, digest := prepareFunctionChecker(t)
	var b bytes.Buffer
	if err := workset.Example(&b, 4, 8); err != nil {
		t.Fatal(err)
	}
	set, err := workset.Parse(bytes.NewReader(b.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	file := "input.ndjson"
	if err = os.WriteFile(file, b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	id := set.Manifest().Digest
	ctx := t.Context()
	args := []string{"--manifest-id", id, "--checker-id", digest, "--job", "3"}
	r := expectLocalGrade(t, ctx, true, file, args...)
	e, _ := set.Entry(3)
	if r.Source != "local_job" || r.Manifest != id || r.Grade.Entry != e || r.Grade.Checker != digest || r.Grade.Passed != 8 || r.Differences != 0 {
		t.Fatal(r)
	}
	expectLocalGrade(t, ctx, false, file, append(args, "--module", file)...)
	expectLocalGrade(t, ctx, false, file, "--manifest-id", id, "--checker-id", core.Digest(nil), "--job", "3")
	changed := bytes.Replace(b.Bytes(), []byte("return limit - occupied;"), []byte("return 99;"), 1)
	if bytes.Equal(changed, b.Bytes()) || os.WriteFile(file, changed, 0600) != nil {
		t.Fatal("unchanged")
	}
	expectLocalGrade(t, ctx, false, file, args...)
	failed, err := workset.Parse(bytes.NewReader(changed))
	if err != nil {
		t.Fatal(err)
	}
	args[1] = failed.Manifest().Digest
	diff := expectLocalGrade(t, ctx, true, file, args...)
	// Only the four rows with spare capacity reach the changed return.
	if diff.Differences != 4 || diff.Grade.Passed != 4 || diff.Manifest == id {
		t.Fatal("did not grade the different program", diff)
	}
}
