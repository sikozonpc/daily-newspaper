package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const kindlePrefix = "sources/kindle/"

func parseKindleExport(data []byte) (Book, error) {
	var book Book
	if err := json.Unmarshal(data, &book); err != nil {
		return Book{}, fmt.Errorf("not a Kindle export: %w", err)
	}
	book.ASIN = strings.TrimSpace(book.ASIN)
	book.Title = strings.TrimSpace(book.Title)
	if book.ASIN == "" || book.Title == "" {
		return Book{}, errors.New("a Kindle export needs an asin and a title")
	}
	// The ASIN becomes part of the bucket key, so keep it to what real ASINs
	// use and nobody can write outside sources/kindle/.
	for _, r := range book.ASIN {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return Book{}, fmt.Errorf("asin %q has characters an ASIN never has", book.ASIN)
		}
	}
	return book, nil
}

// saveBook keys the file by ASIN, so uploading the same book again replaces it.
func saveBook(ctx context.Context, b *bucket, book Book) error {
	data, err := json.Marshal(book)
	if err != nil {
		return err
	}
	return b.put(ctx, kindlePrefix+book.ASIN+".json", "application/json", data)
}

func loadBooks(ctx context.Context, b *bucket) ([]Book, error) {
	keys, err := b.list(ctx, kindlePrefix)
	if err != nil {
		return nil, err
	}
	var books []Book
	for _, key := range keys {
		data, err := b.get(ctx, key)
		if err != nil {
			return nil, err
		}
		var book Book
		if err := json.Unmarshal(data, &book); err != nil {
			return nil, fmt.Errorf("decode %s: %w", key, err)
		}
		books = append(books, book)
	}
	slices.SortFunc(books, func(a, b Book) int { return strings.Compare(a.Title, b.Title) })
	return books, nil
}
