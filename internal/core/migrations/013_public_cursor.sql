-- Some early workspaces received a public counter after recording events.
-- Migration 011 assigned their existing events stable public ordinals, but a
-- lower counter would reuse one on the next append. Only advance the counter.
-- The migration transaction holds the exclusive service-wide advisory lock.
ALTER TABLE ensemble.workspaces NO FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.events NO FORCE ROW LEVEL SECURITY;
WITH heads AS (
  SELECT w.tenant, w.space,
    (SELECT max(e.public_seq) FROM ensemble.events e
      WHERE e.tenant=w.tenant AND e.space=w.space AND e.public_seq IS NOT NULL) AS last_public
  FROM ensemble.workspaces w
)
UPDATE ensemble.workspaces w SET public_cursor=h.last_public
  FROM heads h WHERE (w.tenant,w.space)=(h.tenant,h.space)
    AND w.public_cursor<h.last_public;
ALTER TABLE ensemble.events FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.workspaces FORCE ROW LEVEL SECURITY;
