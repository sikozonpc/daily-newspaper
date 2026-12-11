package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html/template"
	"strings"
	"time"

	"github.com/go-shiori/go-epub"
)

func bookTitle(day time.Time) string {
	return fmt.Sprintf("%s, %s", paperName(), day.Format("Mon 2 Jan 2006"))
}

// TODO: Notes for AI agents.
//
//	We're going to manually generate the EPUB files for now, don't build it.
func buildEPUB(paper Paper) ([]byte, error) {
	book, err := epub.NewEpub(bookTitle(paper.Date))
	if err != nil {
		return nil, err
	}

	book.SetAuthor(paperName())
	book.SetLang("en")

	css, err := book.AddCSS(dataURL("text/css", stylesheet), "paper.css")
	if err != nil {
		return nil, err
	}

	front, err := renderEPUBPage("front", frontPage{PaperName: paperName(), Paper: paper})
	if err != nil {
		return nil, err
	}
	if _, err := book.AddSection(front, "Front page", "front.xhtml", css); err != nil {
		return nil, err
	}

	for _, article := range paper.Articles {
		page, err := renderEPUBPage("article", article)
		if err != nil {
			return nil, err
		}
		if _, err := book.AddSection(page, article.Title, articleFile(article), css); err != nil {
			return nil, err
		}
	}

	var out bytes.Buffer
	if _, err := book.WriteTo(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

type frontPage struct {
	PaperName string
	Paper     Paper
}

func renderEPUBPage(name string, data any) (string, error) {
	var out strings.Builder
	err := epubPages.ExecuteTemplate(&out, name, data)
	return out.String(), err
}

func articleFile(a Article) string {
	return fmt.Sprintf("article-%d.xhtml", a.Position)
}

var epubPages = template.Must(template.New("").Funcs(template.FuncMap{
	"trusted":     func(body string) template.HTML { return template.HTML(body) },
	"articleFile": articleFile,
}).Parse(`
{{define "front"}}
<div class="nameplate">
<p class="ears">{{len .Paper.Articles}} stories · {{.Paper.Minutes}} minutes of reading</p>
<p class="paper-name">{{.PaperName}}</p>
<p class="dateline">{{.Paper.Date.Format "Monday, January 2, 2006"}} · Morning edition</p>
</div>
{{with .Paper.Quote}}{{if .Text}}<div class="library">
<p class="label">From your library</p>
<p class="quote">“{{.Text}}”</p>
<p class="source"><em>{{.Book}}</em>, {{.Author}}</p>
{{if .Note}}<p class="source">Your note: {{.Note}}</p>{{end}}
</div>
{{end}}{{end}}{{with index .Paper.Articles 0}}
<p class="kicker">{{.Section}}</p>
<h1 class="lead"><a href="{{articleFile .}}">{{.Title}}</a></h1>
<p class="deck">{{.Why}}</p>
<p class="byline">From {{.Site}} · {{.Minutes}} min read</p>
{{end}}
<div class="editor">
<p class="label">From the editor</p>
<p>{{.Paper.EditorNote}}</p>
{{if .Paper.Books}}<p class="source">Picked from your reading: {{range $i, $b := .Paper.Books}}{{if $i}}, {{end}}<em>{{$b}}</em>{{end}}</p>{{end}}
</div>
<p class="label">Also in today's paper</p>
{{range slice .Paper.Articles 1}}<div class="brief">
<p class="kicker">{{.Section}} · {{.Minutes}} min</p>
<h2><a href="{{articleFile .}}">{{.Title}}</a></h2>
</div>
{{end}}
{{end}}

{{define "article"}}
<p class="kicker">{{.Section}}</p>
<h1>{{.Title}}</h1>
<p class="deck">{{.Why}}</p>
<p class="byline">From {{.Site}} · {{.Minutes}} min read</p>
<hr/>
{{trusted .Body}}
<p class="end">Read it online: <a href="{{.URL}}">{{.Site}}</a></p>
{{end}}
`))

// Kindles honour simple CSS only: no web fonts or grids, but rules, sizes and
// alignment all print.
const stylesheet = `
body { font-family: Georgia, serif; line-height: 1.45; }
a { color: inherit; text-decoration: none; }
.nameplate { text-align: center; margin-bottom: 1.4em; }
.paper-name { font-size: 2.4em; font-weight: bold; line-height: 1.1; margin: 0.25em 0; }
.ears, .dateline, .kicker, .byline, .label, .end { font-family: sans-serif; font-size: 0.7em; text-transform: uppercase; letter-spacing: 0.08em; }
.ears { border-bottom: 1px solid #000; padding-bottom: 0.3em; margin: 0; }
.dateline { border-top: 1px solid #000; border-bottom: 3px double #000; padding: 0.35em 0; margin: 0; }
.kicker { font-weight: bold; margin: 0; }
h1 { font-size: 1.6em; line-height: 1.15; margin: 0.2em 0 0.4em; }
h1.lead { font-size: 1.9em; }
h2 { font-size: 1.15em; line-height: 1.2; margin: 0.15em 0 0; }
.deck { font-style: italic; font-size: 1.1em; margin: 0 0 0.4em; }
.byline { margin: 0 0 0.6em; }
.editor { border-top: 1px solid #000; border-bottom: 1px solid #000; padding: 0.5em 0; margin: 1.2em 0; font-style: italic; }
.editor p { margin: 0.2em 0; }
.label { font-weight: bold; font-style: normal; border-bottom: 1px solid #000; padding-bottom: 0.2em; margin: 0.8em 0 0.4em; }
.brief { border-bottom: 1px solid #999; padding: 0.4em 0; }
.library { text-align: center; margin: 0 0 1.2em; }
.library .label { border: 0; }
.quote { font-style: italic; font-size: 1.2em; line-height: 1.35; margin: 0.2em 0; }
.source { font-size: 0.85em; margin: 0.2em 0; }
hr { border: 0; border-top: 3px double #000; margin: 0.6em 0 1em; }
pre { white-space: pre-wrap; font-size: 0.85em; }
.end { text-align: center; margin-top: 2em; }
`

// dataURL wraps content as a URL that carries it inline: data:text/css;base64,...
func dataURL(mediaType, content string) string {
	return "data:" + mediaType + ";base64," + base64.StdEncoding.EncodeToString([]byte(content))
}
