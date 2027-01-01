package intake

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/project"
)

func locatedFixture(t *testing.T) (string, string, func(...string) string, func(string, string), Portfolio) {
	t.Helper()
	dir, git, put := repo(t)
	put("app/onboard/a.js", "function join(active) {\n  return allowed(active);\n}\n")
	put("app/onboard/rules/allow.js", "function allowed(x) {\n  return x;\n}\n")
	put("app/onboard/b.js", "  export function renew(x) {\n  return x;\n}\n")
	put("app/onboard/comments.js", "// function join(){}\n/* function renew(){} */")
	put("app/onboard/more.js", "function unrelated(x) {\n  return 'PRIVATE_SOURCE';\n}\n")
	put("app/onboard/secret.js", "function join() {}")
	put("app/onboard/vendor.test.js", "function join() {}")
	put("app/onboard/tests/ignored.js", "function join() {}")
	put("app/onboard/other.txt", "PRIVATE_TEXT")
	put("app/onboard/tooLong.js", strings.Repeat("x", 3201))
	put("app/onboard/task.js", "function join(){}")
	put("app/onboard/empty.js", "")
	put("app/onboarding/out.js", "function join() {}")
	if err := os.Symlink("../onboarding/out.js", filepath.Join(dir, "app/onboard/link.js")); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("update-index", "--chmod=+x", "app/onboard/task.js")
	git("commit", "-qm", "product")
	base := git("rev-parse", "HEAD")
	area := func(group, name, path string) Area {
		return Area{Group: group, Brief: "PRIVATE_BRIEF", Checks: project.FunctionChecks{Path: path, Function: name, Cases: []project.FunctionCase{
			{Args: []project.Scalar{{Value: true}}, Expect: project.Scalar{Value: false}},
			{Args: []project.Scalar{{Value: false}}, Expect: project.Scalar{Value: true}},
		}}}
	}
	p := Portfolio{Name: "PRIVATE_PRODUCT", Outcome: project.Measurement{Name: "activated", CSV: "step,yes,all\na,2,10\nb,2,3\n", Group: "step", Successes: "yes", Trials: "all"}, Areas: []Area{area("a", "join", ""), area("b", "", "app/onboard/b.js")}}
	p.Areas[0].Checks.Helpers = []project.FunctionTarget{{Function: "allowed"}}
	return dir, base, git, put, p
}

