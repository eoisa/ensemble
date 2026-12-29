CREATE INDEX exposure_mission ON isa.exposures(tenant,space,(data->>'mission'),(data->>'revision'));
CREATE INDEX exposure_sources ON isa.exposures USING gin ((data->'sources'));
