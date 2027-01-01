-- A reference never grants access. All lookups still require the active
-- customer and workspace. Bound the text key even for historical rows.
CREATE INDEX delivery_reference ON ensemble.effects (tenant,space,left(data->>'reference',512))
 WHERE data ? 'reference';

-- A new CI round can reuse the same four rows with no reference yet.
-- Keep earlier confirmed links discoverable without copying customer data
-- into a second relation with a separate access or retention lifecycle.
CREATE INDEX delivery_repairs ON ensemble.missions USING gin ((data->'repairs') jsonb_path_ops)
 WHERE data ? 'repairs';
