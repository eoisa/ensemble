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

func TestSharingDoesNotInventProgress(t *testing.T) {
	s := suite{share: true}
	start := time.Now()
	for n := uint32(1); n <= 24; n++ {
		at := start.Add(time.Duration(n) * time.Millisecond)
		if n > 8 {
			at = at.Add(time.Second)
		}
		s.mark(n, at)
	}
	if s.finish(24).Empty() || !s.finish(25).Empty() {
		t.Fatal("sharing changed required completion count")
	}
	packet := s.finish(24).Export(start, start.Add(2*time.Second))
	if len(packet.Parts) != 2 || packet.Parts[0].First != time.Millisecond || packet.Parts[0].Last != 8*time.Millisecond ||
		packet.Parts[1].First != time.Second+9*time.Millisecond || packet.Parts[1].Last != time.Second+24*time.Millisecond {
		t.Fatal("scheduler turn bridged a gap or moved a comparison", packet.Parts)
	}
	s.mark(24, start.Add(2*time.Second))
	if !s.finish(24).Empty() {
		t.Fatal("duplicate observation accepted")
	}
}
