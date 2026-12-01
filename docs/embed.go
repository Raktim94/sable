// Package docs embeds documentation that the sable command prints (for example `sable explain`).
package docs

import _ "embed"

// Diagnostics is the contents of diagnostics.md, the table of stable diagnostic codes.
//
//go:embed diagnostics.md
var Diagnostics string

// Explain holds the long-form explanations printed after the table row by `sable explain`.
//
//go:embed explain.md
var Explain string
