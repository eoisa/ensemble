-- Used by the scheduler, publisher and check-in demand summary.
CREATE INDEX active_task_missions ON isa.missions(tenant,space,id)
 WHERE data->>'state'='running';
CREATE INDEX active_release_missions ON isa.missions(tenant,space,id)
 WHERE data->>'state'='publishing';
