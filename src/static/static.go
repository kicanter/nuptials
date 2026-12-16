// Package static embeds the files served under /static/.
package static

import "embed"

//go:embed css js favicon.svg favicon.ico
var FS embed.FS
