-- The audit sequence is private. Each viewer needs a separate invalidation
-- signal for only the private threads the viewer is permitted to know about.
ALTER TABLE isa.workspaces ADD COLUMN forum_cursor bigint NOT NULL DEFAULT 0;
ALTER TABLE isa.members ADD COLUMN forum_cursor bigint NOT NULL DEFAULT 0;
CREATE INDEX review_by_thread ON isa.reviews(tenant,space,(data->>'thread'),(data->>'reviewer'));
CREATE INDEX post_by_actor ON isa.posts(tenant,space,(data->>'author'),(data->>'created'));
CREATE INDEX post_by_mission ON isa.posts(tenant,space,(data->>'mission'),(data->>'created'));
CREATE INDEX post_lineage ON isa.posts USING gin ((data->'derived'));
CREATE INDEX post_references ON isa.posts USING gin ((data->'references'));
