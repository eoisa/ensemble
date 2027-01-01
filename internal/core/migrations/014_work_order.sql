-- Work selection must stay bounded under forced RLS even before ANALYZE.
-- Keep JSON documents canonical. Derive fields needed for indexed ordering
-- and parent readiness so no caller maintains a second mutable copy.
DROP INDEX ensemble.queued_tasks;
DROP INDEX ensemble.expiring_leases;
DROP INDEX ensemble.task_page;
DROP INDEX ensemble.task_state_page;
DROP INDEX ensemble.task_children;
ALTER TABLE ensemble.tasks
 ADD COLUMN task_revision int GENERATED ALWAYS AS ((data->>'revision')::int) STORED,
 ADD COLUMN worker_state text GENERATED ALWAYS AS (data->>'state') STORED,
 ADD COLUMN parent_id text GENERATED ALWAYS AS (data->>'parent') STORED,
 ADD COLUMN verifier boolean GENERATED ALWAYS AS ((data->>'role')='verifier') STORED;
CREATE INDEX queued_tasks ON ensemble.tasks(tenant,space,mission,task_revision,verifier DESC,ready_at,id)
 WHERE worker_state='ready';
CREATE INDEX expiring_leases ON ensemble.tasks(tenant,space,mission,lease_end)
 WHERE worker_state='running';
CREATE INDEX task_page ON ensemble.tasks(tenant,space,mission,task_revision,assigned_at,id);
CREATE INDEX task_state_page ON ensemble.tasks(tenant,space,mission,task_revision,worker_state,assigned_at,id);
CREATE INDEX task_children ON ensemble.tasks(tenant,space,mission,parent_id,assigned_at DESC,id);
DROP INDEX ensemble.artifact_page;
DROP INDEX ensemble.recent_evidence;
ALTER TABLE ensemble.artifacts
 ADD COLUMN evidence_revision int GENERATED ALWAYS AS ((data->>'revision')::int) STORED,
 ADD COLUMN is_proof boolean GENERATED ALWAYS AS ((data->>'kind') IN ('patch','verdict')) STORED;
CREATE INDEX artifact_page ON ensemble.artifacts(tenant,space,mission,evidence_revision,logged_at DESC,id DESC);
CREATE INDEX recent_evidence ON ensemble.artifacts(tenant,space,mission,evidence_revision,is_proof DESC,logged_at DESC,id);
DROP INDEX ensemble.expense_priority;
ALTER TABLE ensemble.expenses
 ADD COLUMN unresolved boolean GENERATED ALWAYS AS ((data->>'state')='unknown') STORED;
CREATE INDEX expense_priority ON ensemble.expenses(tenant,space,mission,unresolved DESC,reserved_at DESC,id DESC);
