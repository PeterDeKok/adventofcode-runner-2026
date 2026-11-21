// Package web holds the dashboard (React + TypeScript + Vite). `make web`
// builds it into dist/, which the Go binary embeds; Node is needed only to
// build it, never to run the tool.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Dist returns the built dashboard. Without a build it contains only a
// placeholder, and the server says so.
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
