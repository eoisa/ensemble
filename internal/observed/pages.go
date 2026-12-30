package observed

import (
	"context"
	"errors"
	"sync/atomic"
)

// Fixed stop categories cross the engine/checker boundary. Never propagate
// a driver's error or guest text into a workspace's mission history.
var (
	ErrRevoked        = errors.New("authorization was withdrawn")
	ErrControlRead    = errors.New("unable to confirm authorization")
	ErrControlTimeout = errors.New("authorization check timed out")
	ErrRenewalTimeout = errors.New("lease renewal timed out")
	ErrRenewal        = errors.New("unable to confirm lease renewal")
)

// Page progress is an ungraded diagnostic. Each invocation gets its own
// counter and the lease renewal reads only fully evaluated pages.
type pageKey struct{}

func TrackPages(ctx context.Context) (context.Context, func() int) {
	var count atomic.Int64
	return context.WithValue(ctx, pageKey{}, &count), func() int { return int(count.Load()) }
}

func PageComplete(ctx context.Context, completed int) {
	if n, ok := ctx.Value(pageKey{}).(*atomic.Int64); ok {
		n.Store(int64(completed))
	}
}
