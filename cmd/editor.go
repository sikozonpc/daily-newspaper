package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/invopop/jsonschema"
	"github.com/mmcdole/gofeed"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/shared"
)

const (
	paperSize = 10
	// Some downloads always fail, so the editor ranks more stories than fit.
	pickCount = 15
	// Enough of the reader's highlights to show their taste; a fresh random
	// sample each morning keeps one paper from looking like the last.
	sampleSize  = 40
	editorModel = shared.ChatModelGPT6_2Sol
	userAgent   = "DailyNewspaper/1.0 (personal e-reader digest)"
)

// story is one link from the Hacker News front page.
type story struct {
	Title string
	URL   string
	Site  string
}

// pick is a story the editor chose, with the section and reason it gave.
type pick struct {
	Story   story
	Section string
	Why     string
}

// editorial is everything the editor decides about a paper before any article
// is downloaded.
type editorial struct {
	EditorNote string
	Quote      Quote
	Books      []string
	Picks      []pick
}

// sample is one highlight with the book it came from.
type sample struct {
	Book      Book
	Highlight Highlight
}

func readHackerNews(ctx context.Context) ([]story, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	parser := gofeed.NewParser()
	parser.UserAgent = userAgent
	feed, err := parser.ParseURLWithContext("https://hnrss.org/frontpage?count=30", ctx)
	if err != nil {
		return nil, fmt.Errorf("read Hacker News: %w", err)
	}

	var stories []story
	for _, item := range feed.Items {
		u, err := url.Parse(item.Link)
		if err != nil || u.Host == "" {
			continue
		}
		// Ask HN and Show HN text posts link back to the comment thread, which is
		// not an article.
		if u.Host == "news.ycombinator.com" {
			continue
		}
		stories = append(stories, story{
			Title: item.Title,
			URL:   item.Link,
			Site:  strings.TrimPrefix(u.Host, "www."),
		})
	}
	return stories, nil
}

func sampleHighlights(books []Book) []sample {
	var all []sample
	for _, b := range books {
		for _, h := range b.Highlights {
			if strings.TrimSpace(h.Text) != "" {
				all = append(all, sample{Book: b, Highlight: h})
			}
		}
	}
	rand.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
	return all[:min(sampleSize, len(all))]
}

// The model fills this shape. Numbers point into the numbered lists in the
// prompt, which is far more reliable than asking it to copy URLs back.
type editorAnswer struct {
	EditorNote  string       `json:"editor_note" jsonschema_description:"Two or three sentences to the reader about today's paper and how it connects to what they have been reading. Warm, plain, no hype."`
	QuoteNumber int          `json:"quote_number" jsonschema_description:"The number of the highlight that best sets the tone for today's stories."`
	BookNumbers []int        `json:"book_numbers" jsonschema_description:"The numbers of the books that most shaped today's picks."`
	Picks       []editorPick `json:"picks" jsonschema_description:"Stories ranked best first."`
}

type editorPick struct {
	Story   int    `json:"story" jsonschema_description:"The story number."`
	Section string `json:"section" jsonschema_description:"A one or two word newspaper section, such as Science, Software, Ideas or Business."`
	Why     string `json:"why" jsonschema_description:"One sentence telling the reader why this story is for them, tied to their reading where it honestly fits."`
}

const editorPrompt = `You are the editor of a personal morning newspaper for one reader.
You know them through the highlights and notes they made in their Kindle books.
From today's Hacker News front page, pick the %d stories this reader will most want to read with a coffee, ranked best first.
Prefer stories with substance that connect to their interests; skip pure product launches and job posts unless they clearly matter to them.
Speak to the reader directly as "you". Never invent facts about a story beyond its title and site.`

