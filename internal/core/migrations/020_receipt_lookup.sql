-- When a new installation grows before ANALYZE, a cached plan can use a
-- secondary index matching just (tenant,space) to resolve one attempt. A
-- model start checks both parent rows. Leave the primary key as the only
-- unconditional index beginning with the scope, and put the distinguishing
-- key of each secondary lookup first. Preserve every scoped uniqueness rule.
DROP INDEX isa.exposure_mission;
CREATE INDEX exposure_mission ON isa.exposures((data->>'mission'),tenant,space,(data->>'revision'));

DROP INDEX isa.expenses_by_mission;
DROP INDEX isa.expense_page;
DROP INDEX isa.expense_priority;
DROP INDEX isa.account_window;
DROP INDEX isa.single_worker;
ALTER TABLE isa.expenses ADD COLUMN quota_account text
 GENERATED ALWAYS AS (data->>'account') STORED;
CREATE UNIQUE INDEX single_worker ON isa.expenses((data->>'attempt'),tenant,space);
CREATE INDEX account_window ON isa.expenses(quota_account,tenant,space,reserved_at);
CREATE INDEX expenses_by_mission ON isa.expenses(mission,tenant,space,(data->>'state'));
CREATE INDEX expense_priority ON isa.expenses(mission,tenant,space,unresolved DESC,reserved_at DESC,id DESC);
