// Package web contains the offline club desk.
package web

import (
	"embed"
	"io/fs"
)

//go:embed assets/*
var assets embed.FS

// Files serves the desk from its root.
var Files, _ = fs.Sub(assets, "assets")
