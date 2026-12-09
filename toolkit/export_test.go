package toolkit

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/JaimeStill/spike-go-harness/tool"
	"github.com/JaimeStill/spike-go-harness/toolkit/internal/sandbox"
)

func (t *Toolkit) Limits(space *os.Root) (sandbox.Limits, error) {
	s, err := t.places.scope(tool.Call{Scratch: space})
	if err != nil {
		return sandbox.Limits{}, err
	}
	return t.limits(s), nil
}

func SetSupported(check func() error) (restore func()) {
	before := supported
	supported = check
	return func() { supported = before }
}

func (t *Toolkit) Fixed() ([]string, error) { return t.fixed() }

func SetOpening(hook func(path string)) (restore func()) {
	before := opening
	opening = hook
	return func() { opening = before }
}

func (t *Toolkit) Record(space *os.Root, runKey string) (string, error) {
	s, err := t.places.scope(tool.Call{Scratch: space})
	if err != nil {
		return "", err
	}
	records, err := s.records(false)
	if err != nil {
		return "", err
	}
	defer func() { _ = records.Close() }()
	return filepath.Join(records.Name(), jobID(runKey)), nil
}

func Complete(record string) (bool, error) {
	raw, err := os.ReadFile(record)
	if err != nil {
		return false, err
	}
	copied, err := os.CreateTemp("", "record-")
	if err != nil {
		return false, err
	}
	defer func() { _ = os.Remove(copied.Name()) }()
	_, err = copied.Write(raw)
	if err := errors.Join(err, copied.Close()); err != nil {
		return false, err
	}
	run, err := sandbox.Attach(copied.Name())
	if err != nil {
		return false, err
	}
	_, err = run.Leave(context.Background(), func() {})
	if errors.Is(err, sandbox.ErrLost) {
		return false, nil
	}
	return err == nil, err
}

type Planted int

const (
	RecordMade Planted = iota
	RecordUnstarted
)

func (t *Toolkit) Plant(space *os.Root, runKey string, at Planted) error {
	s, err := t.places.scope(tool.Call{Scratch: space})
	if err != nil {
		return err
	}
	j := &job{scope: s, id: jobID(runKey)}
	log, err := j.makeLog()
	if err != nil {
		return err
	}
	records, err := s.records(true)
	if err := errors.Join(err, log.Close()); err != nil {
		return err
	}
	defer func() { _ = records.Close() }()
	made, err := records.OpenFile(j.id, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := made.Close(); err != nil || at == RecordMade {
		return err
	}
	run, err := sandbox.Attach(filepath.Join(records.Name(), j.id))
	if err != nil {
		return err
	}
	if _, err := run.Leave(context.Background(), func() {}); !errors.Is(err, sandbox.ErrLost) {
		return errors.Join(errors.New("an unstarted run's record wasn't lost"), err)
	}
	return nil
}
