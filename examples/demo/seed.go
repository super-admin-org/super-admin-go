package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// seed fills the tables with a few authors, their posts, and comments.
func seed(ctx context.Context) error {
	authors := []Author{
		{Name: "Ada Lovelace", Email: "ada@example.com", Position: 1},
		{Name: "Alan Turing", Email: "alan@example.com", Position: 2},
		{Name: "Grace Hopper", Email: "grace@example.com", Position: 3},
	}
	for i := range authors {
		if err := model.Create(ctx, &authors[i]); err != nil {
			return err
		}
	}

	topics := []string{"Forms", "Lists", "Permissions", "Templates", "Extensions"}
	for i := range 30 {
		status := "published"
		if i%4 == 0 {
			status = "draft"
		}
		post := Post{
			AuthorID: authors[i%len(authors)].ID, Status: status,
			Title:     fmt.Sprintf("%s, part %d", topics[i%len(topics)], i/len(topics)+1),
			Body:      "An example post.",
			Accent:    "#3b82f6",
			Tags:      db.JSON[[]string]{V: []string{strings.ToLower(topics[i%len(topics)])}},
			Meta:      db.JSON[map[string]string]{V: map[string]string{"description": "An example post."}},
			CreatedAt: time.Now().AddDate(0, 0, i-30),
		}
		if status == "published" {
			post.PublishedAt = &post.CreatedAt
		}
		if err := model.Create(ctx, &post); err != nil {
			return err
		}
		for j := range i % 3 {
			comment := Comment{PostID: post.ID, Name: authors[(i+j+1)%len(authors)].Name, Body: "A helpful post, thank you.", Approved: j == 0}
			if err := model.Create(ctx, &comment); err != nil {
				return err
			}
		}
	}

	return seedCategories(ctx)
}

// seedCategories makes a small tree of categories.
func seedCategories(ctx context.Context) error {
	order := int64(0)
	var add func(parent int64, titles map[string][]string, names ...string) error
	add = func(parent int64, titles map[string][]string, names ...string) error {
		for _, name := range names {
			order++
			category := Category{ParentID: parent, Order: order, Title: name}
			if err := model.Create(ctx, &category); err != nil {
				return err
			}
			if err := add(category.ID, titles, titles[name]...); err != nil {
				return err
			}
		}

		return nil
	}

	return add(0, map[string][]string{
		"Guides":    {"Forms", "Lists", "Permissions"},
		"Lists":     {"Filters", "Actions"},
		"Reference": {"Templates", "Extensions"},
	}, "Guides", "Reference", "News")
}
