package core

import (
	"strings"
	"time"
)

// Called under the workspace lock before any content is persisted. Keep the
// public budgets separate from private traffic. A subscriber cannot infer
// activity in a restricted discussion by exhausting the public feed.
func (t *Tx) allowThread(private bool) bool {
	var allowed bool
	t.read(`SELECT count(*) FILTER (WHERE data->>'owner'=$1)<12 AND
    ($2 OR count(*) FILTER (WHERE data->>'private'='false')<120)
    FROM ensemble.threads WHERE accepted_at>$3`, &allowed, t.Actor.ID, private, t.Now.Add(-time.Minute))
	return allowed && t.failure == nil
}

func (t *Tx) allowPost(private bool, author, mission, text string) bool {
	if strings.Count(text, "@") > 12 {
		return false
	}
	var allowed bool
	t.read(`WITH recent AS (
 SELECT p.data->>'author' AS author, p.data->>'mission' AS mission,
    th.data->>'private'='false' AS public, octet_length(p.data->>'text') AS bytes
 FROM ensemble.posts p JOIN ensemble.threads th ON th.id=p.topic_id
 WHERE p.accepted_at>$1)
 SELECT count(*) FILTER (WHERE author=$2)<30 AND
   coalesce(sum(bytes) FILTER (WHERE author=$2),0)+$3<=48000 AND
   ($4='' OR (count(*) FILTER(WHERE mission=$4)<60 AND
     coalesce(sum(bytes) FILTER(WHERE mission=$4),0)+$3<=96000)) AND
   ($5 OR (count(*) FILTER (WHERE public)<600 AND
     coalesce(sum(bytes) FILTER(WHERE public),0)+$3<=960000))
 FROM recent`, &allowed, t.Now.Add(-time.Minute), author, len(text), mission, private)
	return allowed && t.failure == nil
}
