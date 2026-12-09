//go:build !linux

package toolkit

import (
	"io/fs"
	"os"
)

func crossesMount(fs.FileInfo, fs.FileInfo) bool { return false }

func ownedByUser(fs.FileInfo) bool { return false }

func onProc(*os.File) (bool, error) { return false, nil }
