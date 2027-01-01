-- Materialize only the identifier of a metered response. The ASCII allowlist
-- makes the text-to-bytea cast exact and excludes operator notes, whitespace,
-- backslashes and all other bytea escape syntax. Omit local and tool rows.
ALTER TABLE ensemble.expenses ADD COLUMN response_digest bytea
 GENERATED ALWAYS AS (CASE WHEN data->>'state'='settled'
      AND (data->>'provider' LIKE 'openai/%' OR data->>'provider' LIKE 'anthropic/%')
      AND data->>'input' IS NOT NULL AND data->>'input'<>'0'
      AND data->>'charged' IS NOT NULL AND data->>'charged'<>'0'
      AND (data->>'reference') COLLATE "C" ~ '^[A-Za-z0-9][A-Za-z0-9_.-]{0,95}$'
      THEN pg_catalog.sha256((data->>'reference')::bytea) END) STORED;
-- Put the exact match first. The partial index is never a substitute for
-- a tenant filter and preserves every independent attempt on a duplicate.
CREATE INDEX expense_response ON ensemble.expenses(response_digest,tenant,space,id)
 WHERE response_digest IS NOT NULL;
