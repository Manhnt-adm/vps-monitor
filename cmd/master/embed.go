package main

import (
	"embed"
	"io/fs"
)

//go:embed dist/*
var distFS embed.FS

func embeddedStaticFS() fs.FS {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
