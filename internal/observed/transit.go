package observed

import "time"

// Transit carries observations from the trusted checker process through
// one private pipe. Durations use one process's monotonic clock. There are
// no wall timestamps, source data or worker-supplied execution intervals.
type Transit struct {
	Elapsed time.Duration
	Parts   []Offset
}
type Offset struct{ First, Last, MaxGap time.Duration }

// Export brackets a complete matrix job. A cancelled or empty capture
// cannot supply timings for a grade.
func (c Capture) Export(start, finish time.Time) Transit {
	if c.Empty() || c.transit != 0 {
		return Transit{}
	}
	packet := Transit{Elapsed: finish.Sub(start)}
	for _, part := range c.parts {
		packet.Parts = append(packet.Parts, Offset{part.first.Sub(start), part.last.Sub(start), part.gap})
	}
	return packet
}

// Receive places a child interval inside the worker's request and response.
// Since the child began after send and ended before receive, its clock
// origin lies inside an interval of width parent elapsed - child elapsed.
// Add half that width (rounded up) to both endpoint guards at projection.
// This removes credit for startup, queueing, IPC and uncertain boundaries.
// The usual database and clock uncertainty guards still apply.
func (packet Transit) Receive(sent, received time.Time) Capture {
	return packet.receive(sent, received, false)
}

// ReceivePolicy validates the tighter bound selected by the worker from
// its approved manifest. The child cannot choose the acceptable gap.
func (packet Transit) ReceivePolicy(sent, received time.Time) Capture {
	return packet.receive(sent, received, true)
}

func (packet Transit) receive(sent, received time.Time, policy bool) Capture {
	outer := received.Sub(sent)
	if sent.IsZero() || packet.Elapsed <= 0 || outer < packet.Elapsed || outer > 2*time.Hour || len(packet.Parts) < 1 || len(packet.Parts) > maxSegments {
		return Capture{}
	}
	slack := outer - packet.Elapsed
	anchor := sent.Add(slack / 2)
	out := Capture{policy: policy, transit: (slack + 1) / 2}
	var prev time.Duration
	for i, part := range packet.Parts {
		if part.First < 0 || part.Last < part.First || part.Last > packet.Elapsed || part.MaxGap < 0 || part.MaxGap > out.gapLimit() ||
			part.MaxGap > part.Last-part.First || (part.First == part.Last) != (part.MaxGap == 0) ||
			i > 0 && part.First-prev <= out.gapLimit() {
			return Capture{}
		}
		out.parts = append(out.parts, sequence{anchor.Add(part.First), anchor.Add(part.Last), part.MaxGap})
		prev = part.Last
	}
	return out
}
