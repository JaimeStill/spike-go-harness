//go:build !unix

package session

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

func openDefault(_ string, create bool) (*os.Root, error) {
	if !create {
		return nil, fs.ErrNotExist
	}
	return nil, fmt.Errorf("%w: a default directory's owner can't be checked here; set Sessions.ScratchDir", errors.ErrUnsupported)
}

func checkOwned(*os.Root) error { return errors.ErrUnsupported }
