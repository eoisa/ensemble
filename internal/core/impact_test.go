package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/fixture"
)

func impactAlert(t *testing.T, s *Store, p Principal, source string) string {
	t.Helper()
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		if _, err := tx.Report(source, "accuracy"); err != nil {
			return err
		}
		for _, item := range tx.Incidents() {
			if item.Source == source && item.Category == "accuracy" {
				id = item.ID
				return nil
			}
		}
		return ErrMissing
	})
	return id
}

func TestImpactScope(t *testing.T) {
	f := seedRelease(t, "local")
	s, r := f.store, f.release
	if err := f.respond(t, f.admin, true); err != nil {
		t.Fatal(err)
	}
	var child string
	mustWrite(t, s, f.admin, func(tx *Tx) error {
		if !tx.get("releases", r.ID, &r) || r.Output == "" {
			return ErrMissing
		}
		ref, err := tx.Post(r.Target, NewPost{Intent: "challenge", Text: "correction-canary", References: []string{r.Output, r.Output}, AllowAgents: true})
		child = ref.ID
		if err != nil {
			return err
		}
		// Trace an eligible exchange including the human-only answer.
		_, err = tx.AnswerChallenge(child, Disposition{Claim: r.Output, Outcome: "withdrawn", Reason: "Reviewed the aggregate"})
		return err
	})
	hidden := impactAlert(t, s, f.admin, r.Source)
	public := impactAlert(t, s, f.admin, r.Output)
	mission := makeMission(t, s, f.admin, 200, true)
	lead := take(t, s, f.admin, 6)
	complete(t, s, lead, Action{Kind: "post", Text: "downstream-canary"}, 2)
	runCommand(t, s, f.admin, mission, Control{Action: "budget", Proposed: 500, Text: "decision-canary"})
	good := offerPatch(t, s, f.admin, fixture.Patch(), true)
	complete(t, s, take(t, s, f.admin, 10), Action{Kind: "deliver", Text: "private-outcome-canary", Artifact: good}, 3)
	dispatch, err := s.NextEffect(t.Context(), f.admin.Scope)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.AuthorizeRelease(t.Context(), dispatch); err != nil {
		t.Fatal(err)
	}
	if err = s.Confirm(t.Context(), dispatch, Result{Reference: "local://private-receipt", Head: dispatch.Candidate.Hash}); err != nil {
		t.Fatal(err)
	}
	next, err := s.NextEffect(t.Context(), f.admin.Scope)
	if err != nil {
		t.Fatal(err)
	}
	other := makeMission(t, s, f.admin, 30, false)
	off := take(t, s, f.admin, 5)
	if off.Mission.ID != other {
		t.Fatal(off.Mission.ID)
	}
	checkClean := func(v any) {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"canary", "Private pilot", "invite destination", r.Source, r.Target, r.ID, r.Output, r.Thread, r.Digest, child, "local://", strconv.Quote(f.admin.User), strconv.Quote(f.proposer.User), good, other, off.Task.Attempt, "Test execution", "Trusted check", "Repair invitations"} {
			if strings.Contains(string(raw), bad) {
				t.Fatalf("metadata exposed %q: %s", bad, raw)
			}
		}
	}
	denied := func(tx *Tx) error {
		if _, err := tx.InspectImpact(hidden, ""); !errors.Is(err, ErrMissing) {
			t.Fatalf("unapproved graph %v", err)
		}
		if _, err := tx.ImpactDeliveries(hidden, mission, 1, ""); !errors.Is(err, ErrMissing) {
			t.Fatalf("unapproved delivery %v", err)
		}
		return nil
	}
	for _, p := range []Principal{f.reviewer, f.proposer, f.visitor, seed(t, s)} {
		mustWrite(t, s, p, denied)
	}
	check := func(id string, withdrawn bool) func(*Tx) error {
		return func(tx *Tx) error {
			graph, err := tx.InspectImpact(id, "")
			if err != nil {
				return err
			}
			checkClean(graph)
			private := id == hidden
			if graph.Missions != 1 || graph.Revisions != 1 || len(graph.Items) != 1 || graph.Next != "" || graph.Citations != 2 || graph.Contexts != 1 || graph.Held != withdrawn ||
				private && (graph.Posts != 5 || graph.Releases != 1) || !private && (graph.Posts != 4 || graph.Releases != 0) {
				t.Fatalf("wrong dependencies %+v", graph)
			}
			m := graph.Items[0]
			if m.Mission != mission || m.Revision != 1 || m.Causes != 3 || m.Current != 1 || m.Withheld != withdrawn || len(m.Effects) != 4 || m.Effects[0].State != "confirmed" ||
				m.Effects[2].State != "pending" || m.Effects[3].State != "pending" || len(m.Decisions) != 1 || m.Decisions[0].Kind != "budget" || m.Decisions[0].Count != 1 {
				t.Fatalf("wrong revision %+v", m)
			}
			if withdrawn && (m.State != "paused" || m.Effects[1].State != "unknown" || m.Decisions[0].State != "superseded") ||
				!withdrawn && (m.State != "publishing" || m.Effects[1].State != "dispatching" || m.Decisions[0].State != "pending") {
				t.Fatalf("wrong publication state %+v", m)
			}
			rows, err := tx.ImpactDeliveries(id, mission, 1, "")
			if err != nil {
				return err
			}
			checkClean(rows)
			if rows.Total != 5 || len(rows.Items) != 5 || rows.Context != 1 || rows.Gates != 0 ||
				private && (rows.Direct != 0 || rows.Descendant != 4) || !private && (rows.Direct != 4 || rows.Descendant != 0) ||
				rows.Outputs != 2 || rows.Patches != 1 || rows.Passed != 1 || rows.Failed != 0 || rows.Charged != 5 || rows.Reserved != 0 {
				t.Fatalf("wrong exposure report %+v", rows)
			}
			var verified, edited int
			for _, row := range rows.Items {
				if row.Role == "verifier" && row.Link == "context" && slices.Equal(row.Outputs, []string{"verdict"}) {
					verified++
				}
				if row.Role == "builder" && row.Link != "context" && slices.Equal(row.Outputs, []string{"patch"}) {
					edited++
				}
			}
			if verified != 1 || edited != 1 {
				t.Fatal("unattributed evidence", rows)
			}
			for _, m := range []string{other, ID("mission")} {
				if _, err := tx.ImpactDeliveries(id, m, 1, ""); !errors.Is(err, ErrMissing) {
					t.Fatal("unrelated exposure", err)
				}
			}
			if _, err := tx.ImpactDeliveries(id, mission, 2, ""); !errors.Is(err, ErrMissing) {
				t.Fatal("wrong revision", err)
			}
			return nil
		}
	}
	mustWrite(t, s, f.reviewer, check(public, false))
	mustWrite(t, s, f.admin, check(hidden, false))
	var grant string
	mustWrite(t, s, f.admin, func(tx *Tx) error {
		g, err := tx.GrantReview(r.Thread, f.reviewer.User, hidden)
		grant = g.ID
		return err
	})
	mustWrite(t, s, f.reviewer, check(hidden, false))
	mustWrite(t, s, f.reviewer, func(tx *Tx) error { tx.Now = tx.Now.Add(time.Hour); return denied(tx) })
	mustWrite(t, s, f.admin, func(tx *Tx) error {
		if _, err := tx.RevokeReview(grant, "case complete"); err != nil {
			return err
		}
		_, err := tx.Hold(r.Source, "Source withdrawn")
		return err
	})
	mustWrite(t, s, f.reviewer, denied)
	mustWrite(t, s, f.admin, check(hidden, true))
	mustWrite(t, s, f.reviewer, check(public, true))
	if err := s.AuthorizeRelease(t.Context(), next); err == nil {
		t.Fatal("held request authorized")
	}
	if err := s.Renew(t.Context(), off); err != nil {
		t.Fatal("unrelated work paused", err)
	}
	mustWrite(t, s, f.admin, func(tx *Tx) error {
		var graphs, ledgers, priv int
		for _, e := range tx.Events("", 0, 500) {
			if e.Kind == "incident.traced" && e.Private {
				graphs++
			}
			if e.Kind == "incident.deliveries" && e.Private {
				ledgers++
			}
			if e.Kind == "private.inspected" && e.Subject == r.Thread && strings.Contains(e.Detail, hidden) && e.Actor == f.reviewer.User {
				priv++
			}
		}
		if graphs != 5 || ledgers != 5 || priv < 2 {
			t.Fatal("missing case audit", graphs, ledgers, priv)
		}
		return nil
	})
}

