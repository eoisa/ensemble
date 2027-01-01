-- A stable, opaque identifier for one registered pool login. The login
-- name and the case establishing authority never belong in worker inputs.
ALTER TABLE ensemble.pool_logins ADD COLUMN pool_tag uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE;
GRANT SELECT(pool_tag) ON ensemble.pool_logins TO ensemble_runtime;

-- A dedicated executor may label a receipt only with its own active grant.
-- Allow untagged historical writers under the central role during rollout.
CREATE POLICY executor_pool ON ensemble.exposures AS RESTRICTIVE FOR INSERT TO ensemble_runtime
 WITH CHECK (
   CASE WHEN session_user='ensemble_runtime' THEN coalesce(data->>'poolTag','shared')='shared'
   ELSE data->>'poolTag'=(SELECT pool_tag::text FROM ensemble.pool_logins WHERE principal=session_user)
   END
 );
