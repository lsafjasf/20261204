package api

import (
	"embed"
	"io/fs"
)

//go:embed web/*
var embeddedWeb embed.FS

var webFS = mustSub(embeddedWeb, "web")

func mustSub(f fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(f, dir)
	if err != nil {
		panic(err)
	}
	return sub
}
