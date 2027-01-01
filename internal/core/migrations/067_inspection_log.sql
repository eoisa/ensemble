-- Separate predicates let a missing reader entry skip long stretches of
-- thread inspections. Neither key carries free text, cases or grants.
CREATE INDEX workspace_inspections ON ensemble.events(tenant,space,seq DESC)
 WHERE mission='' AND data ? 'private' AND data->>'kind'='private.inspected';
CREATE INDEX inspection_log_readers ON ensemble.events(tenant,space,seq DESC)
 WHERE mission='' AND data ? 'private' AND data->>'kind'='private.log_read';
