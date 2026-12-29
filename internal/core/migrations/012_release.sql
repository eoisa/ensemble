-- Check the exact submission without scanning all the team's findings.
CREATE INDEX candidate_artifacts ON isa.artifacts(tenant,space,mission,((data->>'revision')::int),id)
 WHERE data->>'kind'='patch';
CREATE INDEX candidate_verdict ON isa.artifacts(tenant,space,mission,(data->>'verifies'))
 WHERE data->>'kind'='verdict';
CREATE INDEX lead_result ON isa.tasks(tenant,space,mission,((data->>'revision')::int))
 WHERE data->>'role'='lead';
CREATE INDEX reviewer_private_events ON isa.events(tenant,space,(data->>'actor'),seq)
 WHERE public_seq IS NULL;
CREATE INDEX unresolved_charge ON isa.expenses(tenant,space,mission) WHERE data->>'state'='unknown';
