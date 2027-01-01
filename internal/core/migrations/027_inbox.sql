-- Materialize dates and the incident's thread from the server records.
-- Active grants, including revocations and directory changes, keep the same
-- indexed expiration as the source JSON. Preserve historical placement
-- when an old incident has no recorded resolution time.
ALTER TABLE ensemble.incidents NO FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.threads NO FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.posts NO FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.reviews NO FORCE ROW LEVEL SECURITY;
-- A cold generic plan can otherwise use an unrelated index beginning
-- with (tenant,space) to load one post, scanning the entire workspace.
-- Keep lookups by date conditional on a date predicate.
DROP INDEX ensemble.topic_posts;
DROP INDEX ensemble.post_by_actor;
DROP INDEX ensemble.post_by_mission;
DROP INDEX ensemble.forum_messages;
DROP INDEX ensemble.recent_posts;
ALTER TABLE ensemble.posts ADD COLUMN topic_id text GENERATED ALWAYS AS (data->>'thread') STORED;
CREATE INDEX forum_messages ON ensemble.posts(topic_id,tenant,space,accepted_at DESC,id DESC);
CREATE INDEX recent_posts ON ensemble.posts(tenant,space,accepted_at) WHERE accepted_at IS NOT NULL;
DROP INDEX ensemble.recent_threads;
DROP INDEX ensemble.forum_topics;
CREATE INDEX forum_topics ON ensemble.threads(tenant,space,accepted_at DESC,id DESC) WHERE accepted_at IS NOT NULL;

DROP INDEX ensemble.review_by_thread;
ALTER TABLE ensemble.reviews ADD COLUMN valid_until timestamptz,
 ADD COLUMN topic_id text GENERATED ALWAYS AS (data->>'thread') STORED,
 ADD COLUMN reviewer text GENERATED ALWAYS AS (data->>'reviewer') STORED;
UPDATE ensemble.reviews SET valid_until=(data->>'expires')::timestamptz;
ALTER TABLE ensemble.reviews ALTER COLUMN valid_until SET NOT NULL;
CREATE FUNCTION ensemble.review_clock() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, ensemble AS $$
BEGIN
 NEW.valid_until := (NEW.data->>'expires')::timestamptz;
 RETURN NEW;
END $$;
CREATE TRIGGER review_clock BEFORE INSERT OR UPDATE ON ensemble.reviews
 FOR EACH ROW EXECUTE FUNCTION ensemble.review_clock();
CREATE INDEX active_reviews ON ensemble.reviews(tenant,space,valid_until,id) WHERE valid_until IS NOT NULL;
CREATE INDEX own_reviews ON ensemble.reviews(reviewer,tenant,space,valid_until,id);
CREATE INDEX review_by_thread ON ensemble.reviews(topic_id,tenant,space,reviewer,valid_until);

ALTER TABLE ensemble.threads
 ADD COLUMN open_cases int NOT NULL DEFAULT 0 CHECK (open_cases>=0),
 ADD COLUMN closed_cases int NOT NULL DEFAULT 0 CHECK (closed_cases>=0);
DROP INDEX ensemble.one_active_report;
ALTER TABLE ensemble.incidents
 ADD COLUMN reported_source text GENERATED ALWAYS AS (data->>'source') STORED,
 ADD COLUMN category text GENERATED ALWAYS AS (data->>'category') STORED,
 ADD COLUMN topic text,
 ADD COLUMN state text GENERATED ALWAYS AS (data->>'state') STORED NOT NULL CHECK(state IN ('open','closed')),
 ADD COLUMN sorted_at timestamptz,
 ADD COLUMN affects_work boolean GENERATED ALWAYS AS (jsonb_array_length(data->'missions')>0) STORED;
UPDATE ensemble.incidents i SET topic=p.data->>'thread',
 sorted_at=coalesce(i.data->>'resolvedAt',i.data->>'created')::timestamptz
 FROM ensemble.posts p WHERE p.tenant=i.tenant AND p.space=i.space AND p.id=i.data->>'source';
ALTER TABLE ensemble.incidents
 ALTER COLUMN topic SET NOT NULL, ALTER COLUMN sorted_at SET NOT NULL,
 ADD FOREIGN KEY (tenant,space,topic) REFERENCES ensemble.threads;
