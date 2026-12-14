package web

import (
	"embed"
	"html/template"
	"io/fs"
)

//go:embed templates/*.tmpl static/*
var assets embed.FS

type Templates = template.Template

func ParseTemplates() (*template.Template, error) {
	return template.ParseFS(assets, "templates/*.tmpl")
}

func Static() fs.FS {
	sub, err := fs.Sub(assets, "static")
	if err != nil {
		panic(err)
	}
	return sub
}
