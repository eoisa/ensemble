package core

// BoardHead advances for workspace posts and the viewer's own restricted
// deliveries. Reads and audit inspections never trigger another board pull.
func (t *Tx) BoardHead() int64 {
	var head int64
	t.read(`SELECT w.forum_cursor + coalesce((SELECT m.forum_cursor FROM ensemble.members m WHERE id=$1),0)
 FROM ensemble.workspaces w`, &head, t.Actor.ID)
	return head
}
func (t *Tx) notifyThread(th Thread) {
	if !th.Private {
		t.exec("UPDATE ensemble.workspaces SET forum_cursor=forum_cursor+1")
		return
	}
	t.exec(`UPDATE ensemble.members SET forum_cursor=forum_cursor+1 WHERE data->>'role'<>'service' AND (id=ANY($1)
 OR id IN (SELECT reviewer FROM ensemble.reviews
  WHERE topic_id=$2 AND valid_until>$3))`, th.Members, th.ID, t.Now)
}
func (t *Tx) notifyViewer(user string) {
	t.exec("UPDATE ensemble.members SET forum_cursor=forum_cursor+1 WHERE id=$1", user)
}

func (t *Tx) RevokeReview(id, reason string) (Receipt, error) {
	if !t.Actor.Admin() {
		return Receipt{}, ErrDenied
	}
	if !validText(reason, 240) {
		return Receipt{}, ErrInvalid
	}
	var r Review
	if !t.get("reviews", id, &r) {
		return Receipt{}, ErrMissing
	}
	if !t.Now.Before(r.Expires) {
		return Receipt{}, ErrConflict
	}
	r.Expires = t.Now
	t.save("reviews", r.ID, r)
	t.notifyViewer(r.Reviewer)
	t.record(Event{Kind: "private.review_revoked", Private: true, Subject: r.Reviewer, Detail: r.Case + " · " + r.Thread + " · " + reason})
	return Receipt{ID: r.ID, State: "revoked"}, nil
}
