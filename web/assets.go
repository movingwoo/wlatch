// Package web embeds the two public pages and their same-origin assets.
package web

import (
	"embed"
	"html/template"
	"io"
)

//go:embed page.html static/*
var assets embed.FS

var page = template.Must(template.ParseFS(assets, "page.html"))

type Page struct {
	Prefix, RPName, Host string
	Register             bool
}

func Render(w io.Writer, p Page) error   { return page.Execute(w, p) }
func Static(name string) ([]byte, error) { return assets.ReadFile("static/" + name) }
