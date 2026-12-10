--| tier: standard
--| transaction: required
-- Moves a stream from the position an append expects to the one it reaches. It changes no row
-- when the stream is missing or at another position, and a concurrent append's claim waits on
-- the row's lock, then changes no row once the first commits.
UPDATE harness_stream
SET position = {{position}}
WHERE name = {{stream}} AND position = {{at}}
