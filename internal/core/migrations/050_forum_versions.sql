-- Distinguish workspace-wide findings from observations that apply only to
-- one immutable input. Filter before taking any feed's per-route limit.
ALTER TABLE ensemble.posts
 ADD COLUMN agent_source text GENERATED ALWAYS AS (
   coalesce(data->>'agentSnapshot','') || coalesce(':'||(data->>'agentVersion'),'')
 ) STORED,
 ADD CONSTRAINT qualified_agent_source CHECK ((
   CASE WHEN data?'agentSnapshot' THEN
      jsonb_typeof(data->'agentSnapshot')='string'
      AND data->>'agentSnapshot' ~ '^[A-Za-z0-9][A-Za-z0-9_.-]{0,95}$'
      AND CASE WHEN data->>'agentSnapshot'='studio-demo'
        THEN jsonb_typeof(data->'agentVersion')='string'
          AND data->>'agentVersion' ~ '^[a-f0-9]{64}$'
        ELSE NOT data?'agentVersion' END
   ELSE NOT data?'agentVersion' END
 ) IS TRUE);

-- A review, hold or promotion keeps its original machine boundary.
CREATE FUNCTION ensemble.keep_agent_source() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog AS $$
BEGIN
 IF (OLD.data->'agentSnapshot',OLD.data->'agentVersion')
   IS DISTINCT FROM (NEW.data->'agentSnapshot',NEW.data->'agentVersion') THEN
   RAISE EXCEPTION 'a forum post cannot change its agent snapshot';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER keep_agent_source BEFORE UPDATE ON ensemble.posts
 FOR EACH ROW EXECUTE FUNCTION ensemble.keep_agent_source();

DROP INDEX ensemble.active_board_routes,ensemble.active_topic_routes,ensemble.active_team_posts;
CREATE INDEX active_board_routes ON ensemble.posts
 (board_route,agent_source,tenant,space,accepted_at DESC,id DESC)
 WHERE board_route IS NOT NULL;
CREATE INDEX active_topic_routes ON ensemble.posts
 (topic_id,board_route,agent_source,tenant,space,accepted_at DESC,id DESC)
 WHERE board_route IS NOT NULL AND topic_id IS NOT NULL;
CREATE INDEX active_team_posts ON ensemble.posts
 (topic_id,team_route,agent_source,tenant,space,accepted_at DESC,id DESC)
 WHERE team_route IS NOT NULL AND topic_id IS NOT NULL;
