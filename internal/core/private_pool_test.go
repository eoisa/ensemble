package core

import (
	"os"
	"slices"
	"testing"
)

func splitForumPools(t *testing.T) (Deployment, *Store, *Store, *Store) {
	t.Helper()
	setup, conn := poolFixture(t)
	ctx := t.Context()
	apiName, apiURL := fixtureRole(t, conn)
	tasksName, tasksURL := fixtureRole(t, conn)
	publisherName, publisherURL := fixtureRole(t, conn)
	d := deployment()
	d.ProcessLogins = &ProcessLogins{API: apiName, Tasks: tasksName, Publisher: publisherName}
	d = copyDeployment(d)
	if err := setup.Configure(ctx, d, false); err != nil {
		t.Fatal(err)
	}
	bind := func(login, url string) *Store {
		t.Helper()
		if _, err := PoolAccess(ctx, os.Getenv("ENSEMBLE_ADMIN_URL"), "allow", login, "CASE-PRIVATE", &d); err != nil {
			t.Fatal(err)
		}
		s, err := Open(ctx, url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Pool.Close)
		bound, err := s.Bind(ctx, []Deployment{d})
		if err != nil {
			t.Fatal(err)
		}
		return bound
	}
	api := bind(apiName, apiURL)
	tasks := bind(tasksName, tasksURL)
	publisher := bind(publisherName, publisherURL)
	return d, api, tasks, publisher
}

