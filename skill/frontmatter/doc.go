// Package frontmatter reads the YAML header that a Markdown file starts with, between two lines of three
// hyphens, as a skill's main file has. The header may come from anyone: how long it is, how deep it nests, and
// how far its aliases expand are all limited, as [Read] says.
//
// The package imports the standard library and go.yaml.in/yaml/v4 alone.
//
// Its exported identifiers:
//
//   - [Read] decodes a file's header and leaves the reader at the body.
package frontmatter
