package httpapi

import (
	"context"
	"net/http"
	"sync"

	"github.com/eoisa/isa-harness/internal/core"
)

// An SQL post quota runs only after a writer reaches the database. Bound
// ordinary forum traffic earlier, including searches and the legacy board.
// A waiting writer still occupies a slot here even when it has not yet
// borrowed a connection. Incident, hold and access controls bypass this gate.
type forumAdmission struct {
	slots       chan struct{}
	perCustomer int
	mu          sync.Mutex
	active      map[string]int
}

func newForumAdmission(pool int) *forumAdmission {
	limit := max(1, min(32, pool/2))
	return &forumAdmission{slots: make(chan struct{}, limit), perCustomer: max(1, min(2, limit/2)), active: make(map[string]int)}
}

func (f *forumAdmission) do(ctx context.Context, tenant string, authenticate, run func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case f.slots <- struct{}{}:
	default:
		return errForumBusy
	}
	defer func() { <-f.slots }()
	// A cookie's scope is a lookup hint. A forged cookie cannot take a
	// customer's allowance. The ordinary transaction rechecks the credential
	// and permissions, including revocations between the two transactions.
	if err := authenticate(); err != nil {
		return err
	}
	f.mu.Lock()
	if f.active[tenant] >= f.perCustomer {
		f.mu.Unlock()
		return errForumBusy
	}
	f.active[tenant]++
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.active[tenant]--
		if f.active[tenant] == 0 {
			delete(f.active, tenant)
		}
		f.mu.Unlock()
	}()
	return run()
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
