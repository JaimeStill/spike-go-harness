package jsonl

import "os"

func SetFlush(s *Store, flush func(*os.File) error) { s.dir.flush = flush }
