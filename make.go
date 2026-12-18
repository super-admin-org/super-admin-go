package admin

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/str"

	"github.com/super-admin-org/super-admin-go/internal/gosource"
)

// MakeCommand writes a resource for a model, with a list, a detail page, and
// a form built from the model's fields, to panel/ in the application.
type MakeCommand struct {
	base   string
	models string
	slug   string
	title  string
}

// Name returns the command's name.
func (*MakeCommand) Name() string { return "admin:make" }

// Description returns the command's summary.
func (*MakeCommand) Description() string {
	return "Write a resource for a model to panel/, built from the model's fields"
}

// Arguments returns the command's arguments.
func (*MakeCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "MODEL", Description: "The model's type, such as Post", Required: true}}
}

// Flags adds the command's options.
func (c *MakeCommand) Flags(flags *flag.FlagSet) {
	flags.StringVar(&c.models, "models", "models", "The `folder` of the models, below the application's")
	flags.StringVar(&c.slug, "slug", "", "The resource's path, such as blog-posts; the model's plural by default")
	flags.StringVar(&c.title, "title", "", "The resource's title; the model's plural by default")
}

// Run writes panel/<plural>.go and adds the resource to panel.Resources.
func (c *MakeCommand) Run(_ context.Context, out *console.Console) error {
	name := strings.TrimSpace(out.Args[0])
	if !typeNamePattern.MatchString(name) {
		return fmt.Errorf("%q isn't the name of an exported Go type, such as Post", name)
	}
	g := generator{Base: c.base}
	module, err := g.Module()
	if err != nil {
		return err
	}
	structs, pkg, err := gosource.ReadStructs(g.Path(c.models))
	if err != nil {
		return err
	}
	fields, ok := structs[name]
	if !ok {
		return fmt.Errorf("%s has no struct %s", filepath.ToSlash(c.models), name)
	}

	plural := str.Plural(name)
	slug := cmp.Or(strings.TrimSpace(c.slug), str.Kebab(plural))
	if err := checkSlug("resource", slug); err != nil {
		return err
	}
	title := cmp.Or(strings.TrimSpace(c.title), str.Headline(plural))
	rel := panelDir + "/" + str.Snake(plural) + ".go"
	l, err := g.AddTo(panelDir+"/panel.go", "Resources", plural+"(),", panelFile)
	if err != nil {
		return err
	}
	source, skipped := resourceSource(resourceStub{
		Func: plural, Model: pkg + "." + name, Slug: slug, Title: title,
		Import: module + "/" + filepath.ToSlash(c.models), Fields: fields, Structs: structs,
	})
	if err := g.Create(rel, source); err != nil {
		return err
	}
	if err := g.Save(l); err != nil {
		return err
	}

	out.Successf("Resource %s written to %s.", title, rel)
	for _, skip := range skipped {
		out.Warnf("%s: choose its input yourself, in the form.", skip)
	}
	if l.Created {
		out.Info("Add the resources in bootstrap/app.go with admin.New(panel.Resources...).")
	}
	out.Info("Run admin:menu to add it to the menu, and admin:permissions to make its permissions.")

	return nil
}

type resourceStub struct {
	Func, Model, Slug, Title, Import string
	Fields                           []gosource.Field
	Structs                          map[string][]gosource.Field
}

