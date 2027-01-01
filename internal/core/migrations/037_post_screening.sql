-- New human-only flags can be applied to an agent's own post as well.
-- Selection happens before the per-route limit, including on cold plans.
ALTER TABLE ensemble.posts
 ADD CONSTRAINT screened_human_only CHECK (NOT data?'screening' OR (data->>'allowAgents'='false') IS TRUE),
 DROP COLUMN team_route;
ALTER TABLE ensemble.posts ADD COLUMN team_route text GENERATED ALWAYS AS (
 CASE WHEN data->>'held'='false' AND NOT data?'screening' AND (data ? 'mission' OR data->>'allowAgents'='true')
      THEN coalesce(data->>'route','') END) STORED;
CREATE INDEX active_team_posts ON ensemble.posts
 (topic_id,team_route,tenant,space,accepted_at DESC,id DESC) WHERE team_route IS NOT NULL;

CREATE FUNCTION ensemble.keep_screen() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, ensemble AS $$
BEGIN
 IF OLD.data?'screening' AND (OLD.data->'screening',OLD.data->'screenVersion')
   IS DISTINCT FROM (NEW.data->'screening',NEW.data->'screenVersion') THEN
   RAISE EXCEPTION 'a forum review cannot clear the delivery restriction';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER keep_screen BEFORE UPDATE ON ensemble.posts
 FOR EACH ROW EXECUTE FUNCTION ensemble.keep_screen();
