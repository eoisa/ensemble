package execution

import (
	"context"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
)

// A replacement checker can finish many pages before its first ordinary
// heartbeat. Offer a single earlier renewal only for uncharged matrix work
// with positive page evidence. A missed probe leaves the normal clock alone.
// The ordinary renewal transaction still checks the current authorization,
// epoch, source and monotonic progress. Nothing here can accept a grade.
func renewWhileRunning(ctx context.Context, job core.Job, progress func() int, renew func(core.Job) error) error {
	const interval = core.Lease / 3
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var probe <-chan time.Time
	if progress != nil && job.MatrixClock() {
		probe = time.After(2 * time.Second)
	}
	for {
		sample := job
		select {
		case <-ctx.Done():
			return nil
		case <-probe:
			probe = nil
			sample.PageCases = progress()
			if sample.PageCases <= 0 {
				continue
			}
			ticker.Reset(interval)
		case <-ticker.C:
			probe = nil
			if progress != nil {
				sample.PageCases = progress()
			}
		}
		if ctx.Err() != nil {
			return nil
		}
		if err := renew(sample); err != nil {
			return err
		}
	}
}
