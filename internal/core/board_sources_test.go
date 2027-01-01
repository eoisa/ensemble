package core

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/fixture"
	"github.com/eoisa/ensemble/internal/project"
	"github.com/eoisa/ensemble/internal/workset"
)

func TestBoardSnapshotFeeds(t *testing.T) {
	s := database(t)
	p, q := seed(t, s), seed(t, s)
	var foreign string
	mustWrite(t, s, q, func(tx *Tx) error {
		r, err := tx.Import(fixture.Source())
		foreign = r.ID
		return err
	})
	mustWrite(t, s, p, func(tx *Tx) error {
		// Equal contents, and a third import with exactly the same paths
		// but a different observation. None is the built-in snapshot.
		ids := []string{demoBoardID}
		for i := range 3 {
			src := fixture.Source()
			if i == 2 {
				src.Files["events.csv"] += "\n"
			}
			r, err := tx.Import(src)
			if err != nil {
				return err
			}
			ids = append(ids, r.ID)
		}
		tx.save("snapshots", "src_corpus", storedSource{Snapshot: project.Snapshot{ID: "src_corpus"}, Corpus: &workset.Manifest{}})
		thread, err := tx.CreateThread(NewThread{Title: "Invitation measurements"})
		if err != nil {
			return err
		}
		send := func(id string, allow bool, refs ...string) (Receipt, error) {
			return tx.Post(thread.ID, NewPost{AgentSnapshot: id, AllowAgents: allow, Intent: "finding", Text: "Sign in was measured for this group.", References: refs})
		}
		for _, id := range []string{"src_missing", foreign, "src_corpus", "bad:hash"} {
			if _, err = send(id, true); !errors.Is(err, ErrMissing) && !errors.Is(err, ErrInvalid) {
				t.Fatal("accepted invalid snapshot", id, err)
			}
		}
		if _, err = send(ids[0], false); !errors.Is(err, ErrInvalid) {
			t.Fatal("human-only scope", err)
		}
		open, err := send("", true)
		if err != nil {
			return err
		}
		posts := map[string]string{}
		for _, id := range ids {
			r, err := send(id, true)
			if err != nil {
				return err
			}
			posts[id] = r.ID
		}
		// Insert an observation from a previous build under the same
		// built-in ID. People can read the original. No new team can.
		old := Post{ID: "earlier", Thread: thread.ID, Author: p.User, Intent: "finding", Text: "Earlier build", AgentSnapshot: demoBoardID, AgentVersion: strings.Repeat("a", 64), AllowAgents: true, Created: tx.Now}
		tx.save("posts", old.ID, old)
		for _, feed := range []string{"recent", "followed", "team"} {
			for _, id := range append(slices.Clone(ids), "", foreign, "unknown") {
				m := Mission{ID: "mission", Created: tx.Now, Snapshot: id, Forum: true, Mode: Connected, Providers: []string{"openai", "anthropic"}}
				switch feed {
				case "followed":
					m.Follow = []string{thread.ID}
				case "team":
					m.Topic = thread.ID
					m.TeamOnly = true
				}
				got, _, _ := tx.expose(&m, Task{Grant: Grant{Forum: true}})
				want := []string{open.ID}
				if v := posts[id]; v != "" {
					want = append(want, v)
				}
				if len(got) != len(want) || len(m.Context) != len(want) || !tx.sourcesClear(m) {
					t.Fatal(feed, id, got, want, tx.failure)
				}
				for _, p := range got {
					if !slices.Contains(want, p.ID) || !p.permitsSnapshot(id) {
						t.Fatal(feed, id, p)
					}
				}
				for source, pid := range posts {
					m.Context = []string{pid}
					for _, provider := range []string{"local/device", "openai/demo", "anthropic/demo"} {
						e := Exposure{Mission: m.ID, Provider: provider, Sources: m.Context, PathPolicy: project.PathPolicy}
						if tx.sourcesClear(m) != (source == id) || tx.allows(e, Job{Mission: m}) != (source == id) {
							t.Fatal("source eligibility differs at dispatch", feed, source, id, provider)
						}
					}
				}
			}
		}
		if !tx.eligible([]string{old.ID}, delivery{Recipient: p.User}) || tx.eligible([]string{old.ID}, delivery{Workspace: true, Snapshot: demoBoardID}) {
			t.Fatal("stale built-in scope")
		}
		if _, err = send("", true, old.ID); !errors.Is(err, ErrConflict) {
			t.Fatal("cited stale build", err)
		}
		if _, err = send(ids[1], true, posts[ids[0]]); !errors.Is(err, ErrConflict) {
			t.Fatal("replaced inherited scope", err)
		}
		if _, err = send("", true, posts[ids[1]], posts[ids[2]]); !errors.Is(err, ErrConflict) {
			t.Fatal("joined incompatible snapshots", err)
		}
		if _, err = send("", false, posts[ids[1]], posts[ids[2]]); err != nil {
			return err
		}
		first, err := send("", true, open.ID, posts[ids[0]])
		if err != nil {
			return err
		}
		second, err := send("", true, first.ID)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if tx.eligible([]string{second.ID}, delivery{Workspace: true, Snapshot: id}) != (id == demoBoardID) {
				t.Fatal("lost inherited scope", id)
			}
		}
		return tx.failure
	})
}

