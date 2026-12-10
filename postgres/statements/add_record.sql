--| tier: standard
--| transaction: required
-- Stores one record of an append, in the transaction that claimed its stream's position.
INSERT INTO harness_record (stream, position, kind, version, payload)
VALUES ({{stream}}, {{position}}, {{kind}}, {{version}}, {{payload}})
