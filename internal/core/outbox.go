package core

import "context"

// PendingHint returns the highest pending control event for a single scope.
// Older installations may contain private audit rows. They never qualify.
func (s *Store) PendingHint(ctx context.Context, scope Scope) (int64, error) {
	var seq int64
	err := s.run(ctx, Principal{Scope: scope}, false, false, func(t *Tx) error {
		t.read(`SELECT o.seq FROM isa.outbox o JOIN isa.events e USING(tenant,space,seq)
    WHERE NOT o.sent AND e.mission<>'' AND NOT(e.data ? 'private')
    ORDER BY o.seq DESC LIMIT 1`, &seq)
		return t.failure
	})
	return seq, err
}

// ConfirmHint advances only after the broker has acknowledged a publish.
// Concurrent commits with a later sequence remain pending. A crash before
// confirmation can replay a hint but cannot grant a worker any authority.
func (s *Store) ConfirmHint(ctx context.Context, scope Scope, through int64) error {
	if through <= 0 {
		return ErrInvalid
	}
	return s.system(ctx, scope, func(t *Tx) error {
		t.exec("UPDATE isa.outbox SET sent=true WHERE NOT sent AND seq<=$1", through)
		return t.failure
	})
}
