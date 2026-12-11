package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/mail"
	"os"
	"time"

	"github.com/resend/resend-go/v3"
)

// makePaper builds today's paper: read the sources (Hacker News, the Kindle
// library), let the editor pick, download the articles, bind them into an EPUB,
// then store it and save the paper. Running it twice on one day rebuilds that
// day's paper and overwrites the first one.
func makePaper() error {
	// Laravel Cloud stops a scheduled run after 30 minutes; stop a little before
	// so the failure is ours and logged.
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Minute)
	defer cancel()

	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	b, err := openBucket(ctx)
	if err != nil {
		return err
	}

	// The server runs in UTC and so does the schedule, so the paper's day is
	// the UTC date.
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	recent, err := papersSince(ctx, db, today.AddDate(0, 0, -14))
	if err != nil {
		return err
	}
	// Leave out today's own paper, or a rerun would treat this morning's stories
	// as already sent and build a paper from leftovers.
	var earlier []Paper
	for _, p := range recent {
		if !sameDay(p.Date, today) {
			earlier = append(earlier, p)
		}
	}
	sent := alreadySent(earlier)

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
	slog.Info("read Hacker News", "stories", len(frontPage), "new", len(stories))

	books, err := loadBooks(ctx, b)
	if err != nil {
		return err
	}
	slog.Info("loaded library", "books", len(books))

	ed, err := pickStories(ctx, stories, books)
	if err != nil {
		return err
	}
	slog.Info("editor picked", "picks", len(ed.Picks), "books", ed.Books)

	articles, err := downloadArticles(ctx, ed.Picks)
	if err != nil {
		return err
	}

	paper := Paper{
		Date:       today,
		EditorNote: ed.EditorNote,
		Quote:      ed.Quote,
		Books:      ed.Books,
		Articles:   articles,
	}
	book, err := buildEPUB(paper)
	if err != nil {
		return fmt.Errorf("build EPUB: %w", err)
	}

	// Upload the EPUB before saving the row, so the web page never offers a
	// download that is not there yet.
	if err := b.put(ctx, epubKey(today), "application/epub+zip", book); err != nil {
		return err
	}
	if err := savePaper(ctx, db, paper); err != nil {
		return err
	}
	slog.Info("paper ready", "day", today.Format(time.DateOnly), "articles", len(articles), "minutes", paper.Minutes(), "epub_bytes", len(book))

	return sendToKindle(ctx, paper, book)
}

// sendToKindle emails the EPUB to the reader's Send to Kindle address. Without
// email settings the paper is still on the web, so sending is skipped rather
// than failing the run; once configured, a failed send fails the run so Laravel
// Cloud reports it.
func sendToKindle(ctx context.Context, paper Paper, book []byte) error {
	apiKey := os.Getenv("RESEND_API_KEY")
	to := os.Getenv("KINDLE_EMAIL")
	from := os.Getenv("MAIL_FROM_ADDRESS")
	if apiKey == "" || to == "" || from == "" {
		slog.Warn("email is not configured, the paper is on the web only",
			"has_resend_key", apiKey != "", "has_kindle_email", to != "", "has_from_address", from != "")
		return nil
	}

	// MAIL_FROM_NAME is set by Laravel Cloud next to MAIL_FROM_ADDRESS. Amazon
	// only accepts mail from the address, which must be on the Kindle's approved
	// sender list.
	sender := (&mail.Address{Name: os.Getenv("MAIL_FROM_NAME"), Address: from}).String()
	title := bookTitle(paper.Date)

	client := resend.NewClient(apiKey)
	sent, err := client.Emails.SendWithContext(ctx, &resend.SendEmailRequest{
		From:    sender,
		To:      []string{to},
		Subject: title,
		Text:    fmt.Sprintf("Today's paper: %d stories, about %d minutes of reading.", len(paper.Articles), paper.Minutes()),
		Attachments: []*resend.Attachment{{
			Filename:    title + ".epub",
			ContentType: "application/epub+zip",
			Content:     book,
		}},
	})
	if err != nil {
		return fmt.Errorf("email the paper: %w", err)
	}
	slog.Info("emailed the paper", "id", sent.Id)
	return nil
}

func epubKey(day time.Time) string {
	return "papers/" + day.Format(time.DateOnly) + ".epub"
}

func sameDay(a, b time.Time) bool {
	return a.UTC().Format(time.DateOnly) == b.UTC().Format(time.DateOnly)
}
