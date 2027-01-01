-- Assignment order on a capacity trace is the stable task identifier.
-- Its keyset is independent of task dates, state and parent hierarchy.
CREATE INDEX assignment_history ON ensemble.tasks(mission,task_revision,tenant,space,id);
