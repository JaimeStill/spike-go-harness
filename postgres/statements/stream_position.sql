--| tier: standard
-- The stream's position, the count of its records; a missing stream yields no row.
SELECT position
FROM harness_stream
WHERE name = {{stream}}
