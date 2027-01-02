package core

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestRestoreFenceAndReceipt(t *testing.T) {
	raw := database(t)
	d := deployment()
	first := install(t, raw, d, false)
	p := Principal{d.Scope, "admin"}
	id := makeMission(t, first, p, 300, false)
	before := take(t, first, p, 100)
	if err := raw.QuarantineRestore(t.Context(), d.Scope, "exercise"); err != nil {
		t.Fatal(err)
	}
	if err := first.Ready(t.Context()); !errors.Is(err, ErrConfiguration) {
		t.Fatal("pre-restore service live", err)
	}
	if _, err := raw.Bind(t.Context(), []Deployment{d}); !errors.Is(err, ErrRecovery) {
		t.Fatal("startup succeeded before review", err)
	}
	extra := int64(100)
	r := RestoreReview{d.Scope, "exercise", "ticket", true, true, false, &extra}
	if err := raw.ClearRestore(t.Context(), d, r); !errors.Is(err, ErrInvalid) {
		t.Fatal("incomplete review accepted", err)
	}
	r.Reconciled = true
	extra = d.Policy.Budget
	if err := raw.ClearRestore(t.Context(), d, r); !errors.Is(err, ErrLimit) {
		t.Fatal("excess liability dismissed", err)
	}
	extra = 100
	if err := raw.ClearRestore(t.Context(), d, r); err != nil {
		t.Fatal(err)
	}
	if err := raw.ClearRestore(t.Context(), d, r); err != nil {
		t.Fatal(err)
	}
	extra = 50
	if err := raw.ClearRestore(t.Context(), d, r); !errors.Is(err, ErrConflict) {
		t.Fatal("different receipt accepted", err)
	}
	if err := raw.QuarantineRestore(t.Context(), d.Scope, "exercise"); !errors.Is(err, ErrConflict) {
		t.Fatal("reused case after clearance", err)
	}
	bound, err := raw.Bind(t.Context(), []Deployment{d})
	if err != nil {
		t.Fatal(err)
	}
	if err := bound.Renew(t.Context(), before); !errors.Is(err, ErrStale) {
		t.Fatal("prior lease", err)
	}
	mustWrite(t, bound, p, func(tx *Tx) error {
		if tx.Workspace.Held != 100 || tx.Workspace.Spent != 100 || !tx.Workspace.Frozen {
			t.Fatal(tx.Workspace)
		}
		if _, err := tx.Safety(SafetyChange{Action: "reopen", Revision: tx.Workspace.Revision, Reason: "operator signoff"}); err != nil {
			return err
		}
		if _, err := tx.CommandMission(id, Control{Action: "resume"}); !errors.Is(err, ErrConflict) {
			t.Fatal("archived work resumed")
		}
		return nil
	})
}

