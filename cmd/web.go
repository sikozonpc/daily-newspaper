package main

import (
	"embed"
	"html/template"
	"log/slog"
	"net/http"
)

//go:embed templates/*.html
var templateFiles embed.FS

// Article bodies are cleaned before they are stored, so they are trusted here.
// Everything else is escaped by html/template.
var webPages = template.Must(template.New("").Funcs(template.FuncMap{
	"trusted": func(body string) template.HTML { return template.HTML(body) },
}).ParseFS(templateFiles, "templates/*.html"))

// render fills a page from templates/. paper.html wants PaperName and Paper (nil
// shows "No paper yet"); sources.html wants PaperName, Books and Saved.
func render(w http.ResponseWriter, page string, data any) {
	if err := webPages.ExecuteTemplate(w, page, data); err != nil {
		slog.Error("render page", "page", page, "err", err)
	}
}

func fail(w http.ResponseWriter, err error) {
	slog.Error("request failed", "err", err)
	http.Error(w, "something went wrong", http.StatusInternalServerError)
}
