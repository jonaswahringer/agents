// Package vessels puts the vessel types in this folder into the program, so a
// server needs no other files.
package vessels

import "embed"

// Files holds one file per type and version, such as maintenance@1.md.
//
//go:embed *.md
var Files embed.FS
