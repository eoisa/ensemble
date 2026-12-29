-- Work selection must stay bounded under forced RLS even before ANALYZE.
-- Keep JSON documents canonical. Derive fields needed for indexed ordering
-- and parent readiness so no caller maintains a second mutable copy.
DROP INDEX isa.queued_tasks;
DROP INDEX isa.expiring_leases;
DROP INDEX isa.task_page;
DROP INDEX isa.task_state_page;
DROP INDEX isa.task_children;
ALTER TABLE isa.tasks
 ADD COLUMN task_revision int GENERATED ALWAYS AS ((data->>'revision')::int) STORED,
 ADD COLUMN worker_state text GENERATED ALWAYS AS (data->>'state') STORED,
 ADD COLUMN parent_id text GENERATED ALWAYS AS (data->>'parent') STORED,
 ADD COLUMN verifier boolean GENERATED ALWAYS AS ((data->>'role')='verifier') STORED;
CREATE INDEX queued_tasks ON isa.tasks(tenant,space,mission,task_revision,verifier DESC,ready_at,id)
 WHERE worker_state='ready';
CREATE INDEX expiring_leases ON isa.tasks(tenant,space,mission,lease_end)
 WHERE worker_state='running';
CREATE INDEX task_page ON isa.tasks(tenant,space,mission,task_revision,assigned_at,id);
CREATE INDEX task_state_page ON isa.tasks(tenant,space,mission,task_revision,worker_state,assigned_at,id);
CREATE INDEX task_children ON isa.tasks(tenant,space,mission,parent_id,assigned_at DESC,id);
DROP INDEX isa.artifact_page;
DROP INDEX isa.recent_evidence;
ALTER TABLE isa.artifacts
 ADD COLUMN evidence_revision int GENERATED ALWAYS AS ((data->>'revision')::int) STORED,
 ADD COLUMN is_proof boolean GENERATED ALWAYS AS ((data->>'kind') IN ('patch','verdict')) STORED;
CREATE INDEX artifact_page ON isa.artifacts(tenant,space,mission,evidence_revision,logged_at DESC,id DESC);
CREATE INDEX recent_evidence ON isa.artifacts(tenant,space,mission,evidence_revision,is_proof DESC,logged_at DESC,id);
DROP INDEX isa.expense_priority;
ALTER TABLE isa.expenses
 ADD COLUMN unresolved boolean GENERATED ALWAYS AS ((data->>'state')='unknown') STORED;
CREATE INDEX expense_priority ON isa.expenses(tenant,space,mission,unresolved DESC,reserved_at DESC,id DESC);
