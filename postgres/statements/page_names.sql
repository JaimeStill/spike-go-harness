--| tier: standard
-- One page of the names from prefix up to bound, after a cursor, in byte order. bound is prefix
-- followed by a byte above every byte of the name alphabet, so a name falls in the range exactly
-- when it starts with prefix, matched on bytes, with no pattern characters.
SELECT name
FROM harness_stream
WHERE name >= {{prefix}} AND name < {{bound}} AND name > {{after}}
ORDER BY name
FETCH FIRST {{size}} ROWS ONLY
