package httpapi

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
)

// An SQL post quota runs only after a writer reaches the database. Bound
// ordinary forum traffic earlier, including searches and the legacy board.
// A waiting writer still occupies a slot here even when it has not yet
// borrowed a connection. Incident, hold and access controls bypass this gate.
type forumAdmission struct {
	slots, pending chan struct{}
	perCustomer    int
	mu             sync.Mutex
	active         map[string]*forumCustomer
}

type forumCustomer struct {
	requests int
	slots    chan struct{}
}

func newForumAdmission(pool int) *forumAdmission {
	limit := max(1, min(32, pool/2))
	return &forumAdmission{slots: make(chan struct{}, limit), pending: make(chan struct{}, limit*2), perCustomer: max(1, min(2, limit/2)), active: make(map[string]*forumCustomer)}
}

// Leave room for near-simultaneous invalidations of a thread and its
// claim history. The caller owns a pending slot throughout all three waits.
// No connection or global execution permit is held waiting for a tenant.
func forumTurn(ctx context.Context, slots chan struct{}, run func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case slots <- struct{}{}:
	default:
		timer := time.NewTimer(150 * time.Millisecond)
		defer timer.Stop()
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return errForumBusy
		}
	}
	defer func() { <-slots }()
	if err := ctx.Err(); err != nil {
		return err
	}
	return run()
}

func (f *forumAdmission) do(ctx context.Context, tenant string, authenticate, run func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case f.pending <- struct{}{}:
	default:
		return errForumBusy
	}
	defer func() { <-f.pending }()
	// A cookie's scope is a lookup hint. A forged cookie cannot take a
	// customer's allowance. The ordinary transaction rechecks the credential
	// and permissions, including revocations between the two transactions.
	if err := forumTurn(ctx, f.slots, authenticate); err != nil {
		return err
	}
	f.mu.Lock()
	q := f.active[tenant]
	if q == nil {
		q = &forumCustomer{slots: make(chan struct{}, f.perCustomer)}
		f.active[tenant] = q
	}
	q.requests++
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		q.requests--
		if q.requests == 0 {
			delete(f.active, tenant)
		}
		f.mu.Unlock()
	}()
	return forumTurn(ctx, q.slots, func() error { return forumTurn(ctx, f.slots, run) })
}

type transaction = func(context.Context, core.Principal, func(*core.Tx) error) error

// Release both permits before writing a byte to a potentially slow client.
func (s *Server) forumTransaction(v viewer, run transaction) transaction {
	return func(ctx context.Context, p core.Principal, fn func(*core.Tx) error) error {
		if p != v.p {
			return core.ErrDenied
		}
		return s.forum.do(ctx, p.Tenant, func() error {
			return s.Store.View(ctx, p, func(t *core.Tx) error { return v.check(t, false) })
		}, func() error { return run(ctx, p, fn) })
	}
}

func (s *Server) forumRead(w http.ResponseWriter, r *http.Request, v viewer, audited bool, fn endpoint) {
	s.read(w, r, v, s.forumTransaction(v, s.reader(audited)), fn)
}

func (s *Server) boardQuery(fn endpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, ok := s.principal(w, r)
		if ok {
			s.forumRead(w, r, v, true, fn)
		}
	}
}
