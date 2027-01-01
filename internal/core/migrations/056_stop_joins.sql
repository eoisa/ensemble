-- An underestimated workspace can have thousands of held attempts
-- despite a one-row estimate. Replaying a materialized copy of the
-- entire ordered range once per attempt makes a pause quadratic.
-- Keep the preference local to this function. The ranges, row locks,
-- caller-rights checks and transition tables introduced in 046 stay.
ALTER FUNCTION ensemble.fence_work(text,text,text,integer,boolean)
 SET enable_material = off;
