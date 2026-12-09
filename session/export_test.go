//go:build unix

package session

import "io/fs"

func SetOwner(owner func(fs.FileInfo) int) (restore func()) {
	ownerOf = owner
	return func() { ownerOf = statOwner }
}
