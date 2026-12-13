package web

import (
	"embed"
	"html/template"
)

//go:embed templates/*.tmpl static/*
var assets embed.FS

func ParseTemplates() (*template.Template, error) {
	return template.ParseFS(assets, "templates/*.tmpl")
}
