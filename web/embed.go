// Package web holds the editor's user interface.
package web

import "embed"

// Files is the static site shown in the window.
//
//go:embed index.html app.css js fonts img
var Files embed.FS
