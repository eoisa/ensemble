-- Allow an operator to locate the latest independent checks without
-- scanning missions or counting every team that merely read the proposal.
-- A superseded or withheld check has no live link.
ALTER TABLE ensemble.missions
 ADD COLUMN repeated_post text GENERATED ALWAYS AS (
   CASE WHEN (data->'crossCheck'->>'state') IN ('scheduled','agreed','different')
     THEN data->'crossCheck'->>'post' END
 ) STORED;

CREATE INDEX independent_checks ON ensemble.missions(tenant,space,repeated_post,touched_at DESC,id DESC)
 WHERE repeated_post IS NOT NULL;
