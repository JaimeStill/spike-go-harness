//go:build !unix

package skill

import "io/fs"

const checksOwners = false

func private(string, fs.FileInfo) error { return nil }