// resourceSource returns the source of a resource for the model's fields, and
// the fields it found no input for.
func resourceSource(s resourceStub) (string, []string) {
	var grid, show, form, skipped []string
	searchable := false
	relations := map[string]string{}
	for _, f := range s.Fields {
		kind, _, _ := strings.Cut(f.Tag.Get("model"), ",")
		if kind != "belongs_to" {
			continue
		}
		label := ""
		for _, name := range []string{"Name", "Title", "Username", "Email"} {
			if slices.ContainsFunc(s.Structs[strings.TrimPrefix(f.Type, "*")], func(rf gosource.Field) bool { return rf.Name == name }) {
				label = name

				break
			}
		}
		if label != "" {
			relations[f.Name+"ID"] = f.Name + "." + label
		}
	}

	for _, f := range s.Fields {
		if f.Tag.Get("model") != "" || f.Tag.Get("db") == "-" || strings.HasPrefix(f.Type, "[]") {
			continue
		}
		hidden := f.Tag.Get("json") == "-"
		name, base := f.Name, strings.TrimPrefix(f.Type, "*")
		title := str.Headline(name)
		if path, ok := relations[name]; ok {
			relation, label, _ := strings.Cut(path, ".")
			grid = append(grid, fmt.Sprintf("g.Column(%q, %q)", path, str.Headline(relation)))
			show = append(show, fmt.Sprintf("s.Field(%q, %q)", path, str.Headline(relation)))
			form = append(form, fmt.Sprintf("f.BelongsTo(%q, %q)", relation, label))

			continue
		}
		switch {
		case name == "ID":
			grid = append(grid, `g.Column("ID").Sortable()`)

			continue
		case slices.Contains([]string{"CreatedAt", "UpdatedAt", "DeletedAt"}, name):
			grid = append(grid, fmt.Sprintf("g.Column(%q, %q).Sortable()", name, strings.TrimSuffix(title, " At")))
			show = append(show, fmt.Sprintf("s.Field(%q, %q)", name, strings.TrimSuffix(title, " At")))

			continue
		case strings.Contains(name, "Password"):
			form = append(form, fmt.Sprintf("f.Password(%q)", name))

			continue
		case hidden:
			continue
		}

		input, long := "", false
		switch base {
		case "string":
			switch {
			case strings.Contains(name, "Email"):
				input = "Email"
			case slices.Contains([]string{"URL", "Website", "Link", "Homepage"}, name):
				input = "URL"
			case strings.Contains(name, "Phone"):
				input = "Phone"
			case strings.Contains(name, "Color"):
				input = "Color"
			case slices.Contains([]string{"Body", "Content", "Description", "Text", "Summary", "Notes", "Bio", "Address"}, name):
				input, long = "Textarea", true
			default:
				input = "Text"
			}
		case "bool":
			input = "Switch"
		case "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64":
			input = "Number"
		case "float32", "float64":
			input = "Decimal"
		case "time.Time":
			input = "Datetime"
		case "db.JSON[[]string]":
			input = "Tags"
		case "db.JSON[map[string]string]":
			input = "KeyValue"
		}
		if input == "" {
			skipped = append(skipped, fmt.Sprintf("%s (%s)", name, f.Type))
			form = append(form, fmt.Sprintf("// %s (%s) needs an input of your choice.", name, f.Type))

			continue
		}

		column := fmt.Sprintf("g.Column(%q)", name)
		switch {
		case base == "string" && !searchable && input != "Color":
			column += ".Sortable().Searchable()"
			searchable = true
		case base == "string" && input != "Color", input == "Number", input == "Decimal", input == "Datetime":
			column += ".Sortable()"
		}
		if !long {
			grid = append(grid, column)
		}
		show = append(show, fmt.Sprintf("s.Field(%q)", name))
		form = append(form, fmt.Sprintf("f.%s(%q)", input, name))
	}

	model := s.Model
	source := fmt.Sprintf(`package panel

import (
	admin "github.com/super-admin-org/super-admin-go"

	%q
)

// %[2]s is the panel's resource for %[3]s. Change its list, detail page and
// form here: https://super-admin.org/go/resources
func %[2]s() admin.Resource {
	return admin.NewResource[%[3]s](%[4]q, %[5]q).
		Grid(func(g *admin.Grid[%[3]s]) {
			%[6]s
		}).
		Show(func(s *admin.Show[%[3]s]) {
			%[7]s
		}).
		Form(func(f *admin.Form[%[3]s]) {
			%[8]s
		})
}
`, s.Import, s.Func, model, s.Slug, s.Title,
		strings.Join(grid, "\n"), strings.Join(show, "\n"), strings.Join(form, "\n"))

	return source, skipped
}

// ActionCommand writes an action for the rows of a resource's list to panel/.
type ActionCommand struct {
	base   string
	models string
	model  string
	batch  bool
	grid   bool
	input  bool
}

// Name returns the command's name.
func (*ActionCommand) Name() string { return "admin:action" }

// Description returns the command's summary.
func (*ActionCommand) Description() string {
	return "Write an action for a resource's list to panel/"
}

// Arguments returns the command's arguments.
func (*ActionCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "NAME", Description: "The action's Go name, such as PublishPost", Required: true}}
}

