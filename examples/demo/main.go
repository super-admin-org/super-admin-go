// Command demo is a small application with the admin panel. See README.md.
package main

import (
	"context"
	"log/slog"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/model"
	"go.laravel.com/schedule"
	"go.laravel.com/schema"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	admin "github.com/super-admin-org/super-admin-go"
	"github.com/super-admin-org/super-admin-go/extensions/logviewer"
	"github.com/super-admin-org/super-admin-go/extensions/scheduling"
)

// Author writes posts.
type Author struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Post is an article of a blog.
type Post struct {
	ID        int64     `json:"id"`
	AuthorID  int64     `json:"author_id"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	Author *Author `json:"author,omitzero" model:"belongs_to"`
}

func main() { laravel.Run(options()) }

func options() laravel.Options {
	return laravel.Options{
		Drivers: []db.Driver{sqlite.Driver},
		Packages: []laravel.Package{
			// Authors has the default pages, built from the model's fields.
			admin.New(posts(), admin.NewResource[Author]("authors", "Authors")).
				Dashboard(dashboard).
				Extend(logviewer.New(), scheduling.New().AllowRun()),
		},
		Migrations: []db.Migration{{Name: "2026_12_16_000000_create_blog_tables", Run: createTables}},
		Seeders:    []laravel.Seeder{{Name: "blog", Run: seed}},
		Schedule: func(_ context.Context, s *schedule.Schedule) {
			s.Command("cache:prune").DailyAt("02:30")
			s.Call("Count the posts", func(ctx context.Context) error {
				count, err := model.Query[Post]().Count(ctx)
				slog.InfoContext(ctx, "Counted the posts.", "posts", count)

				return err
			}).EveryFiveMinutes()
		},
	}
}

// posts shows what a resource can configure.
func posts() admin.Resource {
	statuses := []admin.Option{admin.Choice("draft", "Draft"), admin.Choice("published", "Published")}

	return admin.NewResource[Post]("posts", "Posts").
		Grid(func(g *admin.Grid[Post]) {
			g.Column("ID").Sortable()
			g.Column("Title").Sortable().Searchable().Limit(50)
			g.Column("Author.Name", "Author")
			g.Column("Status").Sortable().Label(map[string]string{"published": "success"})
			g.Column("CreatedAt", "Created").Sortable().DateTime("2 Jan 2006")
			g.Filter(func(f *admin.Filter[Post]) {
				f.Like("Title")
				f.Equal("Status").Select(statuses...)
				f.Between("CreatedAt", "Created")
			})
		}).
		Form(func(f *admin.Form[Post]) {
			f.Text("Title").Rules(rule.Max(120))
			f.BelongsTo("Author", "Name")
			f.Select("Status").Options(statuses...).Default("draft")
			f.Textarea("Body")
		})
}

func dashboard(r *web.Request) (admin.Widget, error) {
	posts, err := model.Query[Post]().Count(r)
	if err != nil {
		return nil, err
	}
	authors, err := model.Query[Author]().Count(r)

	return admin.Stack{
		admin.Row{
			admin.InfoBox{Title: "Posts", Value: posts, Icon: "icon-file-alt", URL: admin.URL(r, "posts")},
			admin.InfoBox{Title: "Authors", Value: authors, Icon: "icon-users", Color: "success", URL: admin.URL(r, "authors")},
		},
		admin.Box{Title: "Welcome", Content: admin.Text("This is the example application of Super Admin for Laravel Go.")},
	}, err
}

func createTables(ctx context.Context) error {
	err := schema.Create(ctx, "authors", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.String("email").Unique()
		table.Timestamps()
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "posts", func(table *schema.Blueprint) {
		table.ID()
		table.BigInteger("author_id").Index()
		table.String("title")
		table.Text("body")
		table.String("status")
		table.Timestamps()
	})
}