func TestLocatePortfolio(t *testing.T) {
	dir, base, git, put, p := locatedFixture(t)
	serialize := func(p Portfolio) []byte {
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	raw := bytes.ReplaceAll(serialize(p), []byte(`"path":"",`), nil)
	put("app/onboard/rules/allow.js", "local changes")
	put("app/onboard/new.js", "function join(x){}")
	t.Setenv("GIT_DIR", t.TempDir())
	ctx := context.Background()
	receipt, data, err := LocatePortfolio(ctx, dir, base, "app/onboard", raw)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Base != base || receipt.Under != "app/onboard" || receipt.Inspected != 5 || receipt.Skipped != 8 || receipt.Input != digest(raw) || receipt.SHA256 != digest(data) || len(receipt.Matches) != 3 {
		t.Fatalf("unreproducible report %+v", receipt)
	}
	summary, err := json.Marshal(receipt)
	if err != nil || bytes.Contains(summary, []byte("PRIVATE")) || bytes.Contains(summary, []byte("unrelated")) || bytes.Contains(summary, []byte("more.js")) || bytes.Contains(summary, []byte("expect")) {
		t.Fatal("exposed private input")
	}
	p.Areas[0].Checks.Path = "app/onboard/a.js"
	p.Areas[0].Checks.Helpers[0].Path = "app/onboard/rules/allow.js"
	p.Areas[1].Checks.Function = "renew"
	if !bytes.Equal(data, append(serialize(p), '\n')) {
		t.Fatal("owner-provided fields changed")
	}
	for i, m := range receipt.Matches {
		if m.Area != []int{1, 1, 2}[i] || m.Helper != []int{0, 1, 0}[i] || m.Located != []string{"path", "path", "function"}[i] || m.Bytes <= 0 || len(m.SHA256) != 64 {
			t.Fatal(m)
		}
	}
	again, b, err := LocatePortfolio(ctx, dir, base, "app/onboard", data)
	if err != nil || !bytes.Equal(b, data) || again.Matches[0].Located != "confirmed" {
		t.Fatal("explicit resolution", err)
	}
	git("add", "app/onboard/new.js")
	git("commit", "-qm", "duplicate")
	dup := git("rev-parse", "HEAD")
	if _, out, err := LocatePortfolio(ctx, dir, dup, "app/onboard", raw); err == nil || out != nil || !strings.Contains(err.Error(), "area 1 entry matches multiple") {
		t.Fatal("duplicate accepted", err)
	}
	if _, out, err := LocatePortfolio(ctx, dir, dup, "app/onboard", data); err != nil || !bytes.Equal(out, data) {
		t.Fatal("explicit path did not resolve ambiguity", err)
	}
	if _, out, err := LocatePortfolio(ctx, dir, base, "app/onboard", raw); err != nil || !bytes.Equal(out, data) {
		t.Fatal("new commit altered pinned result", err)
	}
}

func TestLocateRefusesAmbiguityAndPrivateInputs(t *testing.T) {
	dir, base, git, put, p := locatedFixture(t)
	ctx := context.Background()
	serialize := func(p Portfolio) []byte {
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	reject := func(commit, under string, raw []byte) {
		t.Helper()
		r, b, err := LocatePortfolio(ctx, dir, commit, under, raw)
		if err == nil || b != nil || len(r.Matches) > 0 || r.Base != "" || strings.Contains(err.Error(), "PRIVATE") || strings.Contains(err.Error(), dir) {
			t.Fatalf("unvalidated or disclosed private record %v %v", r, err)
		}
	}
	raw := serialize(p)
	for _, path := range []string{"", ".", "..", "app/../app", "app//onboard", "app/onboard/", "/app/onboard", "app/*", ":(glob)app/**", "app/.ssh", "app/tests", "app/.git", "-r", "app/node_modules", "APP/onboard", "app/onboard/link.js", "app/onboard/new"} {
		reject(base, path, raw)
	}
	for _, ref := range []string{"", "HEAD", base[:8], "--help", strings.Repeat("a", 40), git("rev-parse", "HEAD:app/onboard")} {
		reject(ref, "app/onboard", raw)
	}
	for _, mod := range []func(*Portfolio){
		func(p *Portfolio) { p.Areas = p.Areas[:1] },
		func(p *Portfolio) { p.Areas[0].Checks.Path = "app/onboarding/out.js" },
		func(p *Portfolio) { p.Areas[0].Checks.Helpers[0].Path = "other/out.js" },
		func(p *Portfolio) { p.Areas[0].Checks.Path = "app/onboard/tests/ignored.js" },
		func(p *Portfolio) { p.Areas[0].Checks.Path = "app/onboard/link.js" },
		func(p *Portfolio) { p.Areas[0].Checks.Path = "app/onboard/task.js" },
		func(p *Portfolio) { p.Areas[0].Checks.Path = "app/onboard/tooLong.js" },
		func(p *Portfolio) { p.Areas[0].Checks.Path = "app/onboard/comments.js" },
		func(p *Portfolio) { p.Areas[0].Checks.Function = "PRIVATE_NAME" },
		func(p *Portfolio) { p.Areas[0].Checks.Function = "" },
		func(p *Portfolio) { p.Areas[0].Checks.Helpers[0].Function = "unknown" },
		func(p *Portfolio) { p.Areas[0].Checks.Helpers[0].Function = "join" },
		func(p *Portfolio) { p.Areas[0].Checks.Helpers = []project.FunctionTarget{{}, {}, {}, {}} },
		func(p *Portfolio) { p.Areas[0].Checks.Cases = p.Areas[0].Checks.Cases[:1] },
		func(p *Portfolio) { p.Areas[1].Group = "PRIVATE_OTHER" },
		func(p *Portfolio) { p.Areas[1].Checks.Function = "join" },
		func(p *Portfolio) { p.Areas[1].Checks.Path = "app/onboard/a.js" },
		func(p *Portfolio) { p.Outcome.CSV = "PRIVATE_DATA" },
	} {
		var q Portfolio
		if err := json.Unmarshal(raw, &q); err != nil {
			t.Fatal(err)
		}
		mod(&q)
		reject(base, "app/onboard", serialize(q))
	}
	reject(base, "app/onboard", append([]byte(`{"name":"PRIVATE_NAME",`), raw[1:]...))
	put("app/onboard/add.js", "function add(x){return x}\x00PRIVATE_BODY")
	git("add", "app/onboard/add.js")
	git("commit", "-qm", "binary")
	reject(git("rev-parse", "HEAD"), "app/onboard", raw)
}

func TestLocateDirectoryBounds(t *testing.T) {
	entry := "100644 blob " + strings.Repeat("a", 40) + "   33\tapp/example.js\x00"
	for _, input := range []string{"", entry[:len(entry)-1], entry[1:12] + "\x00", strings.Replace(entry, "app/", "apple/", 1), strings.Replace(entry, " 33", " -1", 1), strings.Repeat(entry, 257)} {
		if _, _, err := directoryPaths([]byte(input), "app"); err == nil {
			t.Fatal("unbounded directory")
		}
	}
}