// Flags adds the command's options.
func (c *ActionCommand) Flags(flags *flag.FlagSet) {
	flags.StringVar(&c.model, "model", "", "The model of the resource, such as Post")
	flags.StringVar(&c.models, "models", "models", "The `folder` of the models, below the application's")
	flags.BoolVar(&c.batch, "batch", false, "Run the action on the checked rows")
	flags.BoolVar(&c.grid, "grid", false, "Show the action above the list, for no row in particular")
	flags.BoolVar(&c.input, "input", false, "Ask for input in a form first")
}

// Run writes panel/<name>.go.
func (c *ActionCommand) Run(_ context.Context, out *console.Console) error {
	name := strings.TrimSpace(out.Args[0])
	if !typeNamePattern.MatchString(name) {
		return fmt.Errorf("%q isn't an exported Go name, such as PublishPost", name)
	}
	if !typeNamePattern.MatchString(c.model) {
		return fmt.Errorf("give the model of the resource with --model, such as --model=Post")
	}
	if c.batch && c.grid {
		return fmt.Errorf("an action is for the checked rows (--batch) or above the list (--grid), not both")
	}
	g := generator{Base: c.base}
	module, err := g.Module()
	if err != nil {
		return err
	}
	structs, pkg, err := gosource.ReadStructs(g.Path(c.models))
	if err != nil {
		return err
	}
	if _, ok := structs[c.model]; !ok {
		return fmt.Errorf("%s has no struct %s", filepath.ToSlash(c.models), c.model)
	}

	add, where := "RowAction", "to each row of"
	switch {
	case c.batch:
		add, where = "BatchAction", "to the bar of the checked rows of"
	case c.grid:
		add, where = "GridAction", "above"
	}
	model := pkg + "." + c.model
	inputType, inputDecl, form, in := "admin.NoInput", "", "", "_"
	if c.input {
		inputType, in = name+"Input", "input"
		inputDecl = fmt.Sprintf("\n// %[1]s is what %[2]s asks for.\ntype %[1]s struct {\n\tNote string\n}\n", inputType, name)
		form = fmt.Sprintf("\t\tForm: func(f *admin.Form[%s]) {\n\t\t\tf.Textarea(\"Note\")\n\t\t},\n", inputType)
	}
	source := fmt.Sprintf(`package panel

import (
	"context"

	admin "github.com/super-admin-org/super-admin-go"

	%[1]q
)
%[2]s
// %[3]s adds the action %[4]q %[5]s the list.
// Call it in the resource's Grid:
//
//	Grid(func(g *admin.Grid[%[6]s]) {
//		%[3]s(g)
//	})
func %[3]s(g *admin.Grid[%[6]s]) {
	admin.%[7]s(g, admin.Action[%[6]s, %[8]s]{
		Key:   %[9]q,
		Title: %[4]q,
%[10]s		Handle: func(ctx context.Context, rows []%[6]s, %[11]s %[8]s) (string, error) {
			// Change the rows here. Return admin.Refuse("...") to tell the
			// admin why nothing happened.
			return "Done.", nil
		},
	})
}
`, module+"/"+filepath.ToSlash(c.models), inputDecl, name, sentence(name), where, model, add, inputType, str.Kebab(name), form, in)
	if c.grid {
		source = strings.Replace(source, "rows []", "_ []", 1)
	}
	rel := panelDir + "/" + str.Snake(name) + ".go"
	if err := g.Create(rel, source); err != nil {
		return err
	}
	out.Successf("Action %s written to %s.", sentence(name), rel)
	out.Infof("Call %s(g) in the Grid of the %s resource.", name, c.model)

	return nil
}

// FormCommand writes a page with a form to panel/.
type FormCommand struct {
	base string
}

// Name returns the command's name.
func (*FormCommand) Name() string { return "admin:form" }

// Description returns the command's summary.
func (*FormCommand) Description() string { return "Write a page with a form to panel/" }

// Arguments returns the command's arguments.
func (*FormCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "NAME", Description: "The page's Go name, such as Announcement", Required: true}}
}