func TestImpactHistoryAndPages(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	var source string
	mustWrite(t, s, p, func(tx *Tx) error {
		topic, err := tx.CreateThread(NewThread{Title: "Questions"})
		if err != nil {
			return err
		}
		item, err := tx.Post(topic.ID, NewPost{Intent: "finding", Text: "unreliable", AllowAgents: true})
		source = item.ID
		return err
	})
	id := impactAlert(t, s, p, source)
	const count = ImpactPageSize + 3
	ids := map[string]bool{}
	for i := range count {
		owner := p
		owner.User = []string{"alex", "sam", "bot"}[i%3]
		m := makeMission(t, s, owner, 500, true)
		ids[m] = true
		if i == 0 {
			for range DeliveryPageSize + 3 {
				complete(t, s, take(t, s, p, 2), Action{Kind: "note", Text: "untrusted"}, 1)
			}
		}
		runCommand(t, s, owner, m, Control{Action: "steer", Text: fmt.Sprintf("Revision %d", i)})
		j := take(t, s, p, 10)
		if j.Mission.ID != m || j.Mission.Revision != 2 {
			t.Fatal("wrong job", j.Mission)
		}
		runCommand(t, s, owner, m, Control{Action: "stop"})
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		for _, invalid := range []string{"bad", "mission/0", "mission/-1", "mission/01", "mission/1/1", "mission/2147483648"} {
			if _, err := tx.InspectImpact(id, invalid); !errors.Is(err, ErrInvalid) {
				t.Fatal("bad cursor", invalid, err)
			}
		}
		if _, err := tx.Hold(source, "invalid input"); err != nil {
			return err
		}
		seen := map[string]bool{}
		for cursor := ""; ; {
			g, err := tx.InspectImpact(id, cursor)
			if err != nil {
				return err
			}
			if len(g.Items) > ImpactPageSize || g.Missions != count || g.Revisions != count+1 || !g.Held {
				t.Fatal(g)
			}
			for _, m := range g.Items {
				key := fmt.Sprintf("%s/%d", m.Mission, m.Revision)
				if !ids[m.Mission] || !m.Withheld || seen[key] || m.Current != 2 {
					t.Fatal("history", m)
				}
				seen[key] = true
				if m.Revision == 1 {
					rowset := map[string]bool{}
					for next := ""; ; {
						rows, err := tx.ImpactDeliveries(id, m.Mission, 1, next)
						if err != nil {
							return err
						}
						if rows.Total != DeliveryPageSize+3 || rows.Direct != rows.Total || rows.Charged != int64(rows.Total) || len(rows.Items) > DeliveryPageSize {
							t.Fatal(rows)
						}
						for _, d := range rows.Items {
							if rowset[d.Attempt] {
								t.Fatal("duplicate attempt", d)
							}
							rowset[d.Attempt] = true
						}
						if rows.Next == "" {
							break
						}
						next = rows.Next
					}
					if len(rowset) != DeliveryPageSize+3 {
						t.Fatal("missing attempt")
					}
				}
			}
			if g.Next == "" {
				break
			}
			cursor = g.Next
		}
		if len(seen) != count+1 {
			t.Fatal("missing revision", len(seen))
		}
		return nil
	})
}

