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
	"github.com/eoisa/isa-harness/internal/workset"
)

func TestExplainExpiry(t *testing.T) {
	b, err := os.ReadFile("../../web/public/private-policy.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	broken := bytes.Replace(b, []byte("now < grantEnd"), []byte("now <= grantEnd"), 1)
	store, err := workset.Parse(bytes.NewReader(broken))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "input.ndjson")
	page := filepath.Join(dir, "page.json")
	if err := os.WriteFile(file, broken, 0600); err != nil {
		t.Fatal(err)
	}
	id := store.Manifest().Digest
	args := []string{"explain", "--matrix-id", id, "--job", "2"}
	check := func(ctx context.Context, valid bool, flags ...string) policyExplanation {
		t.Helper()
		var b bytes.Buffer
		err := corpusCommand(ctx, append(flags, file), &b)
		if !valid {
			if err == nil || b.Len() != 0 {
				t.Fatalf("untrusted response %s %v", b.String(), err)
			}
			return policyExplanation{}
		}
		var out policyExplanation
		if err != nil || json.Unmarshal(b.Bytes(), &out) != nil {
			t.Fatalf("missing explanation %v %s", err, b.String())
		}
		return out
	}
	ctx := t.Context()
	result := check(ctx, true, args...)
	if result.Source != "local_policy" || result.Manifest != id || result.Grade.Passed != 255 || result.Differences != 1 || len(result.Examples) != 1 {
		t.Fatalf("%+v", result)
	}
	x := result.Examples[0]
	if x.Case != 315 || x.Expected || !x.Actual || x.Input["role"].Value != int64(2) || x.Input["participant"].Value != false || x.Input["now"].Value != x.Input["grantEnd"].Value || x.Input["sessionEnd"].Value != int64(2) {
		t.Fatalf("%+v", x)
	}
	d := core.Mismatches{Mission: core.ID("mission"), Items: []core.Mismatch{{Task: core.ID("task"), Attempt: core.ID("attempt"), Grade: result.Grade}}}
	save := func() {
		t.Helper()
		b, err := json.Marshal(d)
		if err != nil || os.WriteFile(page, b, 0600) != nil {
			t.Fatal("write receipt")
		}
	}
	save()
	full := append(append([]string{}, args...), "--receipt", page)
	if got := check(ctx, true, full...); got.Source != "local_policy_matches_supplied_grade" || got.Grade != result.Grade {
		t.Fatal(got)
	}
	check(ctx, false, append(full, "--job", "3")...)
	check(ctx, false, append(full, "--sample", "0")...)
	check(ctx, false, append(full, "--sample", "21")...)
	check(ctx, false, append(full, "--matrix-id", strings.Repeat("a", 64))...)
	cancelled, stop := context.WithCancel(ctx)
	stop()
	check(cancelled, false, args...)
	d.Items[0].Passed--
	save()
	check(ctx, false, full...)
	d.Items[0].Grade = result.Grade
	d.Items[0].Checker = strings.Repeat("b", 64)
	save()
	check(ctx, false, full...)
	d.Items[0].Grade = result.Grade
	d.Items = append(d.Items, d.Items[0])
	save()
	check(ctx, false, full...)
	if err := os.WriteFile(file, b, 0600); err != nil {
		t.Fatal(err)
	}
	check(ctx, false, args...)
	good, err := workset.Parse(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	r := check(ctx, true, append(args, "--matrix-id", good.Manifest().Digest)...)
	if r.Differences != 0 || len(r.Examples) != 0 || r.Grade.Passed != 256 {
		t.Fatalf("%+v", r)
	}
}
