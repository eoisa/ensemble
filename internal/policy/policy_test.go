package policy

import (
	"github.com/eoisa/isa-harness/internal/project"
	"strings"
	"testing"
)

var names = []string{"session", "member", "owner", "fresh", "age"}
var sample = []project.Scalar{{Value: true}, {Value: int64(1)}, {Value: int64(1)}, {Value: true}, {Value: int64(10)}}

const guard = "session && (member == owner || (fresh && age < 3600 && age >= 0))"

func TestPolicy(t *testing.T) {
	p, err := Compile(guard, names, sample)
	if err != nil {
		t.Fatal(err)
	}
	j := p.Start()
	for _, tc := range []struct {
		session, fresh bool
		actor, age     int64
		want           bool
	}{
		{true, true, 1, 6800, true}, {true, true, 2, 3599, true}, {true, true, 2, 3600, false}, {false, true, 1, 99, false}, {true, true, 2, -1, false}, {true, false, 2, 10, false},
	} {
		got, err := j.Decide([]project.Scalar{{Value: tc.session}, {Value: tc.actor}, {Value: int64(1)}, {Value: tc.fresh}, {Value: tc.age}})
		if err != nil || got != tc.want {
			t.Fatal(tc, got, err)
		}
	}
	for _, text := range []string{"", "member", "unknown", "null", "session || 1", "age+3 > 0", "age>0.1", "age>1000000001", "age>int(1)", "[0].exists(x, x==1)", "age == 2 ? owner : member", "age > (owner-member)", "session ? string(1) : null", "session && " + strings.Repeat("(session || ", 90) + "session" + strings.Repeat(")", 90)} {
		if _, err := Compile(text, names, sample); err == nil {
			t.Fatalf("accepted %q", text)
		}
	}
}
func BenchmarkPolicy(b *testing.B) {
	p, err := Compile(guard, names, sample)
	if err != nil {
		b.Fatal(err)
	}
	j := p.Start()
	args := append([]project.Scalar(nil), sample...)
	args[1].Value = int64(2)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := j.Decide(args); err != nil {
			b.Fatal(err)
		}
	}
}
