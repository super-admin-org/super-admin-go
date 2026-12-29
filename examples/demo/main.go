// Command demo is a small application with the admin panel. See README.md.
package main

import (
	"cmp"
	"context"
	"fmt"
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
	"github.com/super-admin-org/super-admin-go/extensions/appconfig"
	"github.com/super-admin-org/super-admin-go/extensions/helpers"
	"github.com/super-admin-org/super-admin-go/extensions/logviewer"
	"github.com/super-admin-org/super-admin-go/extensions/scheduling"
)

// Author writes posts.
type Author struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	Position  int64     `json:"position"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Post is an article of a blog.
type Post struct {
	ID          int64                      `json:"id"`
	AuthorID    int64                      `json:"author_id"`
	AdminUserID *int64                     `json:"admin_user_id"`
	Title       string                     `json:"title"`
	Body        string                     `json:"body"`
	Status      string                     `json:"status"`
	Accent      string                     `json:"accent"`
	Tags        db.JSON[[]string]          `json:"tags"`
	Meta        db.JSON[map[string]string] `json:"meta"`
	PublishedAt *time.Time                 `json:"published_at"`
	CreatedAt   time.Time                  `json:"created_at"`
	UpdatedAt   time.Time                  `json:"updated_at"`

	Author   *Author   `json:"author,omitzero" model:"belongs_to"`
	Comments []Comment `json:"comments,omitzero" model:"has_many"`
}

// Category groups posts. Categories form a tree: a top category has the
// parent 0.
type Category struct {
	ID        int64     `json:"id"`
	ParentID  int64     `json:"parent_id"`
	Order     int64     `json:"order"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Comment is a reader's comment on a post.
