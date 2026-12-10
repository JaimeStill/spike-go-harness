--| tier: standard
-- Deletes a stream's row and, through the cascading foreign key, its records. A missing stream
-- changes no row.
DELETE FROM harness_stream
WHERE name = {{stream}}
