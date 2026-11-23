// Package web embeds the production build of the React app in web/dist.
// Run `make web` before `go build` to fill it; without a build only
// dist/.gitkeep is embedded and the server shows a hint page.
package web

import "embed"

// Dist holds web/dist. Use fs.Sub(Dist, "dist") to get the build root.
//
//go:embed all:dist
var Dist embed.FS
