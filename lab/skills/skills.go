package skills

import (
	"embed"
	"io/fs"
)

//go:embed artifact-page
var files embed.FS

// Files returns the skills, one directory each at the top, as skill.FS reads them.
func Files() fs.FS { return files }
