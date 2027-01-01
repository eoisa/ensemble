-- An original group always stores all cases. A matrix job instead stores
-- a bound range. Only the authenticated checker expands its approved table.
ALTER TABLE ensemble.corpus_jobs
 DROP CONSTRAINT corpus_jobs_examples_check,
 DROP CONSTRAINT corpus_jobs_check,
 ADD CONSTRAINT corpus_jobs_shape CHECK ((
   (examples BETWEEN 2 AND 96 AND NOT data?'matrix'
     AND data ?& ARRAY['cases','function','path'] AND jsonb_typeof(data->'cases')='array'
     AND jsonb_array_length(data->'cases')=examples)
   OR (examples BETWEEN 2 AND 4000000 AND NOT data?'cases'
     AND data ?& ARRAY['matrix','number','first','count']
     AND jsonb_typeof(data->'matrix')='string'
     AND jsonb_typeof(data->'number')='number' AND jsonb_typeof(data->'first')='number'
     AND jsonb_typeof(data->'count')='number'
     AND data->>'matrix' ~ '^[0-9a-f]{64}$' AND (data->>'number')::int=ordinal
     AND (data->>'first')::bigint>=0 AND (data->>'count')::int=examples)
 ) IS TRUE);
ALTER TABLE ensemble.corpus_grades
 DROP CONSTRAINT corpus_grades_check,
 ADD CONSTRAINT corpus_grades_shape CHECK ((
   data ?& ARRAY['number','count','passed','digest','checker']
   AND jsonb_typeof(data->'number')='number' AND jsonb_typeof(data->'count')='number'
   AND jsonb_typeof(data->'passed')='number'
   AND (data->>'number')::int=ordinal
   AND (data->>'count')::int BETWEEN 2 AND 4000000
   AND (data->>'passed')::int BETWEEN 0 AND (data->>'count')::int
   AND data->>'digest' ~ '^[0-9a-f]{64}$' AND data->>'checker' ~ '^[0-9a-f]{64}$'
 ) IS TRUE);
