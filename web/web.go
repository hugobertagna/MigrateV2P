// Package web embeds the MigrateV2P user interface.
package web

import "embed"

// FS holds the static UI files.
//
//go:embed index.html app.css app.js logo.svg
var FS embed.FS