type Comment struct {
	ID        int64     `json:"id"`
	PostID    int64     `json:"post_id"`
	Name      string    `json:"name"`
	Body      string    `json:"body"`
	Approved  bool      `json:"approved"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func main() { laravel.Run(options()) }

func options() laravel.Options {
	return laravel.Options{
		Drivers: []db.Driver{sqlite.Driver},
		Packages: []laravel.Package{
			admin.New(posts(), authors(), categories(), announcement(), inviteAuthor()).
				Dashboard(dashboard).
				Navbar(func(context.Context) (admin.Navbar, error) {
					return admin.Navbar{Right: []admin.Widget{
						admin.HTML(`<a href="https://super-admin.org/go/" class="glass-btn glass-btn-secondary text-sm"><i class="icon-book"></i> Docs</a>`),
					}}, nil
				}).
				Extend(logviewer.New(), scheduling.New().AllowRun(), helpers.New(), appconfig.New()).
				Manual("announcement", announcementManual),
		},
		Migrations: []db.Migration{
			{Name: "2026_12_16_000000_create_blog_tables", Run: createTables},
			{Name: "2026_12_18_000000_create_categories_table", Run: createCategoriesTable},
			{Name: "2026_12_19_000000_add_position_to_authors_table", Run: addPositionToAuthors},
			{Name: "2026_12_24_000000_add_owner_to_posts_table", Run: addOwnerToPosts},
		},
		Seeders: []laravel.Seeder{{Name: "blog", Run: seed}},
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
		// While the user hierarchy is on, admins reach their own posts and those
		// of the users below them.
		OwnedBy("AdminUserID").
		Grid(func(g *admin.Grid[Post]) {
			g.Column("ID").Sortable()
			// The admin renames a post in the list; the form's rules check it.
			g.Column("Title").Sortable().Searchable().Limit(50).Editable().Help("Click the pencil to rename a post.")
			g.Column("Author.Name", "Author")
			g.Column("Status").Sortable().Select()
			g.Column("Accent").Copyable().Hide()
			g.Column("CreatedAt", "Created").Sortable().DateTime("2 Jan 2006").Filter()
			g.Filter(func(f *admin.Filter[Post]) {
				f.Like("Title")
				f.Equal("Status").Select(statuses...).Selector()
			})
			g.Header(func(ctx context.Context, rows *model.Builder[Post]) any {
				drafts, err := rows.Where("status", "=", "draft").Count(ctx)
				if err != nil || drafts == 0 {
					return nil
				}

				return admin.Alert{Style: "info", Text: fmt.Sprintf("%d of these posts are drafts.", drafts)}
			})
			admin.RowAction(g, admin.Action[Post, admin.NoInput]{
				Key: "publish", Title: "Publish", Icon: "icon-upload", Confirm: "Publish this post?",
				// The button is on the detail page too, and the message opens in a dialog.
				Detail: true, Alert: true,
				Handle: func(ctx context.Context, posts []Post, _ admin.NoInput) (string, error) {
					if posts[0].Status == "published" {
						return "", admin.Refuse("The post is published already.")
					}

					return posts[0].Title + " is published.", model.Update(ctx, &posts[0], db.Values{"status": "published", "published_at": time.Now().UTC()})
				},
			})
			admin.RowAction(g, admin.Action[Post, Comment]{
				Key: "comment", Title: "Add a comment", Icon: "icon-comment",
				Form: func(f *admin.Form[Comment]) {
					f.Text("Name")
					f.Textarea("Body")
				},
				Handle: func(ctx context.Context, posts []Post, comment Comment) (string, error) {
					comment.PostID, comment.Approved = posts[0].ID, true

					return "Comment added.", model.Create(ctx, &comment)
				},
				// After it, the admin sees the post with its comments.
				Detail: true,
				Then: func(_ context.Context, posts []Post) string {
					return fmt.Sprintf("/admin/posts/%d", posts[0].ID)
				},
			})
			admin.BatchAction(g, admin.Action[Post, admin.NoInput]{
				Key: "draft", Title: "Back to drafts", Icon: "icon-undo",
				Handle: func(ctx context.Context, posts []Post, _ admin.NoInput) (string, error) {
					for i := range posts {
						if err := model.Update(ctx, &posts[i], db.Values{"status": "draft"}); err != nil {
							return "", err
						}
					}

					return fmt.Sprintf("%d posts are drafts again.", len(posts)), nil
				},
			})
			g.BatchEdit()
			g.QuickCreate("Title", "AuthorID", "Body")
			g.DoubleClick()
			g.HotKeys()
		}).
		Show(func(s *admin.Show[Post]) {
			s.Field("Title")
			s.Field("Author.Name", "Author")
			s.Field("Status").Using(map[string]string{"draft": "Draft", "published": "Published"}).Label(map[string]string{"Published": "success"})
			s.Field("Body")
			s.Field("Size").Display(func(post Post) any { return len(post.Body) }).FileSize()
			s.Field("Tags")
			s.Field("Meta", "Meta tags").JSON()
			s.Field("PublishedAt", "Published at").DateTime("2 Jan 2006 15:04")
		}).
		Form(func(f *admin.Form[Post]) {
			f.Tab("Content", func(f *admin.Form[Post]) {
				f.Text("Title").Rules(rule.Max(120))
				f.BelongsTo("Author", "Name")
				f.Radio("Status").Options(statuses...).Default("draft").Buttons().
					When("published", func(f *admin.Form[Post]) {
						f.Datetime("PublishedAt", "Published at").Help("Leave empty for now.")
					})
				f.Textarea("Body")
			})
			f.Tab("Details", func(f *admin.Form[Post]) {
				f.Tags("Tags").Options(admin.Choice("go", "go"), admin.Choice("laravel", "laravel"))
				f.Color("Accent").Default("#3b82f6")
				f.Fieldset("Search engines", func(f *admin.Form[Post]) {
					f.KeyValue("Meta", "Meta tags").Help("Such as description and keywords.")
				}).Collapsed()
			})
			f.Tab("Comments", func(f *admin.Form[Post]) {
				admin.HasMany(f, "Comments", func(f *admin.Form[Comment]) {
					f.Text("Name")
					f.Textarea("Body")
					f.Switch("Approved")
				})
			})
		}).
		// A published post gets the time it was published.
		Saving(func(_ context.Context, post *Post, _ bool) error {
			if post.Status == "published" && post.PublishedAt == nil {
				now := time.Now().UTC()
				post.PublishedAt = &now
			}

			return nil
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
		admin.Callout{Style: "info", Title: "Try it", Text: "Send an announcement, or invite an author in two steps, from the menu."},
		admin.Collapse{
			{Title: "Where do posts come from?", Content: admin.Text("The seeder writes thirty posts by three authors."), Open: true},
			{Title: "Who can log in?", Content: admin.Text("The account admin, with the password admin.")},
		},
	}, err
}

// Announcement is the input of a form that isn't a table's.
type Announcement struct {
	Subject string
	Message string
	Urgent  bool
}

// announcement is a page with a form whose input goes to the log.
func announcement() admin.Resource {
	return admin.NewForm("announcement", "Announcement", admin.FormPage[Announcement]{
		Description: "Sends a message to every author. This demo writes it to the log.",
		Form: func(f *admin.Form[Announcement]) {
			f.Text("Subject").Rules(rule.Max(80))
			f.Textarea("Message")
			f.Switch("Urgent")
		},
		Handle: func(r *web.Request, a Announcement) (string, error) {
			slog.InfoContext(r, "An announcement.", "subject", a.Subject, "urgent", a.Urgent)

			return "The announcement is in the log.", nil
		},
		Submit:  "Send",
		Confirm: "Send this to every author?",
	})
}

// announcementManual explains the page Announcement under its form, as the
// panel's own pages do.
var announcementManual = admin.Manual{
	Title:   "Announcement",
	English: "Send a message to every author.",
	Bangla:  "সব লেখককে একটি বার্তা পাঠান।",
	Steps: []admin.ManualStep{
		{Target: "#subject", English: "Type the subject.", Bangla: "বিষয় লিখুন।"},
		{Target: "#message", English: "Type the message.", Bangla: "বার্তা লিখুন।"},
		{Target: "#urgent", English: "Turn on Urgent for news that can't wait.", Bangla: "জরুরি খবরের জন্য Urgent চালু করুন।"},
		{English: "Press Send, and confirm.", Bangla: "Send চাপুন, তারপর নিশ্চিত করুন।"},
	},
	Needs: []admin.ManualNeed{
		{Page: "authors", English: "The message goes to the authors.", Bangla: "বার্তাটি লেখকদের কাছে যায়।"},
	},
}

// AuthorName and AuthorContact are the inputs of the steps of an invitation.
type AuthorName struct{ Name string }

type AuthorContact struct{ Email string }

// inviteAuthor adds an author in two steps.
func inviteAuthor() admin.Resource {
	return admin.NewSteps("invite-author", "Invite an author", func(r *web.Request, steps admin.Steps) (string, error) {
		author := Author{Name: admin.StepInput[AuthorName](steps, "name").Name, Email: admin.StepInput[AuthorContact](steps, "contact").Email}
		if exists, err := model.Query[Author]().Where("email", "=", author.Email).Exists(r); err != nil || exists {
			return "", cmp.Or(err, admin.Refuse("An author has this email already."))
		}

		return author.Name + " is an author now.", model.Create(r, &author)
	},
		admin.Step("name", "Name", func(f *admin.Form[AuthorName]) { f.Text("Name").Rules(rule.Max(80)) }),
		admin.Step("contact", "Contact", func(f *admin.Form[AuthorContact]) { f.Email("Email") }),
	)
}

// categories shows the rows as a tree that the admin orders by dragging.
func categories() admin.Resource {
	return admin.NewResource[Category]("categories", "Categories").
		Tree(func(t *admin.Tree[Category]) { t.MaxDepth(3) }).
		Form(func(f *admin.Form[Category]) {
			f.TreeParent("ParentID", "Parent")
			f.Text("Title").Rules(rule.Max(80))
		})
}

// authors has the default detail page and form, built from the model's
// fields, and a list that the admin orders by dragging the rows.
func authors() admin.Resource {
	return admin.NewResource[Author]("authors", "Authors").
		Grid(func(g *admin.Grid[Author]) {
			g.Column("Name").Searchable()
			g.Column("Email")
			g.Column("CreatedAt", "Created")
			g.Sortable("Position")
		})
}

func addOwnerToPosts(ctx context.Context) error {
	return schema.Alter(ctx, "posts", func(table *schema.Blueprint) {
		table.BigInteger("admin_user_id").Nullable().Index()
	})
}

func addPositionToAuthors(ctx context.Context) error {
	return schema.Alter(ctx, "authors", func(table *schema.Blueprint) {
		table.Integer("position").Default(0)
	})
}

func createCategoriesTable(ctx context.Context) error {
	return schema.Create(ctx, "categories", func(table *schema.Blueprint) {
		table.ID()
		table.BigInteger("parent_id").Default(0)
		table.Integer("order").Default(0)
		table.String("title")
		table.Timestamps()
	})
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

	err = schema.Create(ctx, "posts", func(table *schema.Blueprint) {
		table.ID()
		table.BigInteger("author_id").Index()
		table.String("title")
		table.Text("body")
		table.String("status")
		table.String("accent")
		table.JSON("tags")
		table.JSON("meta")
		table.Timestamp("published_at").Nullable()
		table.Timestamps()
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "comments", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("post_id").Constrained().CascadeOnDelete()
		table.String("name")
		table.Text("body")
		table.Boolean("approved")
		table.Timestamps()
	})
}