// scripts/recovery takes the backup and runs each stage in a separate
// process. Refuse to touch anything except its named scratch databases.
func TestRecoveryFixture(t *testing.T) {
	phase := os.Getenv("ENSEMBLE_RECOVERY_STEP")
	if phase == "" {
		t.Skip("run make recovery")
	}
	if !strings.Contains(os.Getenv("ENSEMBLE_DATABASE_URL"), "dbname=ensemble_recovery_") || !strings.Contains(os.Getenv("ENSEMBLE_ADMIN_URL"), "dbname=ensemble_recovery_") ||
		os.Getenv("ENSEMBLE_TEST_NAMESPACE") != "recovery-" {
		t.Fatal("must use scripts/recovery")
	}
	s := database(t)
	p := Principal{Scope{"recovery-northstar", "product"}, "alex"}
	q := Principal{Scope{"recovery-juniper", "product"}, "alex"}
	login, session, binding := Digest([]byte("login")), Digest([]byte("session")), Digest([]byte("binding"))
	if phase == "seed" {
		id := makeMission(t, s, p, 1000, true)
		runCommand(t, s, p, id, Control{Action: "scale", Proposed: 100, Text: "Pending operator decision"})
		j := take(t, s, p, 99)
		if j.Task.Mission != id {
			t.Fatal("wrong job")
		}
		makeMission(t, s, q, 1000, false)
		if err := s.BeginLogin(t.Context(), p.Scope, login); err != nil {
			t.Fatal(err)
		}
		publication := publicationFixture(t, s, p)
		mustWrite(t, s, p, func(tx *Tx) error {
			flow, err := tx.CreateWorkflow("owlfred", nativePlan())
			if err != nil {
				return err
			}
			if _, err = tx.CommandWorkflow("owlfred", flow.ID, WorkflowCommand{Action: "claim", Generation: 1, Step: "draft", Lease: ID("lease")}); err != nil {
				return err
			}
			paused, err := tx.CreateWorkflow("owlfred", nativePlan())
			if err != nil {
				return err
			}
			if _, err = tx.CommandWorkflow("owlfred", paused.ID, WorkflowCommand{Action: "pause", Generation: 1}); err != nil {
				return err
			}
			if err := tx.StartSession(session, binding, "admin"); err != nil {
				return err
			}
			private, err := tx.CreateThread(NewThread{Title: "Confidential", Private: true})
			if err != nil {
				return err
			}
			if _, err := tx.GrantReview(private.ID, "jo", "case-01"); err != nil {
				return err
			}
			m, err := tx.Mission(publication)
			if err != nil {
				return err
			}
			m.Mode = Connected
			m.Publish = true
			tx.putMission(&m)
			next := tx.effects(publication)[0]
			next.ID = ID("effect")
			next.Target = "2-pr"
			tx.save("effects", next.ID, next, publication)
			return nil
		})
		claim, err := s.NextEffect(t.Context(), p.Scope)
		if err != nil || claim.Reconcile || claim.Effect.Target != "1.branch" {
			t.Fatal("release fixture", err)
		}
		if n, err := s.PendingHint(t.Context(), p.Scope); n == 0 || err != nil {
			t.Fatal("missing outbox fixture", err)
		}
		t.Log("Seeded two customers, one outstanding expense, one dispatching effect and one queued effect.")
		return
	}
	if phase != "isolated" && phase != "cleared" {
		t.Fatal("unknown phase")
	}
	if err := s.ConsumeLogin(t.Context(), p.Scope, login); !errors.Is(err, ErrDenied) {
		t.Fatal("old challenge survived", err)
	}
	for _, principal := range []Principal{p, q} {
		var pin configPin
		mustWrite(t, s, principal, func(tx *Tx) error {
			pin = tx.pin()
			if !tx.Workspace.Frozen || pin.Pending != (phase == "isolated") || pin.Incarnation == "" {
				t.Fatal("missing recovery fence", tx.Workspace)
			}
			if err := tx.CheckSession(session, binding, false); !errors.Is(err, ErrSignIn) || len(tx.ActiveReviews()) != 0 {
				t.Fatal("old grants live", err)
			}
			for _, m := range tx.Missions() {
				if m.State != "archived" || m.Generation < 2 {
					t.Fatal("unfenced work", m)
				}
				for _, task := range tx.tasks(m.ID) {
					if task.State != "cancelled" {
						t.Fatal("live restored task")
					}
				}
			}
			if principal == p {
				var uncertain, revoked, charges int
				tx.read("SELECT count(*) FROM ensemble.effects WHERE data->>'state'='unknown'", &uncertain)
				tx.read("SELECT count(*) FROM ensemble.decisions WHERE data->>'state'='superseded'", &revoked)
				tx.read("SELECT count(*) FROM ensemble.expenses WHERE data->>'state'='unknown'", &charges)
				if uncertain != 2 || revoked != 1 || charges != 1 || tx.Workspace.Held != 99 {
					t.Fatalf("effects %d decisions %d expenses %d held %d", uncertain, revoked, charges, tx.Workspace.Held)
				}
				work, err := tx.Workflows("owlfred", "")
				if err != nil || len(work.Items) != 2 {
					t.Fatal("missing restored workflows", err, work)
				}
				for _, item := range work.Items {
					flow, err := tx.Workflow("owlfred", item.ID)
					if err != nil || flow.State != "cancelled" || flow.Tasks[0].LeaseHash != "" || flow.Tasks[0].Deadline != nil {
						t.Fatal("unfenced app work", flow, err)
					}
					if _, err := tx.CommandWorkflow("owlfred", flow.ID, WorkflowCommand{Action: "resume", Generation: flow.Generation}); !errors.Is(err, ErrConflict) {
						t.Fatal("restored app plan can resume", err)
					}
				}
				if phase == "cleared" && tx.Workspace.Spent != 150 {
					t.Fatal("restored spend", tx.Workspace)
				}
			} else if tx.Workspace.Spent != 0 || tx.Workspace.Held != 0 {
				t.Fatal("cross-tenant billing")
			}
			return nil
		})
		bound, err := s.Bind(t.Context(), []Deployment{{Scope: principal.Scope, Digest: pin.Digest}})
		if phase == "isolated" {
			if !errors.Is(err, ErrRecovery) {
				t.Fatal("replica started during review", err)
			}
		} else {
			if err != nil {
				t.Fatal(err)
			}
			mustWrite(t, bound, principal, func(tx *Tx) error {
				_, err := tx.Safety(SafetyChange{Action: "reopen", Revision: tx.Workspace.Revision, Reason: "restoration complete"})
				return err
			})
		}
		if n, err := s.PendingHint(t.Context(), principal.Scope); n != 0 || err != nil {
			t.Fatal("old outbox not drained", err)
		}
		if _, err := s.Claim(t.Context(), principal.Scope, quote(1)); !errors.Is(err, ErrIdle) {
			t.Fatal("old worker would run", err)
		}
		if _, err := s.NextEffect(t.Context(), principal.Scope); !errors.Is(err, ErrIdle) {
			t.Fatal("old effect would run", err)
		}
	}
	if phase == "cleared" {
		newID := makeMission(t, s, q, 100, false)
		fresh := take(t, s, q, 1)
		if fresh.Mission.ID != newID {
			t.Fatal("old work restarted")
		}
	}
	t.Log("Verified phase", phase, "with zero reissued claims or publications.")
}
