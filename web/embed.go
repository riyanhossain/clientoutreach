// Package webui holds the built web app, embedded so the one binary serves it
// (architecture-web §10.1). Build it with `make web`; without a build, Dist
// holds only dist/.gitkeep, so `go build ./...` needs no Node.
package webui

import "embed"

// Dist is web/dist: index.html and the hashed assets under assets/.
//
//go:embed all:dist
var Dist embed.FS
