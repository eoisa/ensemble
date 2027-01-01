-- Under a custom plan, a mission with only a few live assignments can
-- use the broad task-state page and discard its full accepted history.
-- Prefer the complete ordering in revocable_tasks for this function only.
ALTER FUNCTION ensemble.fence_work(text,text,text,integer,boolean)
 SET enable_incremental_sort = off;