func TestBoardSnapshotRelease(t *testing.T) {
	for _, edit := range []string{"snapshot", "version", "new build"} {
		t.Run(edit, func(t *testing.T) {
			f := seedReleaseFor(t, "all", demoBoardID)
			if f.release.AgentVersion != fixture.Source().Hash() || f.release.render().AgentSnapshot != demoBoardID {
				t.Fatal("missing review scope")
			}
			mustWrite(t, f.store, f.admin, func(tx *Tx) error {
				r := f.release
				if edit == "snapshot" {
					r.AgentSnapshot = ""
					r.AgentVersion = ""
				} else {
					r.AgentVersion = strings.Repeat("b", 64)
				}
				if edit == "new build" {
					ctx, err := tx.releaseContext(r.Source, r.Target, r.Requester)
					if err != nil {
						return err
					}
					r.Digest = tx.releaseDigest(r, ctx)
					f.release.Digest = r.Digest
				}
				tx.save("releases", r.ID, r)
				return tx.failure
			})
			if err := f.respond(t, f.admin, true); !errors.Is(err, ErrConflict) {
				t.Fatal("changed approval", edit, err)
			}
		})
	}
	f := seedRelease(t, "workspace")
	mustWrite(t, f.store, f.proposer, func(tx *Tx) error {
		for _, kind := range []string{"workspace", "all"} {
			r := f.release.NewRelease
			r.Audience = kind
			r.AgentSnapshot = demoBoardID
			want := ErrInvalid
			if kind == "all" {
				r.AgentSnapshot = "src_other"
				want = ErrMissing
			}
			if _, err := tx.ProposeRelease(f.release.Source, r); !errors.Is(err, want) {
				t.Fatal("invalid review scope", kind, err)
			}
		}
		return tx.failure
	})
}

func TestBoardSnapshotImmutable(t *testing.T) {
	f := seedReleaseFor(t, "models", demoBoardID)
	if err := f.respond(t, f.admin, true); err != nil {
		t.Fatal(err)
	}
	for _, mutation := range []string{"remove", "change", "missing", "invalid", "null"} {
		err := f.store.Write(t.Context(), f.admin, func(tx *Tx) error {
			var r Release
			var p Post
			if !tx.get("releases", f.release.ID, &r) || !tx.get("posts", r.Output, &p) {
				return ErrMissing
			}
			switch mutation {
			case "remove":
				p.AgentVersion = ""
				p.AgentSnapshot = ""
			case "change":
				p.AgentSnapshot = "src_other"
				p.AgentVersion = ""
			case "missing":
				p.ID = ID("post")
				p.AgentVersion = ""
			case "invalid":
				p.ID = ID("post")
				p.AgentSnapshot = "src_other"
			case "null":
				tx.exec(`INSERT INTO ensemble.posts(tenant,space,id,data)
 SELECT tenant,space,$2::text,data||jsonb_build_object('id',$2::text,'agentSnapshot',null,'agentVersion',null) FROM ensemble.posts WHERE id=$1`, p.ID, ID("post"))
				return tx.failure
			}
			tx.save("posts", p.ID, p)
			return tx.failure
		})
		if err == nil || err == ErrMissing || (!strings.Contains(err.Error(), "qualified_agent_source") && !strings.Contains(err.Error(), "cannot change its agent snapshot")) {
			t.Fatal(mutation, err)
		}
	}
}
