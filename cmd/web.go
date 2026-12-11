package main

import (
	"embed"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"time"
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

func serve() error {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	mux := http.NewServeMux()
	// Laravel Cloud's health check: it only needs to know the process is up.
	mux.HandleFunc("GET /up", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /sources", showSources)
	mux.HandleFunc("POST /sources", uploadSources)

	server := &http.Server{
		Addr:    ":" + port,
		Handler: mux,
		// Without it a slow client can hold a connection open forever.
		ReadHeaderTimeout: 10 * time.Second,
	}
	slog.Info("serving", "port", port)
	return server.ListenAndServe()
}

// The bucket is opened per request rather than at start-up so the server, and
// its health check, still come up when the bucket is not configured.
func showSources(w http.ResponseWriter, r *http.Request) {
	b, err := openBucket(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	books, err := loadBooks(r.Context(), b)
	if err != nil {
		fail(w, err)
		return
	}
	render(w, "sources.html", map[string]any{
		"PaperName": paperName(),
		"Books":     books,
		"Saved":     r.URL.Query().Get("saved"),
	})
}

func uploadSources(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 20<<20)
	if err := r.ParseMultipartForm(20 << 20); err != nil {
		http.Error(w, "the upload was too large or not a file upload", http.StatusBadRequest)
		return
	}
	files := r.MultipartForm.File["exports"]
	if len(files) == 0 {
		http.Error(w, "choose at least one Kindle export", http.StatusBadRequest)
		return
	}

	// Check every file before saving any, so one bad file does not leave half
	// an upload behind.
	var books []Book
	for _, header := range files {
		f, err := header.Open()
		if err != nil {
			fail(w, err)
			return
		}
		data, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			fail(w, err)
			return
		}
		book, err := parseKindleExport(data)
		if err != nil {
			http.Error(w, header.Filename+": "+err.Error(), http.StatusBadRequest)
			return
		}
		books = append(books, book)
	}

	b, err := openBucket(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	for _, book := range books {
		if err := saveBook(r.Context(), b, book); err != nil {
			fail(w, err)
			return
		}
		slog.Info("saved book", "asin", book.ASIN, "title", book.Title, "highlights", len(book.Highlights))
	}
	// Redirect after the post so refreshing the page does not upload again.
	http.Redirect(w, r, "/sources?saved="+strconv.Itoa(len(books)), http.StatusSeeOther)
}

func fail(w http.ResponseWriter, err error) {
	slog.Error("request failed", "err", err)
	http.Error(w, "something went wrong", http.StatusInternalServerError)
}
