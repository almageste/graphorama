// Package themes embeds the themes shipped with Graphorama (F-60). A theme contains html/template
// templates (templates/) and static files (static/).
package themes

import (
	"embed"
	"io/fs"
)

//go:embed default
var embedded embed.FS

// Default returns the default theme.
func Default() fs.FS {
	sub, err := fs.Sub(embedded, "default")
	if err != nil {
		panic(err) // impossible: the folder is embedded at compile time
	}
	return sub
}
