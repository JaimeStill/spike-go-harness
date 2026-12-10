--| tier: standard
--| transaction: required
-- Creates the row of a new stream at the position its first append reaches. A stream that
-- exists fails it as a unique violation of harness_pk_stream, and so does one created by a
-- concurrent append that commits first.
INSERT INTO harness_stream (name, position)
VALUES ({{stream}}, {{position}})
