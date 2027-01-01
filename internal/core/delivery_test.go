package core

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/fixture"
)

func resolveDelivery(t *testing.T, s *Store, p Principal, link string, want error) DeliveryTrace {
	t.Helper()
	var trace DeliveryTrace
	err := s.View(t.Context(), p, func(tx *Tx) error {
		var err error
		trace, err = tx.Delivery(DeliveryQuery{link})
		return err
	})
	if !errors.Is(err, want) {
		t.Fatalf("reading link as %s got %v, want %v", p.User, err, want)
	}
	if err != nil && trace.Mission != "" {
		t.Fatal("partial trace on failure")
	}
	return trace
}
func confirmDelivery(t *testing.T, s *Store, p Principal, target, link, head string, fail bool) {
	t.Helper()
	d, err := s.NextEffect(t.Context(), p.Scope)
	if err != nil || d.Effect.Target != target {
		t.Fatal(err, d.Effect)
	}
	if err = s.AuthorizeRelease(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	if d.Mission.Mode == Local {
		head = d.Candidate.Hash
	}
	r := Result{Reference: link, Head: head, Detail: "confidential publisher response", Failed: fail}
	if fail {
		r.FailedChecks = []CheckFailure{{App: 53, Run: 17, Name: "flow"}}
	}
	if err = s.Confirm(t.Context(), d, r); err != nil {
		t.Fatal(err)
	}
}

func TestDeliveryIsBoundToWorkspaceAndReviewer(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	q := seed(t, s)
	mid := makeMission(t, s, p, 100, false)
	good := offerPatch(t, s, p, fixture.Patch(), true)
	complete(t, s, take(t, s, p, 10), Action{Kind: "deliver", Text: "private handoff", Artifact: good}, 3)
	prefix := "local://" + mid + "/"
	ref := prefix + "2-pull-request"
	resolveDelivery(t, s, p, ref, ErrMissing)
	for _, target := range publicationTargets {
		confirmDelivery(t, s, p, target, prefix+target, strings.Repeat("b", 64), false)
	}
	got := resolveDelivery(t, s, p, ref, nil)
	if got.Mission != mid || got.State != "delivered" || got.Owner != p.User || got.Budget != 100 || got.Spent != 3 ||
		len(got.Rounds) != 1 || got.Rounds[0].Matched != "2-pull-request" {
		t.Fatal(got)
	}
	ch := got.Rounds[0].Change
	if !ch.Passed || ch.Patch.Artifact != good || ch.Patch.Attempt == ch.Verification.Attempt ||
		len(ch.Patch.Chain) != 2 || ch.Patch.Chain[0].Role != "lead" || ch.Patch.Chain[1].Role != "builder" ||
		ch.Patch.Input == "" || ch.Verification.Input == "" {
		t.Fatal(ch)
	}
	data, _ := json.Marshal(got)
	for _, v := range []string{"private handoff", "confidential publisher response", "Trusted check", "local://", "dispatchDigest", "edits", "sources"} {
		if strings.Contains(string(data), v) {
			t.Fatalf("leaked %q", v)
		}
	}
	resolveDelivery(t, s, q, ref, ErrMissing)
	resolveDelivery(t, s, Principal{p.Scope, "sam"}, ref, ErrDenied)
	resolveDelivery(t, s, Principal{p.Scope, "bot"}, ref, ErrDenied)
	resolveDelivery(t, s, Principal{p.Scope, "zoe"}, ref, nil)
	for _, v := range []string{"", " " + ref, ref + "?token=fake", ref + "\n", "https://github.com/x/y/pull/0",
		"https://github.com@other.invalid/x/y/pull/2", "https://github.com/x/y/issues/3", "http://127.0.0.1:7310/", "file:///tmp/no"} {
		resolveDelivery(t, s, p, v, ErrInvalid)
	}
	// An incident can put a release on hold before the related source has
	// been resolved or its material explicitly withheld. Both reviewers
	// must lose this view immediately. No thread membership is conveyed.
	ticket, thread, post := ID("case"), ID("thread"), ID("post")
	mustWrite(t, s, p, func(tx *Tx) error {
		tx.save("threads", thread, Thread{ID: thread, Owner: p.User, Members: []string{p.User}, Private: true, Created: tx.Now})
		tx.save("posts", post, Post{ID: post, Author: p.User, Thread: thread, Text: "private incident", Intent: "finding", Created: tx.Now})
		tx.save("incidents", ticket, Incident{ID: ticket, State: "open", Actor: p.User, Source: post, Reason: "hold", Missions: []string{mid}, Created: tx.Now})
		return nil
	})
	resolveDelivery(t, s, p, ref, ErrMissing)
	resolveDelivery(t, s, Principal{p.Scope, "zoe"}, ref, ErrMissing)
	mustWrite(t, s, p, func(tx *Tx) error {
		var incident Incident
		if !tx.get("incidents", ticket, &incident) {
			return ErrMissing
		}
		incident.State = "closed"
		incident.ResolvedAt = &tx.Now
		tx.save("incidents", ticket, incident)
		return nil
	})
	resolveDelivery(t, s, p, ref, nil)
	mustWrite(t, s, p, func(tx *Tx) error {
		m, err := tx.Mission(mid)
		if err != nil {
			return err
		}
		m.Withheld = m.Revision
		tx.putMission(&m)
		return nil
	})
	resolveDelivery(t, s, p, ref, ErrMissing)
}

func TestDeliveryRepairsReuseALink(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	mid := newRepair(t, s, p, 1)
	base := "https://github.com/fixture/product"
	refs := []string{base + "/tree/ensemble/" + mid, base + "/pull/41", base + "/pull/41/checks", base + "/issues/40#issuecomment-99"}
	first := publishRepair(t, s, p, "first proposal")
	for i, link := range refs[:3] {
		confirmDelivery(t, s, p, publicationTargets[i], link, strings.Repeat("a", 40), i == 2)
	}
	got := resolveDelivery(t, s, p, refs[1], nil)
	if len(got.Rounds) != 1 || got.Rounds[0].Steps[2].State != "failed" {
		t.Fatal(got)
	}
	second := publishRepair(t, s, p, "new proposal")
	// The current four effects were reset for the repair. Look up all
	// three earlier confirmations through the saved correction.
	for i, link := range refs[:3] {
		got = resolveDelivery(t, s, p, link, nil)
		if len(got.Rounds) != 2 || got.Rounds[0].Matched != publicationTargets[i] || got.Rounds[1].Matched != "" {
			t.Fatal(got)
		}
	}
	resolveDelivery(t, s, p, refs[3], ErrMissing)
	for i, link := range refs {
		confirmDelivery(t, s, p, publicationTargets[i], link, strings.Repeat("b", 40), false)
	}
	got = resolveDelivery(t, s, p, refs[1], nil)
	if len(got.Rounds) != 2 || got.Rounds[0].Matched != "2-pull-request" || got.Rounds[1].Matched != "2-pull-request" ||
		got.Rounds[0].Change.Patch.Artifact != first || got.Rounds[1].Change.Patch.Artifact != second || got.State != "delivered" ||
		got.Rounds[0].Change.Patch.Charged != 1 || got.Rounds[1].Change.Verification.Charged != 1 {
		t.Fatal(got)
	}
	got = resolveDelivery(t, s, p, refs[3], nil)
	if got.Rounds[0].Matched != "" || got.Rounds[1].Matched != "4-issue" {
		t.Fatal(got)
	}
}
