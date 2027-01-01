CREATE INDEX exposure_mission ON ensemble.exposures(tenant,space,(data->>'mission'),(data->>'revision'));
CREATE INDEX exposure_sources ON ensemble.exposures USING gin ((data->'sources'));
