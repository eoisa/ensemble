package testkit

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
)

// Audience marks a private source and the exact aggregate approved by a
// second human. The model transport must see only the aggregate. A mission
// that can publish must see neither, including its nonpublishing roles.
type Audience struct {
	Topic, Aggregate, Output string
	private                  []string
}

func AudienceMembers(owner core.Principal) []core.Member {
	return []core.Member{{ID: owner.User, Name: "Owner", Role: "admin"}, {ID: "observer", Name: "Observer", Role: "member"}}
}

func NewAudience(t *testing.T, s *core.Store, owner core.Principal) Audience {
	t.Helper()
	return NewAudienceFor(t, s, owner, "")
}

func NewAudienceFor(t *testing.T, s *core.Store, owner core.Principal, snapshot string) Audience {
	t.Helper()
	var a Audience
	var release core.Release
	observer := core.Principal{Scope: owner.Scope, User: "observer"}
	title, marker := core.ID("confidential"), core.ID("interview")
	a.Aggregate = core.ID("aggregate")
	err := s.Write(t.Context(), observer, func(tx *core.Tx) error {
		dst, err := tx.CreateThread(core.NewThread{Title: "Cohort findings"})
		if err != nil {
			return err
		}
		a.Topic = dst.ID
		src, err := tx.CreateThread(core.NewThread{Title: title, Private: true, Members: []string{owner.User}})
		if err != nil {
			return err
		}
		post, err := tx.Post(src.ID, core.NewPost{Intent: "result", Text: "Individual feedback " + marker})
		if err != nil {
			return err
		}
		proposal, err := tx.ProposeRelease(post.ID, core.NewRelease{Revision: 1, Target: dst.ID, Audience: "models", AgentSnapshot: snapshot,
			Summary: "Invitation links need an independent check. " + a.Aggregate, Limitation: "Opt-in sample."})
		if err != nil {
			return err
		}
		page, err := tx.Forum(core.ForumQuery{Thread: src.ID})
		if err != nil {
			return err
		}
		if len(page.Releases) != 1 || page.Releases[0].ID != proposal.ID {
			return fmt.Errorf("missing proposed finding")
		}
		release = page.Releases[0]
		a.private = []string{marker, title, src.ID, post.ID, proposal.ID, release.Digest}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = s.Write(t.Context(), owner, func(tx *core.Tx) error {
		if _, err := tx.DecideRelease(release.ID, core.Response{Accept: true, Digest: release.Digest}); err != nil {
			return err
		}
		view, err := tx.Forum(core.ForumQuery{Thread: a.Topic})
		if err != nil {
			return err
		}
		if view.Discussion == nil || len(view.Discussion.Posts) != 1 {
			return fmt.Errorf("missing released summary")
		}
		post := view.Discussion.Posts[0]
		if !post.Reviewed || !post.AllowAgents || post.Route != "models" || post.AgentSnapshot != snapshot || !bytes.Contains([]byte(post.Text), []byte(a.Aggregate)) {
			return fmt.Errorf("wrong audience or summary")
		}
		a.Output = post.ID
		if snapshot != "" {
			// Newer eligible-looking observations for a separate import
			// of exactly these files must be excluded before the limit.
			src, err := tx.Snapshot(snapshot)
			if err != nil {
				return err
			}
			other, err := tx.Import(src)
			if err != nil {
				return err
			}
			for range 3 {
				decoy := core.ID("other_snapshot")
				r, err := tx.Post(a.Topic, core.NewPost{Intent: "finding", Text: "Another observation. " + decoy, AllowAgents: true, Route: "models", AgentSnapshot: other.ID})
				if err != nil {
					return err
				}
				a.private = append(a.private, decoy, r.ID)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// Never include transport data in failures. A synthetic marker is not a
// general detector for paraphrases or other encodings.
func (a Audience) Check(t *testing.T, b []byte, forbidAggregate bool) {
	t.Helper()
	for _, v := range a.private {
		if bytes.Contains(b, []byte(v)) {
			t.Fatal("restricted material reached a mission boundary")
		}
	}
	if forbidAggregate && (bytes.Contains(b, []byte(a.Aggregate)) || bytes.Contains(b, []byte(a.Output))) {
		t.Fatal("models-only summary reached a publication-enabled mission")
	}
}

// Check ordinary GitHub request bodies and the encoded file forms used by
// commit updates. Forward the same body to the existing repository fixture.
func (a Audience) InspectGitHub(t *testing.T, req *http.Request) {
	t.Helper()
	a.Check(t, []byte(req.URL.String()), true)
	if req.Body == nil || req.Body == http.NoBody {
		return
	}
	b, err := io.ReadAll(req.Body)
	if err != nil {
		t.Fatal("cannot read repository payload")
	}
	_ = req.Body.Close()
	req.Body = io.NopCloser(bytes.NewReader(b))
	a.Check(t, b, true)
	var value any
	if len(b) == 0 {
		return
	}
	if json.Unmarshal(b, &value) != nil {
		t.Fatal("expected JSON from repository adapter")
	}
	var visit func(any)
	visit = func(x any) {
		switch y := x.(type) {
		case map[string]any:
			for _, v := range y {
				visit(v)
			}
		case []any:
			for _, v := range y {
				visit(v)
			}
		case string:
			a.Check(t, []byte(y), true)
			if decoded, err := base64.StdEncoding.DecodeString(y); err == nil {
				a.Check(t, decoded, true)
			}
		}
	}
	visit(value)
}