UPDATE ensemble.threads th SET open_cases=c.pending,closed_cases=c.done FROM (
 SELECT tenant,space,topic,count(*) FILTER (WHERE state='open') AS pending,
  count(*) FILTER (WHERE state='closed') AS done
 FROM ensemble.incidents GROUP BY tenant,space,topic
) c WHERE (th.tenant,th.space,th.id)=(c.tenant,c.space,c.topic);
CREATE UNIQUE INDEX one_active_report ON ensemble.incidents(reported_source,category,tenant,space)
 WHERE state='open' AND category IS NOT NULL;
CREATE INDEX incident_order ON ensemble.incidents(state,tenant,space,sorted_at,id);
CREATE INDEX incident_topic_page ON ensemble.incidents(topic,tenant,space,state,sorted_at,id);
CREATE INDEX unresolved_holds ON ensemble.incidents(tenant,space) WHERE state='open' AND affects_work;
CREATE INDEX case_totals ON ensemble.threads(tenant,space,id) WHERE open_cases>0 OR closed_cases>0;

CREATE FUNCTION ensemble.case_index() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, ensemble AS $$
BEGIN
 IF TG_OP='INSERT' THEN
   SELECT p.data->>'thread' INTO STRICT NEW.topic FROM ensemble.posts p
     WHERE (p.tenant,p.space,p.id)=(NEW.tenant,NEW.space,NEW.data->>'source');
 ELSE
   IF (OLD.tenant,OLD.space,OLD.id,OLD.data->>'source',OLD.data->>'created')
      IS DISTINCT FROM (NEW.tenant,NEW.space,NEW.id,NEW.data->>'source',NEW.data->>'created')
      OR OLD.state='closed' THEN
     RAISE EXCEPTION 'Immutable incident record';
   END IF;
   NEW.topic := OLD.topic;
 END IF;
 NEW.sorted_at := coalesce(NEW.data->>'resolvedAt',NEW.data->>'created')::timestamptz;
 RETURN NEW;
END $$;
CREATE TRIGGER case_index BEFORE INSERT OR UPDATE ON ensemble.incidents
 FOR EACH ROW EXECUTE FUNCTION ensemble.case_index();

-- The counter update runs only after a successful insert or transition.
-- An INSERT ... ON CONFLICT DO UPDATE must not count an opening twice.
CREATE FUNCTION ensemble.count_cases() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, ensemble AS $$
BEGIN
 UPDATE ensemble.threads t SET open_cases=t.open_cases+d.opened, closed_cases=t.closed_cases+d.closed
 FROM (SELECT tenant,space,topic,count(*) FILTER(WHERE state='open') AS opened,
       count(*) FILTER(WHERE state='closed') AS closed
       FROM added GROUP BY tenant,space,topic) d
 WHERE (t.tenant,t.space,t.id)=(d.tenant,d.space,d.topic);
 RETURN NULL;
END $$;
CREATE FUNCTION ensemble.count_resolutions() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, ensemble AS $$
BEGIN
 -- Only open cases can change. Topic and source are immutable.
 UPDATE ensemble.threads t SET open_cases=t.open_cases-d.closed,closed_cases=t.closed_cases+d.closed
 FROM (SELECT tenant,space,topic,count(*) AS closed FROM written
       WHERE state='closed' GROUP BY tenant,space,topic) d
 WHERE (t.tenant,t.space,t.id)=(d.tenant,d.space,d.topic);
 RETURN NULL;
END $$;
CREATE TRIGGER count_cases AFTER INSERT ON ensemble.incidents
 REFERENCING NEW TABLE AS added FOR EACH STATEMENT EXECUTE FUNCTION ensemble.count_cases();
CREATE TRIGGER count_resolutions AFTER UPDATE ON ensemble.incidents
 REFERENCING NEW TABLE AS written FOR EACH STATEMENT EXECUTE FUNCTION ensemble.count_resolutions();
ALTER TABLE ensemble.reviews FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.posts FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.threads FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.incidents FORCE ROW LEVEL SECURITY;
