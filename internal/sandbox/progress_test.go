package sandbox

import (
	"testing"
	"time"
)

func TestProgressMustExactlyCoverSuite(t *testing.T) {
	for _, test := range []struct {
		order []uint32
		ready bool
	}{
		{nil, false}, {[]uint32{0, 1, 2, 3}, false}, {[]uint32{1, 2}, false},
		{[]uint32{1, 2, 3}, true}, {[]uint32{1, 3, 2}, false}, {[]uint32{1, 1, 2, 3}, false},
		{[]uint32{1, 2, 3, 4}, false}, {[]uint32{1, 2, 3, 3}, false}, {[]uint32{2, 3}, false},
	} {
		var s suite
		start := time.Now()
		for i, n := range test.order {
			s.mark(n, start.Add(time.Duration(i)*time.Millisecond*10))
		}
		if test.ready == s.finish(3).Empty() {
			t.Fatal(test.order)
		}
	}
}
