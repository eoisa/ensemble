-- Run with a dedicated migration role. The API must use ensemble_runtime.
CREATE SCHEMA IF NOT EXISTS ensemble;
REVOKE ALL ON SCHEMA ensemble FROM PUBLIC;
GRANT USAGE ON SCHEMA ensemble TO ensemble_runtime;

CREATE TABLE IF NOT EXISTS ensemble.workspaces (
  tenant text NOT NULL, space text NOT NULL, data jsonb NOT NULL,
  cursor bigint NOT NULL DEFAULT 0, PRIMARY KEY (tenant,space),
  CHECK (data->>'id'=space),
  CHECK ((data->>'spent')::bigint>=0 AND (data->>'held')::bigint>=0 AND
    (data->>'spent')::bigint+(data->>'held')::bigint <= (data->>'budget')::bigint)
);
CREATE TABLE IF NOT EXISTS ensemble.members (
  tenant text NOT NULL, space text NOT NULL, id text NOT NULL, data jsonb NOT NULL,
  PRIMARY KEY (tenant,space,id), FOREIGN KEY (tenant,space) REFERENCES ensemble.workspaces,
  CHECK (data->>'id'=id)
);
CREATE TABLE IF NOT EXISTS ensemble.missions (
  tenant text NOT NULL, space text NOT NULL, id text NOT NULL, data jsonb NOT NULL,
  PRIMARY KEY (tenant,space,id), FOREIGN KEY (tenant,space) REFERENCES ensemble.workspaces,
  CHECK (data->>'id'=id),
  CHECK ((data->>'spent')::bigint>=0 AND (data->>'held')::bigint>=0 AND
    (data->>'spent')::bigint+(data->>'held')::bigint <= (data->>'budget')::bigint)
);
CREATE INDEX IF NOT EXISTS runnable ON ensemble.missions(tenant,space,(data->>'state'),(data->>'updated'));
ALTER TABLE ensemble.workspaces ADD COLUMN IF NOT EXISTS public_cursor bigint NOT NULL DEFAULT 0;
CREATE TABLE IF NOT EXISTS ensemble.events (
  tenant text NOT NULL, space text NOT NULL, seq bigint NOT NULL, mission text NOT NULL,
  data jsonb NOT NULL, PRIMARY KEY (tenant,space,seq),
  FOREIGN KEY (tenant,space) REFERENCES ensemble.workspaces
);
CREATE INDEX IF NOT EXISTS event_history ON ensemble.events(tenant,space,mission,seq);
CREATE TABLE IF NOT EXISTS ensemble.receipts (
  tenant text NOT NULL, space text NOT NULL, actor text NOT NULL, key text NOT NULL,
  digest text NOT NULL, result jsonb NOT NULL, created timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant,space,actor,key), FOREIGN KEY (tenant,space) REFERENCES ensemble.workspaces
);
CREATE TABLE IF NOT EXISTS ensemble.outbox (
  tenant text NOT NULL, space text NOT NULL, seq bigint NOT NULL, sent boolean DEFAULT false,
  PRIMARY KEY (tenant,space,seq), FOREIGN KEY (tenant,space,seq) REFERENCES ensemble.events
);
CREATE INDEX IF NOT EXISTS pending_outbox ON ensemble.outbox(tenant,space,seq) WHERE NOT sent;

DO $$
DECLARE tab text;
BEGIN
  FOREACH tab IN ARRAY ARRAY['tasks','artifacts','decisions','expenses','effects','messages']
  LOOP
    EXECUTE format('CREATE TABLE IF NOT EXISTS ensemble.%I (
      tenant text NOT NULL, space text NOT NULL, id text NOT NULL, mission text NOT NULL,
      data jsonb NOT NULL, PRIMARY KEY (tenant,space,id),
      FOREIGN KEY (tenant,space,mission) REFERENCES ensemble.missions,
      CHECK(data->>''id''=id AND data->>''mission''=mission))', tab);
    EXECUTE format('CREATE INDEX IF NOT EXISTS %I ON ensemble.%I(tenant,space,mission,(data->>''state''))', tab||'_by_mission',tab);
  END LOOP;
  FOREACH tab IN ARRAY ARRAY['threads','posts','reviews','incidents','snapshots','exposures']
  LOOP
    EXECUTE format('CREATE TABLE IF NOT EXISTS ensemble.%I (
      tenant text NOT NULL, space text NOT NULL, id text NOT NULL, data jsonb NOT NULL,
      PRIMARY KEY (tenant,space,id), FOREIGN KEY (tenant,space) REFERENCES ensemble.workspaces,
      CHECK(data->>''id''=id))', tab);
  END LOOP;
  FOREACH tab IN ARRAY ARRAY['workspaces','members','missions','events','receipts','outbox',
       'tasks','artifacts','decisions','expenses','effects','messages','threads','posts',
       'reviews','incidents','snapshots','exposures']
  LOOP
    EXECUTE format('ALTER TABLE ensemble.%I ENABLE ROW LEVEL SECURITY',tab);
    EXECUTE format('ALTER TABLE ensemble.%I FORCE ROW LEVEL SECURITY',tab);
    EXECUTE format('DROP POLICY IF EXISTS workspace_boundary ON ensemble.%I',tab);
    EXECUTE format('CREATE POLICY workspace_boundary ON ensemble.%I
        USING (tenant=current_setting(''ensemble.tenant'', true) AND space=current_setting(''ensemble.space'', true))
        WITH CHECK (tenant=current_setting(''ensemble.tenant'', true) AND space=current_setting(''ensemble.space'', true))',tab);
    EXECUTE format('GRANT SELECT, INSERT ON ensemble.%I TO ensemble_runtime',tab);
    IF tab NOT IN ('events','receipts','artifacts','messages','snapshots','exposures') THEN
      EXECUTE format('GRANT UPDATE ON ensemble.%I TO ensemble_runtime',tab);
    END IF;
  END LOOP;
END $$;
CREATE INDEX IF NOT EXISTS topic_posts ON ensemble.posts(tenant,space,(data->>'thread'),(data->>'created'));
CREATE UNIQUE INDEX IF NOT EXISTS logical_effect ON ensemble.effects(tenant,space,mission,(data->>'target'));
CREATE UNIQUE INDEX IF NOT EXISTS single_worker ON ensemble.expenses(tenant,space,(data->>'attempt'));
CREATE INDEX IF NOT EXISTS task_lease ON ensemble.tasks(tenant,space,(data->>'state'),(data->>'until'));