// pickStories asks the model to choose and rank stories. Without an
// OPENAI_API_KEY the paper still goes out, with the front page in its own order.
func pickStories(ctx context.Context, stories []story, books []Book) (editorial, error) {
	if len(stories) == 0 {
		return editorial{}, errors.New("no stories to pick from")
	}
	samples := sampleHighlights(books)
	if os.Getenv("OPENAI_API_KEY") == "" {
		slog.Warn("OPENAI_API_KEY is not set, using the front page in order")
		return frontPageOrder(stories, samples), nil
	}

	var bookTitles []string
	var prompt strings.Builder
	prompt.WriteString("The reader's books:\n")
	for i, b := range books {
		bookTitles = append(bookTitles, b.Title)
		fmt.Fprintf(&prompt, "%d. %s by %s\n", i+1, b.Title, b.Authors)
	}
	prompt.WriteString("\nHighlights from their reading:\n")
	for i, s := range samples {
		fmt.Fprintf(&prompt, "%d. %q (%s)", i+1, s.Highlight.Text, s.Book.Title)
		if s.Highlight.Note != "" {
			fmt.Fprintf(&prompt, " Their note: %q", s.Highlight.Note)
		}
		prompt.WriteString("\n")
	}
	prompt.WriteString("\nToday's stories:\n")
	for i, s := range stories {
		fmt.Fprintf(&prompt, "%d. %s (%s)\n", i+1, s.Title, s.Site)
	}

	// Strict mode wants every property required, no additional properties and
	// no $ref, which is what these reflector settings produce.
	reflector := jsonschema.Reflector{AllowAdditionalProperties: false, DoNotReference: true}
	schema := reflector.Reflect(editorAnswer{})
	schema.Version = ""

	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	client := openai.NewClient()
	completion, err := client.Chat.Completions.New(ctx, openai.ChatCompletionNewParams{
		Model: editorModel,
		Messages: []openai.ChatCompletionMessageParamUnion{
			openai.SystemMessage(fmt.Sprintf(editorPrompt, min(pickCount, len(stories)))),
			openai.UserMessage(prompt.String()),
		},
		ResponseFormat: openai.ChatCompletionNewParamsResponseFormatUnion{
			OfJSONSchema: &shared.ResponseFormatJSONSchemaParam{
				JSONSchema: shared.ResponseFormatJSONSchemaJSONSchemaParam{
					Name:   "todays_paper",
					Schema: schema,
					Strict: openai.Bool(true),
				},
			},
		},
	})
	if err != nil {
		return editorial{}, fmt.Errorf("ask the editor: %w", err)
	}
	if len(completion.Choices) == 0 {
		return editorial{}, errors.New("the editor gave no answer")
	}
	message := completion.Choices[0].Message
	if message.Refusal != "" {
		return editorial{}, fmt.Errorf("the editor refused: %s", message.Refusal)
	}

	var answer editorAnswer
	if err := json.Unmarshal([]byte(message.Content), &answer); err != nil {
		return editorial{}, fmt.Errorf("decode the editor's answer: %w", err)
	}

	// The schema guarantees the shape, not the values: numbers can be out of
	// range or repeated.
	result := editorial{EditorNote: answer.EditorNote}
	seen := map[int]bool{}
	for _, p := range answer.Picks {
		if p.Story < 1 || p.Story > len(stories) || seen[p.Story] {
			slog.Warn("dropped an invalid pick", "story", p.Story)
			continue
		}
		seen[p.Story] = true
		result.Picks = append(result.Picks, pick{Story: stories[p.Story-1], Section: p.Section, Why: p.Why})
	}
	if len(result.Picks) == 0 {
		return editorial{}, errors.New("the editor picked no valid stories")
	}

	if n := answer.QuoteNumber; n >= 1 && n <= len(samples) {
		result.Quote = quoteFrom(samples[n-1])
	}
	seenBook := map[int]bool{}
	for _, n := range answer.BookNumbers {
		if n >= 1 && n <= len(bookTitles) && !seenBook[n] {
			seenBook[n] = true
			result.Books = append(result.Books, bookTitles[n-1])
		}
	}
	return result, nil
}

func frontPageOrder(stories []story, samples []sample) editorial {
	result := editorial{
		EditorNote: "No editor today, so these are the top stories on the Hacker News front page, in its own order.",
	}
	for _, s := range stories[:min(pickCount, len(stories))] {
		result.Picks = append(result.Picks, pick{Story: s, Section: "Hacker News"})
	}
	if len(samples) > 0 {
		result.Quote = quoteFrom(samples[0])
	}
	return result
}

func quoteFrom(s sample) Quote {
	return Quote{Text: s.Highlight.Text, Note: s.Highlight.Note, Book: s.Book.Title, Author: s.Book.Authors}
}

// alreadySent lists the stories that went out in the last 14 days, so a story
// that stays on the front page for a while is not printed twice.
func alreadySent(papers []Paper) map[string]bool {
	sent := map[string]bool{}
	for _, p := range papers {
		for _, a := range p.Articles {
			sent[a.URL] = true
		}
	}
	return sent
}
