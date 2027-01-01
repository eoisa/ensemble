-- Audit a bounded sample of confirmed dispatch inputs without copying
-- message bodies. Only human-facing processes may read or record votes.
CREATE INDEX model_request_forum_recent ON ensemble.model_requests
 (tenant,space,approved_at DESC,id DESC)
 WHERE jsonb_array_length(data->'forum')>0;

CREATE TABLE ensemble.forum_samples (
 tenant text NOT NULL,
 space text NOT NULL,
 id text NOT NULL,
 reviewer text NOT NULL,
 source text NOT NULL,
 attempt text NOT NULL,
 drawn_at timestamptz NOT NULL,
 decision text,
 finished_at timestamptz,
 PRIMARY KEY (tenant,space,id),
 UNIQUE (tenant,space,reviewer,source),
 FOREIGN KEY (tenant,space,source) REFERENCES ensemble.posts,
 FOREIGN KEY (tenant,space,attempt) REFERENCES ensemble.model_requests,
 CHECK ((finished_at IS NULL)=(decision IS NULL)),
 CHECK (decision IN ('clear','suppression','identity','privacy','accuracy','unavailable'))
);
CREATE UNIQUE INDEX one_open_forum_sample ON ensemble.forum_samples
 (tenant,space,reviewer) WHERE decision IS NULL;
CREATE INDEX recent_forum_reviews ON ensemble.forum_samples
 (tenant,space,reviewer,finished_at DESC,id DESC) WHERE decision IS NOT NULL AND decision<>'unavailable';

ALTER TABLE ensemble.forum_samples ENABLE ROW LEVEL SECURITY;
ALTER TABLE ensemble.forum_samples FORCE ROW LEVEL SECURITY;
CREATE POLICY workspace_boundary ON ensemble.forum_samples
 USING (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true))
 WITH CHECK (tenant=current_setting('ensemble.tenant', true) AND space=current_setting('ensemble.space', true));
CREATE POLICY pool_boundary ON ensemble.forum_samples AS RESTRICTIVE TO ensemble_runtime
 USING (session_user='ensemble_runtime' OR (tenant,space) IN (SELECT tenant,space FROM ensemble.pool_logins))
 WITH CHECK (session_user='ensemble_runtime' OR (tenant,space) IN (SELECT tenant,space FROM ensemble.pool_logins));
CREATE POLICY api_process ON ensemble.forum_samples AS RESTRICTIVE TO ensemble_runtime
 USING (session_user='ensemble_runtime' OR EXISTS (
   SELECT 1 FROM ensemble.pool_logins WHERE principal=session_user AND process_role IN ('','api')));
CREATE POLICY open_review ON ensemble.forum_samples AS RESTRICTIVE FOR UPDATE TO ensemble_runtime
 USING (decision IS NULL) WITH CHECK (decision IS NOT NULL);
REVOKE ALL ON ensemble.forum_samples FROM PUBLIC,ensemble_runtime;
GRANT SELECT, INSERT(tenant,space,id,reviewer,source,attempt,drawn_at), UPDATE(decision,finished_at)
 ON ensemble.forum_samples TO ensemble_runtime;