// A restricted source can authorize a reviewed public summary and later
// block publication. The release process must see the stop without reading
// the private source, the moderator's identity or the audit note.
func TestLoginPrivateDiscussion(t *testing.T) {
	ctx := t.Context()
	d, api, tasks, publisher := splitForumPools(t)
	actor := func(name string) Principal { return Principal{d.Scope, name} }
	f := seedReleaseActors(t, releaseCase{store: api, proposer: actor("member"), admin: actor("admin"), reviewer: actor("security"), visitor: actor("other")}, "openai", "")
	r := f.release
	mustWrite(t, api, f.admin, func(tx *Tx) error {
		_, err := tx.GrantReview(r.Thread, f.reviewer.User, "CASE-REVIEW")
		return err
	})
	if err := f.respond(t, f.admin, true); err != nil {
		t.Fatal(err)
	}
	var summary Post
	mustWrite(t, api, f.proposer, func(tx *Tx) error {
		if !tx.get("releases", r.ID, &r) || !tx.get("posts", r.Output, &summary) {
			return ErrMissing
		}
		// A private objection and its edge must stay hidden even after a
		// separate answer has been approved for general use.
		_, err := tx.Post(r.Thread, NewPost{Text: "Private follow-up", Intent: "challenge", References: []string{r.Source}})
		return err
	})
	id := makeMission(t, api, f.visitor, 2500, true)
	job := take(t, tasks, f.visitor, 0)
	if len(job.Posts) != 1 || !slices.Contains(job.Mission.Context, summary.ID) {
		t.Fatal("missing reviewed version", len(job.Posts))
	}
	// Pin one synthetic model receipt for the public copy before it
	// is withdrawn. Its review assignment belongs only to the API.
	mustWrite(t, api, f.admin, func(tx *Tx) error {
		size := len(summary.Text)
		tx.exec(`INSERT INTO ensemble.model_requests(tenant,space,id,approved_at,data) VALUES($1,$2,$3,$4,$5)`,
			d.Tenant, d.Space, job.Task.Attempt, tx.Now, ModelRequest{Bytes: size + 100, Digest: Digest([]byte(summary.Text)), Forum: []PostRange{{ID: summary.ID, Total: size, Bytes: size}}})
		return tx.failure
	})
	assigned := sampleDo(t, api, f.admin, ForumSampleAction{Action: "draw"}, "assigned")
	// The worker still needs to be able to alert a person directly.
	if err := tasks.system(ctx, d.Scope, func(tx *Tx) error {
		var th Thread
		if !tx.get("threads", r.Target, &th) {
			return ErrMissing
		}
		for range 2 {
			if _, err := tx.alert(summary, th, "accuracy", job.Task.Attempt); err != nil {
				return err
			}
		}
		return tx.failure
	}); err != nil {
		t.Fatal(err)
	}
	var ticket string
	mustWrite(t, api, f.admin, func(tx *Tx) error {
		var count int
		if !tx.read(`SELECT count(*) FROM ensemble.incidents WHERE reported_source=$1 AND state='open'`, &count, summary.ID) || count != 1 {
			t.Fatal("warning not recorded exactly once", count, tx.failure)
		}
		tx.saveForumPosition(job.Task.Attempt)
		result, err := tx.Hold(r.Source, "Private concern about input records")
		ticket = result.ID
		return err
	})

	check := func(want bool) {
		t.Helper()
		for _, s := range []*Store{api, tasks, publisher} {
			service := s != api
			expectSQLDenied(t, s.system(ctx, d.Scope, func(tx *Tx) error {
				tx.exec("SET LOCAL ROLE ensemble_runtime")
				return tx.failure
			}))
			if err := s.system(ctx, d.Scope, func(tx *Tx) error {
				// A caller-controlled request variable cannot grant API visibility.
				tx.exec("SET LOCAL ensemble.process_role = 'api'")
				for _, q := range []string{
					"SELECT count(*) FROM ensemble.threads WHERE data->>'private'='true'",
					"SELECT count(*) FROM ensemble.posts WHERE data->>'text' LIKE '%private-canary%'",
					"SELECT count(*) FROM ensemble.reviews",
					"SELECT count(*) FROM ensemble.forum_samples",
					"SELECT count(*) FROM ensemble.forum_positions",
					"SELECT count(*) FROM ensemble.releases",
					"SELECT count(*) FROM ensemble.post_links WHERE kind='release'",
					"SELECT count(*) FROM ensemble.post_links WHERE kind='citation'",
					"SELECT count(*) FROM ensemble.objections",
					"SELECT count(*) FROM ensemble.incidents",
					"SELECT count(*) FROM ensemble.events WHERE data ? 'private'",
				} {
					var n int
					if !tx.read(q, &n) || (n == 0) != service {
						t.Fatalf("%s, incorrect visibility %s, %d %v", s.ProcessRole(), q, n, tx.failure)
					}
				}
				markers := []string{assigned.ID, r.Thread, r.ID, r.Source, r.Digest, "private-canary", "Private pilot name", "Private follow-up", "CASE-REVIEW", "Private concern about input records"}
				if !want {
					markers = append(markers, "Inspected the underlying records")
				}
				checkPrivateMarkers(t, tx, !service, markers)
				var now Post
				if !tx.get("posts", summary.ID, &now) || !now.Held {
					t.Fatal("missing publication withdrawal", s.ProcessRole(), tx.failure)
				}
				if tx.openIncident(id) != want || tx.openIncident("unrelated") {
					t.Fatal("wrong mission stop", s.ProcessRole(), tx.failure)
				}
				return tx.failure
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	check(true)
	// Even the API cannot change the safety list without changing the
	// backing report, and a worker cannot clear a stop by direct write.
	for _, s := range []*Store{api, tasks, publisher} {
		err := s.system(ctx, d.Scope, func(tx *Tx) error {
			tx.exec(`UPDATE ensemble.incident_blocks SET affected='[]' WHERE ticket=$1`, ticket)
			return tx.failure
		})
		expectSQLDenied(t, err)
	}
	for _, s := range []*Store{tasks, publisher} {
		expectSQLDenied(t, s.system(ctx, d.Scope, func(tx *Tx) error {
			tx.saveForumPosition(job.Task.Attempt)
			return tx.failure
		}))
		expectSQLDenied(t, s.system(ctx, d.Scope, func(tx *Tx) error {
			tx.exec(`INSERT INTO ensemble.forum_samples(tenant,space,id,reviewer,source,attempt,drawn_at)
 VALUES($1,$2,'test','invented',$3,$4,$5)`, d.Tenant, d.Space, summary.ID, job.Task.Attempt, tx.Now)
			return tx.failure
		}))
		err := s.system(ctx, d.Scope, func(tx *Tx) error {
			tx.exec(`INSERT INTO ensemble.threads(tenant,space,id,data) VALUES($1,$2,'test', '{"id":"test","private":true}')`, d.Tenant, d.Space)
			return tx.failure
		})
		expectSQLDenied(t, err)
		err = s.system(ctx, d.Scope, func(tx *Tx) error {
			tx.exec(`INSERT INTO ensemble.posts(tenant,space,id,data) VALUES($1,$2,'test',jsonb_build_object('id','test','text','test','thread',$3::text,'created',now()))`, d.Tenant, d.Space, r.Thread)
			return tx.failure
		})
		expectSQLDenied(t, err)
	}
	check(true)
	mustWrite(t, api, f.admin, func(tx *Tx) error {
		_, err := tx.Resolve(ticket, "Inspected the underlying records")
		return err
	})
	check(false)
	t.Log("Direct role reads hid restricted posts and incident bodies. A public release, one warning, and a private stop followed by resolution all propagated.")
}

// Scan the actual readable columns in this disposable workspace, including
// columns available only by individual grant. Never print row contents.
// This catches a copy in an unexpected relation, even a future view or cache.
func checkPrivateMarkers(t *testing.T, tx *Tx, allowed bool, markers []string) {
	t.Helper()
	fields, err := tx.db.Query(tx.ctx, `SELECT quote_ident(c.relname),string_agg(quote_ident(a.attname),',' ORDER BY a.attnum)
 FROM pg_catalog.pg_class c JOIN pg_catalog.pg_attribute a ON c.oid=a.attrelid
 WHERE c.relnamespace='ensemble'::regnamespace AND c.relkind IN ('r','p','v','m')
   AND a.attnum>0 AND NOT a.attisdropped AND pg_catalog.has_column_privilege(c.oid,a.attnum,'SELECT')
 GROUP BY c.relname ORDER BY c.relname`)
	if err != nil {
		t.Fatal(err)
	}
	type relation struct{ table, columns string }
	var tables []relation
	for fields.Next() {
		var r relation
		if err := fields.Scan(&r.table, &r.columns); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, r)
	}
	if err = fields.Err(); err != nil || len(tables) < 40 {
		t.Fatal("incomplete column inventory", len(tables), err)
	}
	found := make(map[int64]bool)
	for _, r := range tables {
		// Both identifiers and column lists are quoted by PostgreSQL above.
		q := `WITH readable AS MATERIALIZED (SELECT to_jsonb(ROW(` + r.columns + `))::text AS body FROM ensemble.` + r.table + `)
 SELECT k FROM unnest($1::text[]) WITH ORDINALITY AS m(needle,k)
 WHERE EXISTS (SELECT FROM readable WHERE strpos(body,needle)>0)`
		for _, at := range list[int64](tx, q, markers) {
			if !allowed {
				t.Fatalf("marker %d escaped through %s for %s", at, r.table, tx.process)
			}
			found[at] = true
		}
		if tx.failure != nil {
			t.Fatal("marker query", r.table, tx.failure)
		}
	}
	if allowed && len(found) != len(markers) {
		t.Fatal("positive control missing", found)
	}
	t.Logf("Inspected %d readable relations for %s, %d of %d restricted markers visible", len(tables), tx.process, len(found), len(markers))
}
