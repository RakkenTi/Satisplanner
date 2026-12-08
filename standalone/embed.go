package main

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var embeddedAssets embed.FS

func loadEmbeddedDist() (fs.FS, error) {
	return fs.Sub(embeddedAssets, "dist")
}