// After the admission/freeze measurements, reuse only the original synthetic
// worker IDs and expenses. Build a historical forum index for those IDs.
// No worker is dispatched and the generated records are not activity evidence.
func impactDrill(t *testing.T, s *Store, p Principal, mission string) {
	t.Helper()
	var source string
	const leaf = "drill_post_512"
	mustWrite(t, s, p, func(tx *Tx) error {
		th, err := tx.CreateThread(NewThread{Title: "Synthetic case"})
		if err != nil {
			return err
		}
		post, err := tx.Post(th.ID, NewPost{Text: "Synthetic input", Intent: "finding", AllowAgents: true})
		if err != nil {
			return err
		}
		source = post.ID
		// 32 branches of 16 linked posts. Many consumers reach the source
		// through both a citation and an inherited context.
		tx.exec(`INSERT INTO ensemble.posts(tenant,space,id,data)
    SELECT $1,$2,'drill_post_'||i,$3::jsonb||jsonb_build_object(
      'id','drill_post_'||i,'references',jsonb_build_array(CASE WHEN i<=32 THEN $4::text ELSE 'drill_post_'||(i-32) END))
    FROM generate_series(1,512) i`, p.Tenant, p.Space, Post{Thread: th.ID, Text: "Synthetic link", Intent: "result", Created: tx.Now, AllowAgents: true}, source)
		// 24,500 direct source inclusions, 7,000 follow-up only, 3,500 context only.
		tx.exec(`INSERT INTO ensemble.exposures(tenant,space,id,data)
    SELECT $1,$2,'attempt_worker'||i,$3::jsonb||jsonb_build_object(
      'task','worker'||i,'id','attempt_worker'||i,'attempt','attempt_worker'||i,
      'direct',CASE WHEN i%10<7 THEN jsonb_build_array($4::text,$5::text)
       WHEN i%10<9 THEN jsonb_build_array($5::text) ELSE '[]'::jsonb END)
    FROM generate_series(1,35000) i`, p.Tenant, p.Space, Exposure{Mission: mission, Provider: "local/drill", At: tx.Now, Revision: 1, Sources: []string{source, leaf}}, source, leaf)
		// Fill all three receipt tables. No models run and no provider
		// attests to these fabricated request records.
		tx.exec(`INSERT INTO ensemble.model_starts(tenant,space,attempt,started_at)
    SELECT $1,$2,'attempt_worker'||i,now() FROM generate_series(1,35000) i`, p.Tenant, p.Space)
		tx.exec(`INSERT INTO ensemble.model_requests(tenant,space,id,approved_at,data)
    SELECT $1,$2,'attempt_worker'||i,now(),jsonb_build_object('bytes',100,'digest',repeat('0',64),
    'forum', CASE WHEN i%10<7 THEN jsonb_build_array(jsonb_build_object('id',$3::text))
        WHEN i%10<9 THEN jsonb_build_array(jsonb_build_object('id',$4::text)) ELSE '[]'::jsonb END)
    FROM generate_series(1,35000) i`, p.Tenant, p.Space, source, leaf)
		tx.exec(`INSERT INTO ensemble.artifacts(tenant,space,id,mission,data)
    SELECT $1,$2,'record_'||i,$3,$4::jsonb||jsonb_build_object(
      'task','worker'||i,'id','record_'||i,'author','attempt_worker'||i)
    FROM generate_series(4,35000,4) i`, p.Tenant, p.Space, mission, Artifact{Mission: mission, Revision: 1, Kind: "finding", Body: "Synthetic evidence", Created: tx.Now})
		return tx.failure
	})
	id := impactAlert(t, s, p, source)
	start := time.Now()
	mustWrite(t, s, p, func(tx *Tx) error {
		tx.exec("SET LOCAL plan_cache_mode=force_generic_plan")
		g, err := tx.InspectImpact(id, "")
		if err != nil {
			return err
		}
		var reads int64
		tx.read(`SELECT sum(coalesce(idx_tup_fetch,0)+seq_tup_read)::bigint FROM pg_stat_xact_user_tables WHERE schemaname='ensemble' AND relname='post_links'`, &reads)
		if reads > 513*8 {
			t.Fatal("unbounded traversal of 512 links", reads)
		}
		t.Logf("Generic plan across 512 links · %d row fetches", reads)
		if g.Posts != 513 || g.Citations != 512 || g.Missions != 1 || g.Revisions != 1 || g.Items[0].Causes != 2 {
			t.Fatal(g)
		}
		return nil
	})
	graphTime := time.Since(start)
	start = time.Now()
	var size int
	mustWrite(t, s, p, func(tx *Tx) error {
		tx.exec("SET LOCAL plan_cache_mode=force_generic_plan")
		rows, err := tx.ImpactDeliveries(id, mission, 1, "")
		if err != nil {
			return err
		}
		raw, err := json.Marshal(rows)
		size = len(raw)
		if err != nil || size > 24000 || rows.Total != 35000 || rows.Direct != 24500 || rows.Descendant != 7000 || rows.Context != 3500 || rows.Outputs != 8750 || rows.Next == "" || len(rows.Items) != DeliveryPageSize {
			t.Fatal("unbounded or incorrect trace", err, size, rows.Total, rows.Outputs)
		}
		if rows.Gates != 35000 || rows.Requests != 35000 || rows.SourceRequests != 24500 || rows.LinkedRequests != 7000 || rows.Usage != 0 {
			t.Fatal("request attribution", rows.Gates, rows.Requests, rows.SourceRequests, rows.LinkedRequests, rows.Usage)
		}
		var reads int
		tx.read(`SELECT sum(coalesce(idx_tup_fetch,0)+seq_tup_read)::bigint FROM pg_stat_xact_user_tables
    WHERE schemaname='ensemble' AND relname IN ('model_requests','model_starts','expenses','exposures','artifacts','tasks')`, &reads)
		if reads > 35000*9 {
			t.Fatal("unbounded receipt reads", reads)
		}
		t.Logf("Generic plan across 35,000 synthetic dispatches · %d row fetches", reads)
		return nil
	})
	ledgerTime := time.Since(start)
	start = time.Now()
	mustWrite(t, s, p, func(tx *Tx) error {
		_, err := tx.Hold(source, "Synthetic impact drill")
		return err
	})
	holdTime := time.Since(start)
	mustWrite(t, s, p, func(tx *Tx) error {
		var n int
		tx.read("SELECT count(*) FROM ensemble.posts WHERE data->>'held'='true'", &n)
		m, err := tx.Mission(mission)
		if n != 513 || m.Withheld != 1 {
			t.Fatal("incomplete closure", n, m.Withheld)
		}
		return err
	})
	t.Logf("Synthetic forum graph · 513 posts, 35,000 historical inputs, 8,750 records. Summary %v, ledger %v (%d bytes), hold %v", graphTime, ledgerTime, size, holdTime)
}

func TestImpactImmutableHistory(t *testing.T) {
	f := seedRelease(t, "local")
	if err := f.respond(t, f.admin, true); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ query, key string }{
		{`UPDATE ensemble.posts SET data=data||'{"derived":["new"]}'::jsonb WHERE id=$1`, f.release.Source},
		{`UPDATE ensemble.posts SET data=data||'{"thread":"other"}'::jsonb WHERE id=$1`, f.release.Source},
		{`UPDATE ensemble.posts SET data=data||'{"text":"replacement"}'::jsonb WHERE id=$1`, f.release.Source},
		{`UPDATE ensemble.threads SET data=data||'{"private":false}'::jsonb WHERE id=$1`, f.release.Thread},
		{`UPDATE ensemble.releases SET data=jsonb_set(data,'{summary}','"never approved"') WHERE id=$1`, f.release.ID},
	} {
		err := f.store.Write(t.Context(), f.admin, func(tx *Tx) error {
			tx.exec(test.query, test.key)
			return tx.failure
		})
		if err == nil || !strings.Contains(err.Error(), "immutable forum dependency") {
			t.Fatal("lineage mutation was not rejected by the database", test.query, err)
		}
	}
}
