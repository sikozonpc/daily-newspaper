package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"codeberg.org/readeck/go-readability/v2"
	"github.com/microcosm-cc/bluemonday"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	// Anything shorter is almost always a paywall, a teaser or a cookie wall.
	minWords = 300
	maxPage  = 5 << 20
	// Below this the paper is not worth sending.
	minArticles = 3
)

var httpClient = &http.Client{Timeout: 20 * time.Second}

// Only tags an e-reader shows well. Everything else is dropped but its text kept,
// except scripts and styles, which bluemonday removes whole.
var readingTags = func() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("p", "h1", "h2", "h3", "h4", "ul", "ol", "li", "blockquote", "pre", "code", "em", "strong", "i", "b", "br")
	p.AllowAttrs("href").OnElements("a")
	p.AllowStandardURLs()
	return p
}()

// downloadArticles walks the picks in rank order until the paper is full. A pick
// that cannot be read is skipped with its reason logged, and the next one tried.
func downloadArticles(ctx context.Context, picks []pick) ([]Article, error) {
	var articles []Article
	for _, p := range picks {
		if len(articles) == paperSize {
			break
		}
		a, err := downloadArticle(ctx, p)
		if err != nil {
			slog.Warn("skipped article", "title", p.Story.Title, "url", p.Story.URL, "reason", err.Error())
			continue
		}
		a.Position = len(articles) + 1
		articles = append(articles, a)
		slog.Info("downloaded article", "position", a.Position, "title", a.Title, "site", a.Site, "words", a.Words)
	}
	if len(articles) < minArticles {
		return nil, fmt.Errorf("only %d articles could be downloaded, need at least %d", len(articles), minArticles)
	}
	return articles, nil
}

func downloadArticle(ctx context.Context, p pick) (Article, error) {
	pageURL, err := url.Parse(p.Story.URL)
	if err != nil {
		return Article{}, fmt.Errorf("bad URL: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.Story.URL, nil)
	if err != nil {
		return Article{}, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html")

	resp, err := httpClient.Do(req)
	if err != nil {
		return Article{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Article{}, fmt.Errorf("status %d", resp.StatusCode)
	}
	mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if mediaType != "text/html" && mediaType != "application/xhtml+xml" {
		return Article{}, fmt.Errorf("not HTML but %q", mediaType)
	}
	page, err := io.ReadAll(io.LimitReader(resp.Body, maxPage))
	if err != nil {
		return Article{}, err
	}

	found, err := readability.FromReader(bytes.NewReader(page), pageURL)
	if err != nil || found.Node == nil {
		return Article{}, fmt.Errorf("no article found on the page")
	}
	var text strings.Builder
	if err := found.RenderText(&text); err != nil {
		return Article{}, err
	}
	words := len(strings.Fields(text.String()))
	if words < minWords {
		return Article{}, fmt.Errorf("only %d words", words)
	}

	var raw strings.Builder
	if err := found.RenderHTML(&raw); err != nil {
		return Article{}, err
	}
	body, err := toXHTML(readingTags.Sanitize(raw.String()))
	if err != nil {
		return Article{}, err
	}

	return Article{
		URL:     p.Story.URL,
		Title:   p.Story.Title,
		Site:    p.Story.Site,
		Section: p.Section,
		Why:     p.Why,
		Body:    body,
		Words:   words,
	}, nil
}

// toXHTML re-renders cleaned HTML so every tag is closed and void tags are
// written as <br/>. Browsers forgive sloppy HTML; Kindle rejects the whole book
// over one bad page.
func toXHTML(fragment string) (string, error) {
	body := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(strings.NewReader(fragment), body)
	if err != nil {
		return "", fmt.Errorf("parse cleaned article: %w", err)
	}
	var out strings.Builder
	for _, n := range nodes {
		if err := html.Render(&out, n); err != nil {
			return "", fmt.Errorf("render cleaned article: %w", err)
		}
	}
	return strings.Map(dropXMLInvalid, out.String()), nil
}

// HTML tolerates control characters that XML forbids outright.
func dropXMLInvalid(r rune) rune {
	if r < 0x20 && r != '\t' && r != '\n' && r != '\r' {
		return -1
	}
	return r
}
