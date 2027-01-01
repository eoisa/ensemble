package core

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestRetirementAuthority(t *testing.T) {
	s := database(t)
	d := deployment()
	first := install(t, s, d, false)
	p := Principal{d.Scope, "admin"}
	mustWrite(t, first, p, func(tx *Tx) error {
		if _, err := tx.Safety(SafetyChange{Action: "freeze", Reason: "review"}); err != nil {
			return err
		}
		_, err := tx.ChangeRetirement(RetirementChange{Scope: p.Scope, Action: "request", Revision: tx.Workspace.Revision, Case: "case-41", Authorize: true})
		return err
	})
	check := func(store *Store, want string, after time.Duration) {
		t.Helper()
		err := store.View(t.Context(), p, func(tx *Tx) error {
			tx.Now = tx.Now.Add(after)
			r, e := tx.Retirement()
			if r.State != want {
				t.Fatal(r, e)
			}
			return e
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	check(first, "pending", 0)
	check(first, "expired", time.Hour)
	check(first, "invalidated", -time.Minute)
	// A different administrator suspends the person who requested removal.
	// Restoring access must leave the older approval invalid.
	mustWrite(t, first, p, func(tx *Tx) error {
		m, _ := tx.member("other")
		m.Role = "admin"
		tx.save("members", m.ID, m)
		return tx.failure
	})
	other := Principal{d.Scope, "other"}
	for _, action := range []string{"suspend", "restore"} {
		mustWrite(t, first, other, func(tx *Tx) error {
			var m Member
			tx.get("members", p.User, &m)
			_, err := tx.ChangeAccess(p.User, SafetyChange{Action: action, Revision: m.Revision, Reason: "changed staff"})
			return err
		})
		err := first.View(t.Context(), other, func(tx *Tx) error {
			r, e := tx.Retirement()
			if r.State != "invalidated" {
				t.Fatal(r)
			}
			return e
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(t, first, p, func(tx *Tx) error {
		_, err := tx.ChangeRetirement(RetirementChange{Scope: p.Scope, Action: "request", Revision: tx.Workspace.Revision, Case: "case-42", Authorize: true})
		return err
	})
	check(first, "pending", 0)
	second := install(t, s, copyDeployment(d), true)
	check(second, "invalidated", 0)
}

func TestRetirementFixture(t *testing.T) {
	if os.Getenv("ENSEMBLE_RETIREMENT_STEP") != "seed" {
		t.Skip("run make retirement")
	}
	for _, key := range []string{"ENSEMBLE_DATABASE_URL", "ENSEMBLE_ADMIN_URL"} {
		if !strings.Contains(os.Getenv(key), "dbname=ensemble_retirement_") || os.Getenv("ENSEMBLE_TEST_NAMESPACE") != "retirement-" {
			t.Fatal("requires scripts/retirement")
		}
	}
	ctx := t.Context()
	s := database(t)
	a := Principal{Scope{"retirement-northstar", "product"}, "alex"}
	b := Principal{Scope{"retirement-juniper", "product"}, "alex"}
	sibling := Principal{Scope{a.Tenant, "finance"}, "alex"}
	d := deployment()
	d.Scope = sibling.Scope
	d.Policy.ID = sibling.Space
	d.Members = []Member{{ID: sibling.User, Role: "admin", Name: "Alex"}}
	d.Principals = map[string]string{sibling.User: Digest([]byte("sibling-admin"))}
	d.Digest = fingerprint(d)
	install(t, s, d, false)
	for _, p := range []Principal{a, b, sibling} {
		p := p
		if err := s.BeginLogin(ctx, p.Scope, Digest([]byte("login-"+p.Space))); err != nil {
			t.Fatal(err)
		}
		makeMission(t, s, p, 2000, true)
		j := take(t, s, p, 100)
		complete(t, s, j, Action{Kind: "fork", Team: []Assignment{{"a", "analyst", "Inspect funnel"}, {"b", "analyst", "Inspect releases"}}}, 60)
		next := take(t, s, p, 100)
		if p == a {
			// Give the deletion rehearsal all sample foreign keys. These are
			// synthetic rows on a local mission, with no external model.
			mustWrite(t, s, Principal{p.Scope, "sam"}, func(tx *Tx) error {
				th, err := tx.CreateThread(NewThread{Title: "Public evidence"})
				if err != nil {
					return err
				}
				const body = "Evidence for the retirement rehearsal"
				post, err := tx.Post(th.ID, NewPost{Intent: "finding", Text: body, AllowAgents: true})
				if err != nil {
					return err
				}
				tx.exec(`INSERT INTO ensemble.model_requests(tenant,space,id,approved_at,data) VALUES($1,$2,$3,$4,$5)`,
					p.Tenant, p.Space, j.Task.Attempt, tx.Now, ModelRequest{Bytes: 100, Digest: Digest([]byte(body)), Forum: []PostRange{{ID: post.ID, Total: len(body), Bytes: len(body)}}})
				return tx.failure
			})
			mustWrite(t, s, p, func(tx *Tx) error {
				tx.saveForumPosition(j.Task.Attempt)
				got, err := tx.ReviewForumSample(ForumSampleAction{Action: "draw"})
				if err == nil && got.State != "assigned" {
					t.Fatal("missing forum sample", got)
				}
				return err
			})
		}
		publicationFixture(t, s, p)
		mustWrite(t, s, p, func(tx *Tx) error {
			plan := nativePlan()
			plan.Goal = "retirement-fixture-private-sample"
			flow, err := tx.CreateWorkflow("owlfred", plan)
			if err != nil {
				return err
			}
			_, err = tx.CommandWorkflow("owlfred", flow.ID, WorkflowCommand{Action: "claim", Generation: 1, Step: "draft", Lease: ID("lease")})
			if err != nil {
				return err
			}
			if err := tx.StartSession(Digest([]byte("sess")), Digest([]byte("binding")), "admin"); err != nil {
				return err
			}
			th, err := tx.CreateThread(NewThread{Title: "Private renewal review", Private: true})
			if err != nil {
				return err
			}
			post, err := tx.Post(th.ID, NewPost{Text: "retirement-fixture-private-sample", Intent: "finding"})
			if err != nil {
				return err
			}
			if p != a {
				return nil
			}
			if _, err = tx.Report(post.ID, "accuracy"); err != nil {
				return err
			}
			cases := tx.Incidents()
			if len(cases) != 1 {
				t.Fatal("expected one open case")
			}
			if _, err = tx.GrantReview(th.ID, "jo", cases[0].ID); err != nil {
				return err
			}
			if _, err = tx.Resolve(cases[0].ID, "Verified in offline test"); err != nil {
				return err
			}
			// Include a resolved private case that once blocked work. Both
			// the original and the cleared projection belong to the customer.
			held := Incident{ID: ID("incident"), Source: post.ID, Actor: p.User, State: "open", Created: tx.Now, Reason: "Private prior hold", Missions: []string{j.Mission.ID}}
			tx.save("incidents", held.ID, held)
			if !tx.openIncident(j.Mission.ID) {
				t.Fatal("missing hold", tx.failure)
			}
			if _, err = tx.Resolve(held.ID, "Documented before retirement"); err != nil {
				return err
			}
			if tx.openIncident(j.Mission.ID) {
				t.Fatal("hold is still active")
			}
			if _, err = tx.Safety(SafetyChange{Action: "freeze", Reason: "synthetic customer request"}); err != nil {
				return err
			}
			change := RetirementChange{Scope: p.Scope, Action: "request", Case: "retirement-example", Revision: tx.Workspace.Revision, Authorize: true}
			_, err = tx.Command("request-removal", "fixture", change, func() (Receipt, error) { return tx.ChangeRetirement(change) })
			return err
		})
		if p == a {
			err := s.Complete(ctx, next, Outcome{Charge: 20, Action: Action{Kind: "report", Text: "late"}})
			if err != nil && !errors.Is(err, ErrStale) {
				t.Fatal(err)
			}
		}
	}
	admin := os.Getenv("ENSEMBLE_ADMIN_URL")
	if _, err := InspectRetirement(ctx, admin, a.Scope); !errors.Is(err, errRetirementOffline) {
		t.Fatal("ignored online service", err)
	}
	s.Pool.Close()
	// Binding fixtures use inert identities. No cluster roles or model keys
	// are created, and no integration process is started.
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		for _, q := range []string{
			"SELECT set_config('ensemble.tenant',$1,true),set_config('ensemble.space',$2,true)",
			`INSERT INTO ensemble.provider_accounts SELECT $1,$2,repeat('a',64)`,
			`INSERT INTO ensemble.provider_keys SELECT $1,$2,repeat('a',64),repeat('b',64)`,
			`INSERT INTO ensemble.pool_logins(principal,principal_oid,database_oid,tenant,space,version,digest,incarnation,approval)
      SELECT 'ensemble_pool_fixture',0,(SELECT oid FROM pg_database WHERE datname=current_database()),tenant,space,config_version,config_digest,incarnation,'exercise'
      FROM ensemble.workspaces WHERE tenant=$1 AND space=$2`,
		} {
			if _, err := tx.Exec(ctx, q, a.Tenant, a.Space); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
