package main

import (
	"os"
	"time"
)

// The shapes the web and Kindle templates read.

type Paper struct {
	Date       time.Time
	EditorNote string
	Quote      Quote
	Books      []string
	Articles   []Article
}

type Article struct {
	Position int
	URL      string
	Title    string
	Site     string
	Section  string
	Why      string
	Body     string
	Words    int
}

// Quote is one Kindle highlight with the book it came from.
type Quote struct {
	Text   string
	Note   string
	Book   string
	Author string
}

// Book is one Kindle highlights export, one JSON file per book.
type Book struct {
	ASIN       string      `json:"asin"`
	Title      string      `json:"title"`
	Authors    string      `json:"authors"`
	Highlights []Highlight `json:"highlights"`
}

type Highlight struct {
	Text string `json:"text"`
	Note string `json:"note"`
}

func (a Article) Minutes() int {
	return max(1, a.Words/230)
}

func (p Paper) Minutes() int {
	total := 0
	for _, a := range p.Articles {
		total += a.Minutes()
	}
	return total
}

func paperName() string {
	if name := os.Getenv("PAPER_NAME"); name != "" {
		return name
	}
	return "The Morning Paper"
}
