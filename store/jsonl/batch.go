package jsonl

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"strconv"

	"github.com/JaimeStill/spike-go-harness/store"
)

const (
	positionMember = `,"position":`
	longestEnding  = len(positionMember) + len("9223372036854775807}\n")
	scanSize       = 32 << 10
)

type batch struct {
	Records  []record       `json:"records"`
	Position store.Position `json:"position"`
}

type record struct {
	Kind    string         `json:"kind"`
	Version int            `json:"version"`
	Payload jsontext.Value `json:"payload"`
}

func encodeBatch(at store.Position, records []store.Record) ([]byte, error) {
	b := batch{Position: at + store.Position(len(records))}
	for _, r := range records {
		if err := r.Validate(); err != nil {
			return nil, err
		}
		b.Records = append(b.Records, record(r))
	}
	line, err := json.Marshal(b)
	return append(line, '\n'), err
}

func decodeBatch(line []byte, at store.Position) (batch, error) {
	var b batch
	if err := json.Unmarshal(line, &b, json.RejectUnknownMembers(true)); err != nil {
		return batch{}, err
	}
	if len(b.Records) == 0 {
		return batch{}, errors.New("it has no records")
	}
	if want := at + store.Position(len(b.Records)); b.Position != want {
		return batch{}, fmt.Errorf("its position is %d; want %d", b.Position, want)
	}
	for _, r := range b.Records {
		if err := store.Record(r).Validate(); err != nil {
			return batch{}, err
		}
	}
	return b, nil
}

func wholeLines(f *os.File) (end, size int64, err error) {
	info, err := f.Stat()
	if err != nil {
		return 0, 0, err
	}
	size = info.Size()
	buffer := make([]byte, min(size, scanSize))
	for end = size; end > 0; {
		chunk := buffer[:min(end, scanSize)]
		start := end - int64(len(chunk))
		if _, err := f.ReadAt(chunk, start); err != nil {
			return 0, 0, err
		}
		if i := bytes.LastIndexByte(chunk, '\n'); i >= 0 {
			return start + int64(i) + 1, size, nil
		}
		end = start
	}
	return 0, size, nil
}

func positionAt(f *os.File, end int64) (store.Position, error) {
	if end == 0 {
		return 0, nil
	}
	ending := make([]byte, min(end, int64(longestEnding)))
	if _, err := f.ReadAt(ending, end-int64(len(ending))); err != nil {
		return 0, err
	}
	if i := bytes.LastIndex(ending, []byte(positionMember)); i >= 0 {
		if digits, ok := bytes.CutSuffix(ending[i+len(positionMember):], []byte("}\n")); ok {
			if n, err := strconv.ParseUint(string(digits), 10, 63); err == nil && n > 0 {
				return store.Position(n), nil
			}
		}
	}
	return 0, fmt.Errorf("%w: the line that ends at byte %d doesn't end in its position", ErrCorrupt, end)
}
