-- The audit sequence is private. Each viewer needs a separate invalidation
-- signal for only the private threads the viewer is permitted to know about.
ALTER TABLE ensemble.workspaces ADD COLUMN forum_cursor bigint NOT NULL DEFAULT 0;
ALTER TABLE ensemble.members ADD COLUMN forum_cursor bigint NOT NULL DEFAULT 0;
CREATE INDEX review_by_thread ON ensemble.reviews(tenant,space,(data->>'thread'),(data->>'reviewer'));
CREATE INDEX post_by_actor ON ensemble.posts(tenant,space,(data->>'author'),(data->>'created'));
CREATE INDEX post_by_mission ON ensemble.posts(tenant,space,(data->>'mission'),(data->>'created'));
CREATE INDEX post_lineage ON ensemble.posts USING gin ((data->'derived'));
CREATE INDEX post_references ON ensemble.posts USING gin ((data->'references'));
