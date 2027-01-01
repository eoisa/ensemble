-- Keep personal outcomes independent of the number of tasks, tool calls
-- and check-ins in a mission. Only public, service-selected event kinds.
CREATE INDEX outcome_steps ON ensemble.events(tenant,space,mission,seq DESC)
 WHERE public_seq IS NOT NULL AND data->>'kind' IN
 ('mission.delivered','conversation.steer','conversation.clarification',
  'mission.resumed','mission.blocked','decision.approved','decision.rejected');
