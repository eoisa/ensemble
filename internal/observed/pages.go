package observed

import (
	"context"
	"sync/atomic"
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