// Run writes panel/<name>.go and adds the page to panel.Resources.
func (c *FormCommand) Run(_ context.Context, out *console.Console) error {
	name := strings.TrimSpace(out.Args[0])
	if !typeNamePattern.MatchString(name) {
		return fmt.Errorf("%q isn't an exported Go name, such as Announcement", name)
	}
	g := generator{Base: c.base}
	if _, err := g.Module(); err != nil {
		return err
	}
	title := sentence(name)
	l, err := g.AddTo(panelDir+"/panel.go", "Resources", name+"(),", panelFile)
	if err != nil {
		return err
	}
	source := fmt.Sprintf(`package panel

import (
	admin "github.com/super-admin-org/super-admin-go"
	"go.laravel.com/web"
)

// %[1]sInput is what the %[2]s page asks for.
type %[1]sInput struct {
	Title   string
	Message string
}

// %[1]s is a page with a form: https://super-admin.org/go/pages-and-widgets
func %[1]s() admin.Resource {
	return admin.NewForm(%[3]q, %[2]q, admin.FormPage[%[1]sInput]{
		Form: func(f *admin.Form[%[1]sInput]) {
			f.Text("Title")
			f.Textarea("Message")
		},
		Handle: func(r *web.Request, input %[1]sInput) (string, error) {
			// Use the input here. Return admin.Refuse("...") to tell the
			// admin why nothing happened.
			return "Sent.", nil
		},
	})
}
`, name, title, str.Kebab(name))
	rel := panelDir + "/" + str.Snake(name) + ".go"
	if err := g.Create(rel, source); err != nil {
		return err
	}
	if err := g.Save(l); err != nil {
		return err
	}
	out.Successf("Form page %s written to %s.", title, rel)
	if l.Created {
		out.Info("Add the resources in bootstrap/app.go with admin.New(panel.Resources...).")
	}
	out.Info("Run admin:menu to add it to the menu.")

	return nil
}

// ExtendCommand writes the start of an extension to extensions/<name>.
type ExtendCommand struct {
	base string
}

// Name returns the command's name.
func (*ExtendCommand) Name() string { return "admin:extend" }

// Description returns the command's summary.
func (*ExtendCommand) Description() string {
	return "Write the start of an extension to extensions/<name>"
}

// Arguments returns the command's arguments.
func (*ExtendCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "NAME", Description: "The extension's name, such as backups", Required: true}}
}

// Run writes extensions/<name>/<name>.go.
func (c *ExtendCommand) Run(_ context.Context, out *console.Console) error {
	name := strings.TrimSpace(out.Args[0])
	if !actionKey.MatchString(name) || name[0] < 'a' {
		return fmt.Errorf("an extension's name starts with a letter and has lowercase letters, digits, and dashes, such as backups, not %q", name)
	}
	g := generator{Base: c.base}
	module, err := g.Module()
	if err != nil {
		return err
	}
	pkg := strings.ReplaceAll(name, "-", "")
	title := str.Headline(name)
	source := fmt.Sprintf(`// Package %[1]s is an extension of the admin panel. Install it in
// bootstrap/app.go, then run admin:import %[2]s:
//
//	admin.New(...).Extend(%[1]s.New())
//
// See https://super-admin.org/go/extensions.
package %[1]s

import (
	admin "github.com/super-admin-org/super-admin-go"
	"go.laravel.com/web"
)

// Extension is the %[3]s extension.
type Extension struct{}

// New returns the extension.
func New() *Extension { return &Extension{} }

// Name returns the extension's name.
func (*Extension) Name() string { return %[2]q }

// Register adds the extension's page, its menu item, and its permission.
func (*Extension) Register(panel *admin.Registrar) error {
	panel.Describe(%[3]q, "Describe what the extension does.")
	panel.Permission(%[3]q, "ext.%[2]s", "/%[2]s*")
	panel.Resource(admin.NewPage(%[2]q, %[3]q, page))

	return nil
}

// page returns the widgets of the extension's page.
func page(r *web.Request) (admin.Widget, error) {
	return admin.Alert{Style: "info", Text: "The %[3]s extension works."}, nil
}
`, pkg, name, title)
	rel := "extensions/" + name + "/" + str.Snake(pkg) + ".go"
	if err := g.Create(rel, source); err != nil {
		return err
	}
	out.Successf("Extension %s written to %s.", title, rel)
	out.Infof("Install it with Extend(%s.New()) in bootstrap/app.go, importing %q, then run admin:import %s.", pkg, module+"/extensions/"+name, name)

	return nil
}
