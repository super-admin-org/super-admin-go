package main

import (
	"context"
	"fmt"
	"time"

	"go.laravel.com/model"
)

// seed fills the tables with a few authors and their posts.
func seed(ctx context.Context) error {
	authors := []Author{
		{Name: "Ada Lovelace", Email: "ada@example.com"},
		{Name: "Alan Turing", Email: "alan@example.com"},
		{Name: "Grace Hopper", Email: "grace@example.com"},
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
			CreatedAt: time.Now().AddDate(0, 0, i-30),
		}
		if err := model.Create(ctx, &post); err != nil {
			return err
		}
	}

	return nil
}
