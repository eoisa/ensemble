-- The forum displays the number of accepted posts, including messages
-- withheld for review. Avoid recounting long histories for every viewer.
ALTER TABLE ensemble.threads NO FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.posts NO FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.threads ADD COLUMN post_count bigint NOT NULL DEFAULT 0 CHECK(post_count>=0);
UPDATE ensemble.threads th SET post_count=p.total FROM (
  SELECT tenant,space,topic_id,count(*) AS total FROM ensemble.posts GROUP BY tenant,space,topic_id
) p WHERE (th.tenant,th.space,th.id)=(p.tenant,p.space,p.topic_id);
ALTER TABLE ensemble.posts FORCE ROW LEVEL SECURITY;
ALTER TABLE ensemble.threads FORCE ROW LEVEL SECURITY;

-- A post cannot move to another thread. Only actual inserts or removals
-- count. Promotions, holds and retried commands leave the total unchanged.
CREATE FUNCTION ensemble.count_posts() RETURNS trigger LANGUAGE plpgsql
 SET search_path = pg_catalog, ensemble AS $$
BEGIN
 UPDATE ensemble.threads t SET post_count=t.post_count+CASE WHEN TG_OP='DELETE' THEN -p.total ELSE p.total END
 FROM (SELECT tenant,space,topic_id,count(*) AS total FROM modified GROUP BY tenant,space,topic_id) p
 WHERE (t.tenant,t.space,t.id)=(p.tenant,p.space,p.topic_id);
 RETURN NULL;
END $$;
CREATE TRIGGER count_posts_insert AFTER INSERT ON ensemble.posts
 REFERENCING NEW TABLE AS modified FOR EACH STATEMENT EXECUTE FUNCTION ensemble.count_posts();
CREATE TRIGGER count_posts_delete AFTER DELETE ON ensemble.posts
 REFERENCING OLD TABLE AS modified FOR EACH STATEMENT EXECUTE FUNCTION ensemble.count_posts();
