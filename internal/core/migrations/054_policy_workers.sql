-- Sampling is never an authority grant. A larger pool must use a real
-- worker login tied to one workspace. Keep shared API logins at 512.
ALTER TABLE ensemble.worker_checkins
 DROP CONSTRAINT worker_checkins_slots_check,
 ADD CONSTRAINT worker_checkins_slots_check CHECK (
  slots BETWEEN 1 AND 512 OR
  (slots BETWEEN 513 AND 4096 AND NOT shared AND pool_tag <> 'shared')
 );
