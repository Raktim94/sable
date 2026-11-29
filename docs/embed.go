// Package docs embeds documentation that the sable command prints (for example `sable explain`).
package docs

import _ "embed"

// Diagnostics is the contents of diagnostics.md, the table of stable diagnostic codes.
//
//go:embed diagnostics.md
var Diagnostics string
