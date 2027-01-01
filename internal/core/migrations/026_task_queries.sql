-- The old untyped state index competes with the typed queue and child
-- indexes on a cold database. All runtime task queries use the latter.
DROP INDEX ensemble.tasks_by_mission;
