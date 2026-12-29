# Super Admin for Laravel Go

Super Admin (`super-admin`) is an admin panel for [Laravel for Go](https://laravel.com/go/docs) applications. List your Go models, and the panel builds a list, a create form, an edit form and a detail page for each one, behind its own login.

![List of posts in the panel](.github/screenshot.png)

It is the Go edition of [super-admin-org/super-admin](https://github.com/super-admin-org/super-admin), with the same tables, permission rules and Tailwind Light look.

## Features

- **Resources:** list, create, edit, detail and delete pages from a model's struct fields, without configuration.
- **Lists:** sorting, search, filters, relationship columns, deleting several rows and CSV export.
- **Forms:** 19 inputs, such as selects, switches, dates, relationships, and file and image uploads, with your own validation rules.
- **Detail pages, dashboard and your own pages:** related rows, boxes, numbers, tables, tabs and alerts.
- **Admin accounts:** separate from your application's users, with roles, permissions, a menu per role, "Remember me" and two-factor login.
- **User hierarchy:** every admin has a parent. Permissions and list rows flow up, never down, and nobody grants more than they have.
- **Operation log:** what each admin did, without passwords and other secrets.
- **Change history:** the values before and after of every change in the panel. Roll back one change, or a whole request.
- **Templates and extensions:** change the look, or add pages from a package. A log viewer, scheduled tasks, tools for developers, and settings of your application are included.
- **One binary:** views, styles, scripts and icons are embedded. Your application needs no Node.js.
- **User manual:** every page explains its steps under its content, in English, Bangla or both, and links to the [full manual with pictures](https://super-admin.org/go/manual/).

## Requirements

- Go 1.27.1 or later
- Laravel for Go 0.3 (`go.laravel.com v0.3.0`)
- SQLite, PostgreSQL or MySQL

## Installation

Add the module to your application:

```bash
go get github.com/super-admin-org/super-admin-go@latest
```

Register the panel in `bootstrap/app.go`, with a resource for each model:

```go
import (
	admin "github.com/super-admin-org/super-admin-go"

	"app/models"
)

func Options() laravel.Options {
	return laravel.Options{
		// ...
		Packages: []laravel.Package{
			admin.New(
				admin.NewResource[models.Post]("posts", "Posts"),
			),
		},
	}
}
```

Create the tables and the first account, then start the application:

```bash
go mod tidy
laravel migrate
laravel admin:install
laravel serve
```

Open `/admin` and log in as `admin` / `admin`.

> [!WARNING]
> Change the default password before anyone else can reach the panel: choose **User setting** in the menu under your name, or run `laravel admin:reset-password`.

## Configure a resource

Without configuration, a resource shows every column and an input for every field. Choose your own with `Grid`, `Form` and `Show`:

```go
admin.NewResource[models.Post]("posts", "Posts").
	Grid(func(g *admin.Grid[models.Post]) {
		g.Column("ID").Sortable()
		g.Column("Title").Sortable().Searchable()
		g.Column("Author.Name", "Author")
	}).
	Form(func(f *admin.Form[models.Post]) {
		f.Text("Title").Rules(rule.Max(200))
		f.BelongsTo("Author", "Name")
		f.Textarea("Body")
	})
```

A misspelled field or a wrong type stops the application at startup, not when someone opens the page.

## Try the demo

[`examples/demo`](examples/demo) is a small blog that runs on SQLite. Clone this repository and follow the [steps in its README](examples/demo/README.md).

## Documentation

The full documentation, in English and Bangla, is at <https://super-admin.org/go/>.

## Versions

This package stays at `0.x` while Laravel for Go does. Until `1.0.0`, a new minor version, such as `0.2.0`, may change the API. The [changelog](CHANGELOG.md) lists every such change. Laravel for Go may also change between its own releases, so upgrade one of the two at a time.

## Contributing

Run the tests with `go test ./...`. They use SQLite in memory. To test another database, set its URL in `ADMIN_TEST_DATABASE_URL` and add `-p 1`.

The styles and scripts are built from `resources/` into `dist/`, which is committed. After a change there, or a new Tailwind class in a view, run `npm ci` and `npm run build`.

## Security

Please don't open a public issue for a security problem. Use **Report a vulnerability** on the repository's [Security page](https://github.com/super-admin-org/super-admin-go/security).

## License

[MIT](LICENSE). The embedded icon fonts have their own license, see [third-party notices](THIRD_PARTY_NOTICES.md).
