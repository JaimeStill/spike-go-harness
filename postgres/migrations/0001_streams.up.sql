-- The streams and their records. A stream's row holds its name and its position, the count of
-- its records, and exists while the stream holds a record: an append claims its expected
-- position on the row, and a delete removes the row and, through the cascading foreign key, its
-- records. Names compare in byte order under the "C" collation, the order List's range reads.
-- A payload is json, which keeps its text as appended, \u0000 included, where jsonb refuses it.
CREATE TABLE harness_stream (
  name text COLLATE "C" NOT NULL,
  position bigint NOT NULL,
  CONSTRAINT harness_pk_stream PRIMARY KEY (name)
);

CREATE TABLE harness_record (
  stream text COLLATE "C" NOT NULL,
  position bigint NOT NULL,
  kind text NOT NULL,
  version bigint NOT NULL,
  payload json NOT NULL,
  CONSTRAINT harness_pk_record PRIMARY KEY (stream, position),
  CONSTRAINT harness_fk_record_stream FOREIGN KEY (stream) REFERENCES harness_stream (name) ON DELETE CASCADE
);
