-- The forum displays the number of accepted posts, including messages
-- withheld for review. Avoid recounting long histories for every viewer.
ALTER TABLE isa.threads NO FORCE ROW LEVEL SECURITY;
ALTER TABLE isa.posts NO FORCE ROW LEVEL SECURITY;
ALTER TABLE isa.threads ADD COLUMN post_count bigint NOT NULL DEFAULT 0 CHECK(post_count>=0);
UPDATE isa.threads th SET post_count=p.total FROM (
  SELECT tenant,space,topic_id,count(*) AS total FROM isa.posts GROUP BY tenant,space,topic_id
) p WHERE (th.tenant,th.space,th.id)=(p.tenant,p.space,p.topic_id);
ALTER TABLE isa.posts FORCE ROW LEVEL SECURITY;
ALTER TABLE isa.threads FORCE ROW LEVEL SECURITY;

-- A post cannot move to another thread. Only actual inserts or removals
-- count. Promotions, holds and retried commands leave the total unchanged.
CREATE FUNCTION isa.count_posts() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, isa AS $$
BEGIN
 UPDATE isa.threads t SET post_count=t.post_count+CASE WHEN TG_OP='DELETE' THEN -p.total ELSE p.total END
 FROM (SELECT tenant,space,topic_id,count(*) AS total FROM modified GROUP BY tenant,space,topic_id) p
 WHERE (t.tenant,t.space,t.id)=(p.tenant,p.space,p.topic_id);
 RETURN NULL;
END $$;
CREATE TRIGGER count_posts_insert AFTER INSERT ON isa.posts
 REFERENCING NEW TABLE AS modified FOR EACH STATEMENT EXECUTE FUNCTION isa.count_posts();
CREATE TRIGGER count_posts_delete AFTER DELETE ON isa.posts
 REFERENCING OLD TABLE AS modified FOR EACH STATEMENT EXECUTE FUNCTION isa.count_posts();
