package main

import (
	"context"
	"log/slog"
	"time"
)

// makePaper builds today's paper; read our sources (Hacker News, Kindle library), let
// the agent pick, download the article and bind them into an EPUB file then save it and mail it to the Kindle. Running it twice on one day rebuilds that day's paper.
func makePaper() error {
	ctx := context.Background()

	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	b, err := openBucket(ctx)
	if err != nil {
		return err
	}

	recent, err := papersSince(ctx, db, time.Now().AddDate(0, 0, -14))
	if err != nil {
		return err
	}
	sent := alreadySent(recent)

	frontPage, err := readHackerNews(ctx)
	if err != nil {
		return err
	}
	var stories []story
	for _, s := range frontPage {
		if !sent[s.URL] {
			stories = append(stories, s)
		}
	}

	books, err := loadBooks(ctx, b)
	if err != nil {
		return err
	}

	ed, err := pickStories(ctx, stories, books)
	if err != nil {
		return err
	}

	// TEMPORARY for the editor chapter's check. The full run replaces this.
	slog.Info("editor", "note", ed.EditorNote, "quote", ed.Quote.Text, "books", ed.Books, "picks", len(ed.Picks))
	for i, p := range ed.Picks {
		slog.Info("pick", "rank", i+1, "section", p.Section, "title", p.Story.Title, "site", p.Story.Site, "why", p.Why)
	}
	return nil
}
