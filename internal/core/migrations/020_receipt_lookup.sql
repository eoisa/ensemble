-- When a new installation grows before ANALYZE, a cached plan can use a
-- secondary index matching just (tenant,space) to resolve one attempt. A
-- model start checks both parent rows. Leave the primary key as the only
-- unconditional index beginning with the scope, and put the distinguishing
-- key of each secondary lookup first. Preserve every scoped uniqueness rule.
DROP INDEX ensemble.exposure_mission;
CREATE INDEX exposure_mission ON ensemble.exposures((data->>'mission'),tenant,space,(data->>'revision'));

DROP INDEX ensemble.expenses_by_mission;
DROP INDEX ensemble.expense_page;
DROP INDEX ensemble.expense_priority;
DROP INDEX ensemble.account_window;
DROP INDEX ensemble.single_worker;
ALTER TABLE ensemble.expenses ADD COLUMN quota_account text
 GENERATED ALWAYS AS (data->>'account') STORED;
CREATE UNIQUE INDEX single_worker ON ensemble.expenses((data->>'attempt'),tenant,space);
CREATE INDEX account_window ON ensemble.expenses(quota_account,tenant,space,reserved_at);
CREATE INDEX expenses_by_mission ON ensemble.expenses(mission,tenant,space,(data->>'state'));
CREATE INDEX expense_priority ON ensemble.expenses(mission,tenant,space,unresolved DESC,reserved_at DESC,id DESC);
