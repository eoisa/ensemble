-- Equality on machine identifiers must be exact. Give topic-scoped
-- queries a distinct leading key from the chronological thread index
-- and the route-only feed for the entire workspace.
DROP INDEX ensemble.active_topic_routes,ensemble.active_team_posts;
CREATE INDEX active_topic_routes ON ensemble.posts
 (topic_id COLLATE "C",board_route COLLATE "C",agent_source,tenant,space,accepted_at DESC,id DESC)
 WHERE board_route IS NOT NULL AND topic_id IS NOT NULL;
CREATE INDEX active_team_posts ON ensemble.posts
 (topic_id COLLATE "C",team_route COLLATE "C",agent_source,tenant,space,accepted_at DESC,id DESC)
 WHERE team_route IS NOT NULL AND topic_id IS NOT NULL;

-- A new tenant can add many topics before the planner sees any of
-- them. A join against the transition table can then repeatedly scan
-- the entire thread list. Update each distinct thread by its key once.
CREATE OR REPLACE FUNCTION ensemble.count_posts() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, ensemble
 SET enable_seqscan = off
 SET jit = off AS $$
DECLARE
 changes record;
BEGIN
 FOR changes IN
  SELECT tenant,space,topic_id,count(*) AS total FROM modified
  GROUP BY tenant,space,topic_id ORDER BY tenant,space,topic_id
 LOOP
  UPDATE ensemble.threads t SET post_count=t.post_count+
    CASE WHEN TG_OP='DELETE' THEN -changes.total ELSE changes.total END
  WHERE (t.tenant,t.space,t.id)=(changes.tenant,changes.space,changes.topic_id);
 END LOOP;
 RETURN NULL;
END $$;
