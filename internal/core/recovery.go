package core

import (
	"context"
	"errors"
	"fmt"
)

var ErrRecovery = errors.New("restored workspace awaiting offline review")

// QuarantineRestore runs against an isolated, restored database before any
// service is allowed to connect. It has no provider, broker or GitHub client.
// Even an effect that appears queued may have been sent after the snapshot.
func (s *Store) QuarantineRestore(ctx context.Context, scope Scope, caseID string) error {
	if s.pins != nil || !ValidID(caseID) {
		return ErrInvalid
	}
	return s.system(ctx, scope, func(t *Tx) error {
		var previous string
		t.read("SELECT recovery_case FROM ensemble.workspaces", &previous)
		if t.pin().Pending {
			if previous == caseID {
				return nil
			}
			return ErrConflict
		}
		if previous == caseID {
			return ErrConflict
		}
		t.Workspace.Frozen = true
		t.Workspace.Revision++
		t.exec(`UPDATE ensemble.workspaces SET recovery_case=$1, recovery_pending=true,
     config_version=config_version+1,incarnation=$2,recovery_receipt=''`, caseID, ID("restore"))
		t.exec("DELETE FROM ensemble.login_challenges")
		// A paused application workflow may have resumed and produced an
		// external write after the backup. No restored plan can be replayed.
		for _, w := range list[Workflow](t, `SELECT data FROM ensemble.workflows WHERE data->>'state' IN ('running','paused')`) {
			t.haltWorkflow(&w, "cancelled")
			t.saveWorkflow(&w, "quarantined", "")
		}
		t.exec("UPDATE ensemble.sessions SET revoked=$1 WHERE revoked IS NULL", t.Now)
		t.exec(`UPDATE ensemble.reviews SET data=jsonb_set(data,'{expires}',to_jsonb($1::timestamptz))
          WHERE (data->>'expires')::timestamptz>$1`, t.Now)
		t.exec("UPDATE ensemble.members SET forum_cursor=forum_cursor+1")
		for _, m := range list[Mission](t, `SELECT data FROM ensemble.missions WHERE data->>'state' NOT IN ('cancelled','delivered','failed','archived')`) {
			t.invalidate(&m, "archived", "Archived during restore. Reconcile external records before starting new work.")
		}
		t.exec(`UPDATE ensemble.effects SET data=data||'{"state":"unknown","detail":"Check external records after restore"}'::jsonb
        WHERE data->>'state'<>'confirmed'`)
		t.exec(`UPDATE ensemble.decisions SET data=data||'{"state":"superseded"}'::jsonb WHERE data->>'state'='pending'`)
		t.exec("UPDATE ensemble.outbox SET sent=true WHERE NOT sent")
		t.record(Event{Kind: "recovery.quarantined", Private: true, Subject: caseID, Detail: "Archived unfinished work and invalidated old grants"})
		return t.failure
	})
}

// RestoreReview is an explicit operator attestation. AdditionalMicros is
// external liability that was not already spent or held at the backup point.
type RestoreReview struct {
	Scope
	Case             string `json:"case"`
	Evidence         string `json:"evidence"`
	Revocations      bool   `json:"revocationsReapplied"`
	Erasures         bool   `json:"erasuresReapplied"`
	Reconciled       bool   `json:"remoteReceiptsChecked"`
	AdditionalMicros *int64 `json:"additionalMicros"`
}

func (r RestoreReview) Valid() bool {
	return r.Scope.Valid() && ValidID(r.Case) && ValidID(r.Evidence) && r.Revocations && r.Erasures && r.Reconciled && r.AdditionalMicros != nil && *r.AdditionalMicros >= 0
}

// ClearRestore permits a new deployment to start in frozen mode. It cannot
// reopen admission, restart archived missions, send effects or release holds.
func (s *Store) ClearRestore(ctx context.Context, d Deployment, r RestoreReview) error {
	if s.pins != nil || !r.Valid() || r.Scope != d.Scope {
		return ErrInvalid
	}
	return s.system(ctx, d.Scope, func(t *Tx) error {
		pin := t.pin()
		if pin.Digest != d.Digest || pin.Digest == "" {
			return ErrConfiguration
		}
		var previous, receipt string
		t.read("SELECT recovery_case FROM ensemble.workspaces", &previous)
		t.read("SELECT recovery_receipt FROM ensemble.workspaces", &receipt)
		if r.Case != previous {
			return ErrConflict
		}
		if !pin.Pending {
			if receipt == fingerprint(r) {
				return nil
			}
			return ErrConflict
		}
		if !t.Workspace.Frozen || *r.AdditionalMicros > t.Workspace.Budget-t.Workspace.Held-t.Workspace.Spent {
			return ErrLimit
		}
		t.Workspace.Spent += *r.AdditionalMicros
		t.Workspace.Revision++
		t.exec("UPDATE ensemble.workspaces SET recovery_pending=false,recovery_receipt=$1 WHERE recovery_pending", fingerprint(r))
		t.exec("UPDATE ensemble.outbox SET sent=true WHERE NOT sent")
		t.record(Event{Kind: "recovery.reviewed", Private: true, Subject: r.Case, Detail: fmt.Sprintf("Evidence %s · accounted %d additional microdollars · admission remains frozen", r.Evidence, *r.AdditionalMicros)})
		return t.failure
	})
}
