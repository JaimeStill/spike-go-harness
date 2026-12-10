# Store measurement

This page is the rest of evidence item 6: what the JSONL and PostgreSQL stream backends cost, per
append, on resume, after a crash, under concurrent writers, and as sessions grow. It records one
run of `mise run measure`, with each cost beside its cause in the code, and says what isn't shown.
[Sessions](sessions.md) describes the backends and the contract they share, and
[Durability](durability.md#the-appends-each-turn-makes) the appends a turn takes. The suite is
[storetest's benchmarks](../storetest/bench.go), which
[store/jsonl](../store/jsonl/test/bench_test.go) and [postgres](../postgres/test/bench_test.go)
run.

Every number here comes from that run. No model call was made for it, and no `agent` or `session`
code ran: the suite appends and reads records as a session stores them.

## The recorded run

| Recorded | |
|---|---|
| Date | 2026-12-10 |
| Machine | Intel Core Ultra 9 185H, 22 threads, 30 GB RAM; Linux 7.3.6-17-omarchy |
| Versions | Go 1.27.5; PostgreSQL 19.0 (`postgres:19.0-alpine`, its default configuration); Docker 29.10.1, Compose 5.8.1 |
| JSONL's storage | A fresh directory on btrfs under `.measure/` |
| PostgreSQL's storage | A Docker named volume, reached over loopback |
| Pool | 25 open and 25 idle connections |
| Samples | `-count=6` for each backend |
| Wall-clock | 36 min |
| Peak storage | About 32 MB for JSONL and 183 MB for PostgreSQL, all removed after the run |

## The workload

Each stream is a session as the session package stores it: a header, then turns. A turn is a
question answered by two tool calls that both run, so it takes 1 + 2n appends at n = 2: the input,
the reply with its two calls, and a tool start and an output for each call. Its 6 appends hold 8
records.

Every axis runs on that layout, the durability layout, and on the layout before
[durability](durability.md), which appends the turn's 8 records at once. The tables give the
durability layout, and the one-append layout where the contrast is the finding.

The payloads are the records of a session in [storetest/session.jsonl](../storetest/session.jsonl),
which the walk-through stored with `crash safe` and `continue`: 2,151 bytes a turn. No recorded lab
session was on disk, so these stand in for one, and a lab recording replaces the file without a
code change.

## Running it again

```sh
mise run measure
```

It needs Docker and takes about 36 minutes. It refuses to start while any container, volume, or
network of its Compose project, `spike-go-harness-measure`, is left, naming each and removing none.
It starts its own PostgreSQL on `POSTGRES_PORT` (5447 by default), runs each backend six times, and
prints each backend's benchstat summary and their comparison. Whether it passes or fails, it removes
the PostgreSQL service, its volume and network, the JSONL directory, and the raw output, then fails
naming any it finds left. It leaves nothing behind but the images.

## Reading the numbers

Each figure is benchstat's median of six samples, and its ± the confidence interval around it. A
percentage is PostgreSQL against JSONL, and every one shown has p = 0.002 unless the table says
otherwise. With six samples a side, 0.002 is the smallest p there is: every PostgreSQL sample was
on the same side of every JSONL sample. `~` marks a difference benchstat couldn't tell from noise.

Some rows are wide. PostgreSQL's Append at 1,000 turns is 986 µs ± 112%, and JSONL's torn appends
reach ± 155%: one or two samples sit far from the rest. A wide row's median says less than a
narrow one's, so the page reads no cost from a wide row alone. A wide row's p = 0.002 still holds,
since no sample crossed to the other side.

## Append latency

A turn's appends to a stream that already holds 10, 100, or 1,000 turns:

| Stream holds | JSONL, per append | PostgreSQL, per append | vs JSONL | A turn: JSONL | A turn: PostgreSQL |
|---|---|---|---|---|---|
| 10 turns | 636 µs ± 9% | 999 µs ± 5% | +57% | 3.82 ms ± 9% | 6.00 ms ± 5% |
| 100 turns | 784 µs ± 21% | 989 µs ± 4% | +26% | 4.70 ms ± 21% | 5.93 ms ± 4% |
| 1,000 turns | 678 µs ± 9% | 986 µs ± 112% | +45% | 4.07 ms ± 9% | 5.92 ms ± 112% |

- **Neither grows with the stream.** JSONL reads only the file's end: it finds the last whole line
  and parses the position that ends it, then writes the line and syncs the file
  ([`streams.append`](../store/jsonl/streams.go), [`positionAt`](../store/jsonl/batch.go)).
  PostgreSQL claims the expected position on the stream's row
  ([claim_stream.sql](../postgres/statements/claim_stream.sql)).
- **JSONL's append is a file sync.** Each one ends in `(*os.File).Sync` before it returns.
- **PostgreSQL's append is a transaction of 3 + r round trips** for r records: the begin, the
  claim, one insert per record ([add_record.sql](../postgres/statements/add_record.sql)), and the
  commit, which waits on the write-ahead log under the default configuration
  ([`Streams.append`](../postgres/streams.go)). The durability layout's turn is 26 round trips in
  6 transactions; the one-append layout's is 11 in 1.

The one-append layout costs a turn far less. The Append axis's one-append rows for JSONL are too
wide to read (± 49% to ± 93%), and benchstat finds no difference from PostgreSQL's at 10 and 100
turns (`~`), and +67% at 1,000. The table takes the contrast from Concurrency's single writer, which
makes the same appends on a fresh stream:

| One writer, a turn | Durability layout | One append | Ratio |
|---|---|---|---|
| JSONL | 3.76 ms ± 5% | 691 µs ± 7% | 5.4 × |
| PostgreSQL | 5.71 ms ± 5% | 1.40 ms ± 5% | 4.1 × |

## Resume cost

A read of a stream from its start (full), and after its last position (tail):

| Stream holds | Records | Full: JSONL | Full: PostgreSQL | vs JSONL | Tail: JSONL | Tail: PostgreSQL | vs JSONL |
|---|---|---|---|---|---|---|---|
| 10 turns | 81 | 124 µs ± 3% | 192 µs ± 6% | +55% | 9.09 µs ± 4% | 49.8 µs ± 4% | +448% |
| 100 turns | 801 | 1.27 ms ± 17% | 1.06 ms ± 1% | −16% (p = 0.026) | 12.4 µs ± 9% | 51.9 µs ± 17% | +320% |
| 1,000 turns | 8,001 | 10.6 ms ± 5% | 9.55 ms ± 3% | −10% | 10.6 µs ± 5% | 51.6 µs ± 11% | +385% |

- **A full read grows with the records,** about 1.2 to 1.3 µs each at 1,000 turns, on both.
- **JSONL decodes from the file's start.** Each line is unmarshalled and every record validated
  ([`batches`](../store/jsonl/streams.go), [`decodeBatch`](../store/jsonl/batch.go)), and records
  at or before the read's position are skipped after they are decoded. A read after a position
  short of the end therefore costs a full read, from the code; the suite times only the two ends.
  On the one-append layout, with a sixth of the lines, JSONL's full read is faster than
  PostgreSQL's at every size: 109 µs, 922 µs, and 9.25 ms, against 189 µs, 1.03 ms, and 9.61 ms
  (+73%, +11%, and +3.9% at p = 0.041).
- **PostgreSQL's read is a query for the stream's position, then pages of 256 records**
  ([stream_position.sql](../postgres/statements/stream_position.sql),
  [page_records.sql](../postgres/statements/page_records.sql)): 2, 5, and 33 queries at 81, 801,
  and 8,001 records. The pages show no cost the numbers can separate: PostgreSQL's full read is
  the faster one from 100 turns on.
- **A tail read costs neither backend the stream's size.** JSONL opens the file, takes a shared
  lock, and reads the position at its end, then stops (`streams.Read`). PostgreSQL's is the
  position query alone, one round trip, which is the 40 µs it costs over JSONL.

## Crash recovery

Listing every stream under a prefix and reading each in full, as finding unfinished sessions does,
over sessions of 10 turns, 81 records each:

| Sessions | JSONL | PostgreSQL | vs JSONL | One append: JSONL | One append: PostgreSQL | vs JSONL |
|---|---|---|---|---|---|---|
| 1 | 154 µs ± 2% | 241 µs ± 2% | +56% | 146 µs ± 2% | 251 µs ± 2% | +72% |
| 100 | 14.4 ms ± 7% | 24.0 ms ± 7% | +67% | 12.8 ms ± 2% | 22.8 ms ± 5% | +78% |
| 1,000 | 172 ms ± 37% | 247 ms ± 4% | +44% | 144 ms ± 10% | 267 ms ± 7% | +86% |

- **Recovery grows with every session stored,** finished or not: 140 to 170 µs a session on
  JSONL and 240 to 270 µs on PostgreSQL. Each session is a full read, so a longer one costs more,
  as Resume's full reads do.
- **JSONL opens each file twice.** `List` opens every file, locks it, and finds its last whole line
  to skip an empty one (`streams.exists`), and the read opens it again and decodes it from the
  start.
- **PostgreSQL makes two queries a session,** the position and one page, after `List`'s pages of
  256 names ([page_names.sql](../postgres/statements/page_names.sql)).

## Concurrency

1, 4, 16, and 64 writers at once, each appending turns to its own stream:

| Writers | Turns/s: JSONL | Turns/s: PostgreSQL | vs JSONL | Per append: JSONL | Per append: PostgreSQL |
|---|---|---|---|---|---|
| 1 | 266 ± 5% | 175 ± 5% | −34% | 626 µs ± 5% | 951 µs ± 5% |
| 4 | 592 ± 3% | 464 ± 1% | −22% | 1.12 ms ± 3% | 1.43 ms ± 1% |
| 16 | 1,845 ± 6% | 1,518 ± 4% | −18% | 1.44 ms ± 6% | 1.75 ms ± 4% |
| 64 | 2,763 ± 12% | 1,968 ± 4% | −29% | 3.84 ms ± 11% | 5.38 ms ± 4% |

On the one-append layout:

| Writers | Turns/s: JSONL | Turns/s: PostgreSQL | vs JSONL | Per append: JSONL | Per append: PostgreSQL |
|---|---|---|---|---|---|
| 1 | 1,448 ± 6% | 712 ± 5% | −51% | 691 µs ± 7% | 1.40 ms ± 5% |
| 4 | 3,366 ± 3% | 1,907 ± 9% | −43% | 1.19 ms ± 3% | 2.10 ms ± 10% |
| 16 | 9,047 ± 12% | 4,787 ± 7% | −47% | 1.77 ms ± 10% | 3.34 ms ± 7% |
| 64 | 12,262 ± 5% | 5,006 ± 9% | −59% | 5.21 ms ± 5% | 12.7 ms ± 10% |

- **Both scale with writers on their own streams,** from 1 to 64 by 10.4 × on JSONL and 11.2 × on
  PostgreSQL on the durability layout, while each append takes longer.
- **JSONL's writers share no lock.** Each append locks its own file alone, and only creating or
  removing a file takes the directory's lock ([directory.go](../store/jsonl/directory.go)), so the
  store's code shows no cause for the rise in each append's time.
- **PostgreSQL's 64 writers share 25 connections.** An append holds one for its transaction, and
  its time includes waiting for one. On the one-append layout, PostgreSQL's throughput gains 5%
  from 16 writers to 64 while each append's time nearly quadruples.

## Growth

Bytes stored per session, beside the bytes of its payloads alone:

| Turns | Payloads | JSONL | PostgreSQL | vs JSONL | Writing it: JSONL | Writing it: PostgreSQL |
|---|---|---|---|---|---|---|
| 10 | 21.0 KiB | 26.5 KiB | 43.6 KiB | +64% | 35.9 ms ± 2% | 61.8 ms ± 5% |
| 100 | 210 KiB | 265 KiB | 396 KiB | +49% | 372 ms ± 5% | 600 ms ± 3% |
| 1,000 | 2.05 MiB | 2.60 MiB | 3.62 MiB | +39% | 3.88 s ± 2% | 5.98 s ± 6% |

Every size is ± 1% or less.

- **JSONL stores 1.27 × its payloads, and 1.20 × on the one-append layout.** Each record carries
  its kind and version, and each line wraps its records with the position it reaches
  ([`encodeBatch`](../store/jsonl/batch.go)), so more lines cost more. The figure is the files'
  sizes, not the disk blocks they take.
- **PostgreSQL stores 1.77 × its payloads at 1,000 turns, on either layout, and 2.08 × at 10.**
  Each record is a row of `harness_record` that repeats the stream's name, and the primary key's
  index on name and position holds it again
  ([0001_streams.up.sql](../postgres/migrations/0001_streams.up.sql)). The figure is
  `pg_total_relation_size` of both tables, their indexes included.

## JSONL's torn tail

The first append after a torn last line, which a process killed mid-append leaves, against one
after a whole line:

| Stream holds | After a whole line | After a torn line |
|---|---|---|
| 10 turns | 625 µs ± 12% | 1.49 ms ± 3% |
| 100 turns | 628 µs ± 20% | 2.27 ms ± 155% |
| 1,000 turns | 3.15 ms ± 12% | 5.06 ms ± 67% |

- **The tear costs the next append a second sync.** It truncates the file to its last whole line
  and syncs it before it writes (`streams.truncate`), about 0.9 ms at 10 turns, the one narrow
  row. Only the first append after the tear pays it.
- **The page doesn't read the wider rows as a cost of size.** The append reads only the file's
  end, and Append at 1,000 turns shows no such rise, so the 3.15 ms after a whole line at 1,000
  turns has no cause the code shows.

## The slow paths

| Slow path | Cost measured | Cause in the code |
|---|---|---|
| JSONL's read decodes from the file's start | 10.6 ms for a full read at 1,000 turns; any read short of the end costs as much | `batches` starts at byte 0, and `Read` skips records only once decoded |
| PostgreSQL's append is one insert per record | About 1 ms per append of 1 to 3 records, 3 + r round trips; 1.40 ms for an 8-record append | `Streams.append` runs `add_record` once per record |
| PostgreSQL's tail read is a round trip | 48 to 52 µs, against JSONL's 9 to 12 µs | `Streams.Read` queries the stream's position before any page |
| Recovery reads every stream in full | 172 ms on JSONL and 247 ms on PostgreSQL at 1,000 sessions of 10 turns | Finding unfinished sessions lists every stream and reads each from its start; JSONL opens each file twice |
| The durability layout's appends | A turn costs 5.4 × on JSONL and 4.1 × on PostgreSQL what one append costs | Each append is a file sync, or a committed transaction |
| PostgreSQL's rows repeat the stream's name | 1.77 × the payloads, against JSONL's 1.27 × | `harness_record` keys records by the stream's name, in the row and in its index |
| PostgreSQL's pool at 64 writers | One-append throughput gains 5% from 16 writers to 64 | The pool's 25 connections, which the host sets |

## What it means

- **On one machine, with its store on local disk, JSONL costs less on every axis but one.**
  Against it, PostgreSQL's append takes 26% to 57% longer, a session 54% to 72% longer to write
  (about twice as long on the one-append layout), recovery 44% to 86% longer, and a tail read
  about 40 µs more. It carries 18% to 59% fewer turns a second under concurrent writers, and
  stores 39% to 75% more bytes. It reads a long stream in full 10% to 16% faster on the
  durability layout, and slower on the one-append layout.
- **Neither backend's append grows with the stream,** so a long session costs no more per turn on
  either. Its full read and every recovery scan do grow, on both.
- **These numbers don't measure what PostgreSQL offers a host,** such as one store shared by
  processes on several machines. Its database here was on the same machine, over loopback; a
  database across a network adds its latency to each round trip, and an append takes 3 + r of
  them. A host that needs a shared store would choose PostgreSQL for that, not for these numbers,
  which are its price on one machine.

## What isn't shown

- **One machine, one run.** The figures are this machine's, on btrfs and a Docker volume, and
  another disk or filesystem would move them.
- **A stand-in workload.** The payloads are the walk-through's, not a recorded lab session, and
  every turn is the same two calls.
- **A read from the middle of a stream isn't timed.** The page's claim that it costs a full read
  on JSONL rests on the code.
- **The torn tail is JSONL's alone.** PostgreSQL's transaction leaves no partial append to measure.
