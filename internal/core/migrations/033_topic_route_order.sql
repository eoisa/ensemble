-- Constrain a per-topic index to lookups that name a topic. With stale
-- statistics, a generic workspace feed could otherwise scan every topic
-- containing an eligible route and sort its matches before taking six.
DROP INDEX ensemble.active_topic_routes;
CREATE INDEX active_topic_routes ON ensemble.posts
 (topic_id,board_route,tenant,space,accepted_at DESC,id DESC)
 WHERE board_route IS NOT NULL AND topic_id IS NOT NULL;
