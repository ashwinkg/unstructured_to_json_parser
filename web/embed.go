package web

import (
	"embed"
	"io/fs"
)

//go:embed static/*
var rawStaticFS embed.FS

// StaticFS returns the embedded static assets rooted at the "static" directory.
func StaticFS() fs.FS {
	sub, err := fs.Sub(rawStaticFS, "static")
	if err != nil {
		panic("failed to sub static fs: " + err.Error())
	}
	return sub
}
