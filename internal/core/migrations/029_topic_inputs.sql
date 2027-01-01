-- Make the eligible route a physical key. With row security, even a
-- structurally matching JSON expression can end up as a filter after
-- thousands of unrelated rows have already been visited.
ALTER TABLE ensemble.posts
 ADD COLUMN board_route text GENERATED ALWAYS AS (
  CASE WHEN data->>'held'='false' AND data->>'allowAgents'='true'
       THEN coalesce(data->>'route','') END) STORED,
 ADD COLUMN team_route text GENERATED ALWAYS AS (
  CASE WHEN data->>'held'='false' AND (data ? 'mission' OR data->>'allowAgents'='true')
       THEN coalesce(data->>'route','') END) STORED;
CREATE INDEX active_board_routes ON ensemble.posts
 (board_route,tenant,space,accepted_at DESC,id DESC) WHERE board_route IS NOT NULL;
CREATE INDEX active_topic_routes ON ensemble.posts
 (topic_id,board_route,tenant,space,accepted_at DESC,id DESC) WHERE board_route IS NOT NULL;
CREATE INDEX active_team_posts ON ensemble.posts
 (topic_id,team_route,tenant,space,accepted_at DESC,id DESC) WHERE team_route IS NOT NULL;
