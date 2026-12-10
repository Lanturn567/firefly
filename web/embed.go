// Package web embeds the local browser interface into the server binary.
package web

import "embed"

//go:embed *.html *.css *.js
var Files embed.FS
