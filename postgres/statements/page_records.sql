--| tier: standard
-- One page of a stream's records after a cursor, up to the position its read fixed, in order.
SELECT position, kind, version, payload
FROM harness_record
WHERE stream = {{stream}} AND position > {{after}} AND position <= {{until}}
ORDER BY position
FETCH FIRST {{size}} ROWS ONLY
