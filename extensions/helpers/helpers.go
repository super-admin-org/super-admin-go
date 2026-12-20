// Package helpers is an extension of Super Admin with tools for developers:
//
//   - Scaffold writes a model, a migration and a resource of the panel from a
//     form, into the application's source.
//   - Database terminal runs SQL on the application's database connections.
//   - Commands runs the application's console commands.
//   - Routes lists the application's routes.
//
// Install it in bootstrap/app.go, then run migrate and admin:import:
//
//	admin.New(panel.Resources...).Extend(helpers.New())
//
// The terminals run any SQL and any command, so give the extension's
// permission only to developers, and think twice before you install it in
// production.
package helpers

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"

	"go.laravel.com/db"
	"go.laravel.com/process"
	"go.laravel.com/routing"

	admin "github.com/super-admin-org/super-admin-go"
)

//go:embed views
var views embed.FS

// commandLimit is how long a command from the panel may run, unless
// CommandTimeout says otherwise.
const commandLimit = time.Minute

// Extension is the helpers. Create it with New.
type Extension struct {
	commandTimeout time.Duration
}

// New returns the helpers.
func New() *Extension { return &Extension{commandTimeout: commandLimit} }

// CommandTimeout sets how long a command that the Commands page runs may take
// before it is stopped. The default is a minute.
func (e *Extension) CommandTimeout(timeout time.Duration) *Extension {
	e.commandTimeout = timeout

	return e
}

// Name returns the extension's name.
func (*Extension) Name() string { return "helpers" }

// Register adds the pages, their menu items, their permission, and the
// migration of the scaffolds' tables.
func (e *Extension) Register(panel *admin.Registrar) error {
	files, err := fs.Sub(views, "views")
	if err != nil {
		return err
	}
	base := panel.App().Config().App.BasePath
	program := &binary{}

	panel.Describe("Helpers", "Tools for developers: a scaffold that writes a model, a migration and a resource, terminals for the database and the commands, and the routes.")
	panel.MenuGroup("Helpers", "icon-cogs")
	panel.SubMenu("Helpers", "Scaffold", "icon-keyboard", "helpers/scaffold")
	panel.SubMenu("Helpers", "Database terminal", "icon-database", "helpers/terminal/database")
	panel.SubMenu("Helpers", "Commands", "icon-terminal", "helpers/terminal/commands")
	panel.SubMenu("Helpers", "Routes", "icon-list-alt", "helpers/routes")
	panel.Permission("Admin helpers", "ext.helpers", "/helpers*")
	for _, page := range []string{"helpers/scaffold", "helpers/scaffold/form", "helpers/terminal/database", "helpers/terminal/commands", "helpers/routes"} {
		panel.Manual(page, manuals[page])
	}
	panel.Views(files)
	panel.App().Migrations(db.Migration{Name: "2024_01_01_000000_create_scaffolds_table", Run: createScaffoldsTables})
	panel.Resource(scaffolds(base))

	terminal := &terminal{base: base, program: program, timeout: e.commandTimeout, cfg: panel.App().Config()}
	panel.Routes(func(route *routing.Router) {
		route.Get("/helpers/terminal/database", terminal.database).Name("database")
		route.Post("/helpers/terminal/database", terminal.runDatabase).Name("database.run")
		route.Get("/helpers/terminal/commands", terminal.commands).Name("commands")
		route.Post("/helpers/terminal/commands", terminal.runCommand).Name("commands.run")
		route.Get("/helpers/routes", terminal.routes).Name("routes")
	})

	return nil
}

// binary runs the application's own program, as the scheduler does, for what
// only the application knows: its commands and its routes. What it prints
// doesn't change while the program runs, so it is kept.
type binary struct {
	mu   sync.Mutex
	kept map[string]string
}

// output runs the program with args in the folder base, and keeps what it
// prints when it succeeds.
func (b *binary) output(ctx context.Context, base string, args ...string) (string, error) {
	key := strings.Join(args, "\x00")
	b.mu.Lock()
	out, ok := b.kept[key]
	b.mu.Unlock()
	if ok {
		return out, nil
	}

	program, err := os.Executable()
	if err != nil {
		return "", err
	}
	result, err := process.Dir(base).Timeout(30*time.Second).Run(ctx, program, args...)
	if err != nil {
		return "", err
	}
	if result.Failed() {
		return "", errors.New(strings.TrimSpace(result.Output + "\n" + result.ErrorOutput))
	}

	b.mu.Lock()
	if b.kept == nil {
		b.kept = map[string]string{}
	}
	b.kept[key] = result.Output
	b.mu.Unlock()

	return result.Output, nil
}

// splitArgs splits a command line into its arguments, as a shell does with
// quotes: 'a b' and "a b" are one argument.
func splitArgs(line string) ([]string, error) {
	var args []string
	var current strings.Builder
	quote, started := rune(0), false
	for _, r := range line {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			current.WriteRune(r)
		case r == '"' || r == '\'':
			quote, started = r, true
		case unicode.IsSpace(r):
			if started {
				args = append(args, current.String())
				current.Reset()
				started = false
			}
		default:
			current.WriteRune(r)
			started = true
		}
	}
	if quote != 0 {
		return nil, errors.New("a quote isn't closed")
	}
	if started {
		args = append(args, current.String())
	}

	return args, nil
}
