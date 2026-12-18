package helpers

import (
	"cmp"
	"context"
	"fmt"
	"html/template"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	admin "github.com/super-admin-org/super-admin-go"
	"github.com/super-admin-org/super-admin-go/internal/gosource"
)

// Scaffold is a table that the scaffold writes the code of: a model, a
// migration, and a resource of the panel.
type Scaffold struct {
	ID int64 `json:"id"`
	// Table is the table's name.
	Table string `json:"table_name" db:"table_name"`
	// ModelName is the model's type name. The table's singular is the default.
	ModelName *string `json:"model_name"`
	// Path is the resource's path in the panel. The model's plural is the
	// default.
	Path *string `json:"path"`
	// Writes is what saving writes: model, migration, resource, and menu.
	Writes     db.JSON[[]string] `json:"writes"`
	Timestamps bool              `json:"timestamps"`
	CreatedAt  time.Time         `json:"created_at"`
	UpdatedAt  time.Time         `json:"updated_at"`

	Columns []ScaffoldColumn `json:"columns,omitzero" model:"has_many"`
}

// TableName names the scaffolds' table.
func (Scaffold) TableName() string { return "helper_scaffolds" }

// ScaffoldColumn is a column of a scaffold's table.
type ScaffoldColumn struct {
	ID         int64 `json:"id"`
	ScaffoldID int64 `json:"scaffold_id"`
	// Position orders the columns.
	Position int64  `json:"position"`
	Name     string `json:"name"`
	// Type is one of columnTypes.
	Type     string  `json:"type"`
	Nullable bool    `json:"nullable"`
	Index    *string `json:"key_type" db:"key_type"`
	Default  *string `json:"default_value" db:"default_value"`
	Comment  *string `json:"comment"`
	// Input is the form's input; empty chooses one by the type.
	Input *string `json:"input_type" db:"input_type"`
	// Options is where a select's or radio's options come from: "static", or
	// a model's type name.
	Options *string `json:"option_source" db:"option_source"`
	// Values and Labels are the static options, separated by commas, and
	// Labels a model's field to show.
	Values *string `json:"option_values" db:"option_values"`
	Labels *string `json:"option_labels" db:"option_labels"`
}

// TableName names the columns' table.
func (ScaffoldColumn) TableName() string { return "helper_scaffold_columns" }

// createScaffoldsTables is the extension's migration.
func createScaffoldsTables(ctx context.Context) error {
	err := schema.Create(ctx, "helper_scaffolds", func(table *schema.Blueprint) {
		table.ID()
		table.String("table_name")
		table.String("model_name").Nullable()
		table.String("path").Nullable()
		table.JSON("writes").Nullable()
		table.Boolean("timestamps").Default(true)
		table.Timestamps()
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "helper_scaffold_columns", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("scaffold_id").References("helper_scaffolds").CascadeOnDelete()
		table.Integer("position").Default(0)
		table.String("name")
		table.String("type")
		table.Boolean("nullable").Default(false)
		table.String("key_type").Nullable()
		table.String("default_value").Nullable()
		table.String("comment").Nullable()
		table.String("input_type").Nullable()
		table.String("option_source").Nullable()
		table.Text("option_values").Nullable()
		table.String("option_labels").Nullable()
	})
}

var (
	tableNamePattern  = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	columnNamePattern = tableNamePattern
	typeNamePattern   = regexp.MustCompile(`^[A-Z][A-Za-z0-9]*$`)
	pathPattern       = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

// writes are what saving a scaffold may write.
var writes = []admin.Option{
	admin.Choice("model", "Model"),
	admin.Choice("migration", "Migration"),
	admin.Choice("resource", "Resource"),
	admin.Choice("menu", "Menu item"),
}

// scaffolds is the resource of the scaffolds. base is the application's
// folder, where saving writes the code.
func scaffolds(base string) admin.Resource {
	dir := gosource.Dir{Base: base}
	// changing holds a scaffold as it was before its form, from Saving to
	// Saved.
	var changing sync.Map

	return admin.NewResource[Scaffold]("helpers/scaffold", "Scaffold").
		Grid(func(g *admin.Grid[Scaffold]) {
			g.Column("ID").Sortable()
			g.Column("Table").Sortable().Searchable()
			g.Column("ModelName", "Model").Display(func(s Scaffold) any { return modelName(s) })
			g.Column("Path").Display(func(s Scaffold) any { return resourcePath(s) })
			g.Column("UpdatedAt", "Saved").Sortable()
			g.OrderByDesc("ID")
			admin.GridAction(g, admin.Action[Scaffold, tableChoice]{
				Key: "from-table", Title: "Start from a table", Icon: "icon-database",
				Form: func(f *admin.Form[tableChoice]) {
					f.Select("Table").OptionsFrom(tableOptions).Required().
						Help("The scaffold takes the table's columns. Saving it writes a model and a resource for the table.")
				},
				Handle: func(ctx context.Context, _ []Scaffold, input tableChoice) (string, error) {
					s, err := scaffoldOf(ctx, input.Table)
					if err != nil {
						return "", err
					}

					return fmt.Sprintf("The scaffold of %s is ready to save.", s.Table), nil
				},
				Then: func(ctx context.Context, _ []Scaffold) string {
					latest, err := model.Query[Scaffold]().OrderByDesc("id").First(ctx)
					if err != nil {
						return ""
					}

					return admin.URL(ctx, fmt.Sprintf("helpers/scaffold/%d/edit", latest.ID))
				},
			})
			admin.RowAction(g, admin.Action[Scaffold, admin.NoInput]{
				Key: "remove-files", Title: "Remove its files", Icon: "icon-trash", Danger: true, Detail: true,
				Confirm: "Remove the model, the migration and the resource that this scaffold wrote? They are copied to storage/scaffold_backups first.",
				Handle: func(ctx context.Context, rows []Scaffold, _ admin.NoInput) (string, error) {
					var removed []string
					for _, s := range rows {
						files, err := removeFiles(ctx, dir, s, time.Now())
						if err != nil {
							return "", err
						}
						removed = append(removed, files...)
					}
					if len(removed) == 0 {
						return "There were no files to remove.", nil
					}

					return "Removed " + strings.Join(removed, ", ") + ". Rebuild the application.", nil
				},
			})
		}).
		Show(func(s *admin.Show[Scaffold]) {
			s.Field("Table")
			s.Field("ModelName", "Model")
			s.Field("Path")
			s.Field("Writes")
			s.Field("Timestamps")
			s.Field("UpdatedAt", "Saved")
			s.Content(func(r *web.Request, item Scaffold) (admin.Widget, error) {
				columns, err := columnsOf(r.Context(), item.ID)
				if err != nil {
					return nil, err
				}
				item.Columns = columns
				p, err := plan(dir, item, time.Now())
				if err != nil {
					return admin.Alert{Style: "warning", Title: "The code can't be written yet", Text: err.Error()}, nil
				}
				var tabs admin.Tabs
				for _, file := range p.files {
					tabs = append(tabs, admin.Tab{
						Title:   file.rel,
						Content: admin.HTML(`<pre class="max-h-[36rem] overflow-auto rounded-lg bg-gray-900 p-4 font-mono text-xs leading-relaxed text-gray-100">` + template.HTMLEscapeString(file.source) + `</pre>`),
					})
				}
				if len(tabs) == 0 {
					return admin.Text("Saving writes no file: choose what it writes in the form."), nil
				}

				return admin.Box{Title: "The code that saving writes", Content: tabs}, nil
			})
		}).
		Form(func(f *admin.Form[Scaffold]) {
			f.Text("Table").Required().Rules(rule.Regex(tableNamePattern.String())).
				Help("Lowercase letters, digits and underscores, such as blog_posts.")
			f.Text("ModelName", "Model").Rules(rule.Regex(typeNamePattern.String())).
				Help("The model's Go type, such as BlogPost. Empty takes the table's singular.")
			f.Text("Path").Rules(rule.Regex(pathPattern.String())).
				Help("The resource's path in the panel, such as blog-posts. Empty takes the model's plural.")
			f.Checkbox("Writes", "Write").Options(writes...).Default([]string{"model", "migration", "resource", "menu"})
			f.Switch("Timestamps").Default(true).Help("Adds created_at and updated_at.")
			admin.HasMany(f, "Columns", func(f *admin.Form[ScaffoldColumn]) {
				f.Number("Position", "#")
				f.Text("Name").Required()
				f.Select("Type").Options(typeOptions()...).Default("string").Required()
				f.Switch("Nullable")
				f.Select("Index").Options(admin.Choice("unique", "Unique"), admin.Choice("index", "Index"))
				f.Text("Default")
				f.Text("Comment")
				f.Select("Input").Options(inputOptions()...)
				f.Select("Options").OptionsFrom(func(context.Context) ([]admin.Option, error) { return optionSources(dir), nil })
				f.Text("Values").Placeholder("draft,published")
				f.Text("Labels").Placeholder("Draft,Published")
			}).Help("The id column comes first by itself. A select or radio takes static options, with values and labels separated by commas, or a model's rows: then its column ends in _id, and Labels names the model's field to show.")
		}).
		Saved(func(ctx context.Context, item *Scaffold, _ bool) error {
			before, _ := changing.LoadAndDelete(item)
			columns, err := columnsOf(ctx, item.ID)
			if err != nil {
				return err
			}
			item.Columns = columns
			now := time.Now()
			p, err := plan(dir, *item, now)
			if err != nil {
				return admin.Refuse(err.Error())
			}
			// A scaffold that writes other files now removes those it wrote.
			if before, ok := before.(*Scaffold); ok {
				if old, err := plan(dir, *before, now); err == nil && old.key() != p.key() {
					if _, err := removeFiles(ctx, dir, *before, now); err != nil {
						return err
					}
				}
			}

			return p.write(ctx, dir, now)
		}).
		Saving(func(ctx context.Context, item *Scaffold, creating bool) error {
			if !creating {
				if before, err := model.Query[Scaffold]().WhereEq("id", item.ID).First(ctx); err == nil {
					before.Columns, _ = columnsOf(ctx, before.ID)
					changing.Store(item, &before)
				}
			}

			return nil
		})
}

// tableChoice is the input of "Start from a table".
type tableChoice struct {
	Table string `json:"table"`
}

// tableOptions are the application's tables, without the panel's.
func tableOptions(ctx context.Context) ([]admin.Option, error) {
	tables, err := schema.Tables(ctx)
	if err != nil {
		return nil, err
	}
	var options []admin.Option
	for _, t := range tables {
		if ownTable(t.Name) {
			continue
		}
		options = append(options, admin.Choice(t.Name, t.Name))
	}
	slices.SortFunc(options, func(a, b admin.Option) int { return strings.Compare(a.Label, b.Label) })

	return options, nil
}

// ownTable is whether a table is the panel's, the framework's, or the
// helpers'.
func ownTable(name string) bool {
	return strings.HasPrefix(name, "admin_") || strings.HasPrefix(name, "helper_") ||
		slices.Contains([]string{"migrations", "sessions", "cache", "cache_locks", "jobs", "job_batches", "failed_jobs", "password_reset_tokens"}, name) ||
		strings.HasPrefix(name, "sqlite_")
}

// scaffoldOf saves a scaffold of an existing table's columns.
func scaffoldOf(ctx context.Context, table string) (*Scaffold, error) {
	if ownTable(table) {
		return nil, admin.Refuse("Choose a table of the application.")
	}
	infos, err := schema.Columns(ctx, table)
	if err != nil {
		return nil, err
	}
	if len(infos) == 0 {
		return nil, admin.Refuse("There is no table " + table + ".")
	}
	indexes, err := schema.Indexes(ctx, table)
	if err != nil {
		return nil, err
	}
	keyOf := map[string]string{}
	for _, index := range indexes {
		if index.Primary || len(index.Columns) != 1 {
			continue
		}
		keyOf[index.Columns[0]] = cmp.Or(keyOf[index.Columns[0]], map[bool]string{true: "unique", false: "index"}[index.Unique])
		if index.Unique {
			keyOf[index.Columns[0]] = "unique"
		}
	}

	names := make([]string, 0, len(infos))
	for _, info := range infos {
		names = append(names, info.Name)
	}
	s := &Scaffold{
		Table:      table,
		Writes:     db.JSON[[]string]{V: []string{"model", "resource", "menu"}},
		Timestamps: slices.Contains(names, "created_at") && slices.Contains(names, "updated_at"),
	}

	return s, db.Transaction(ctx, func(ctx context.Context) error {
		if err := model.Create(ctx, s); err != nil {
			return err
		}
		position := int64(0)
		for _, info := range infos {
			if info.Name == "id" || s.Timestamps && (info.Name == "created_at" || info.Name == "updated_at") {
				continue
			}
			position++
			c := ScaffoldColumn{
				ScaffoldID: s.ID, Position: position, Name: info.Name,
				Type: typeOfColumn(info), Nullable: info.Nullable,
				Default: defaultOf(info.Default),
			}
			if key := keyOf[info.Name]; key != "" {
				c.Index = &key
			}
			if info.Comment != "" {
				c.Comment = &info.Comment
			}
			if err := model.Create(ctx, &c); err != nil {
				return err
			}
		}

		return nil
	})
}

// typeOfColumn chooses the scaffold's type for a column of the database.
func typeOfColumn(info db.ColumnInfo) string {
	t := strings.ToLower(info.Type)
	has := func(words ...string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(t, w) })
	}
	switch {
	case has("tinyint(1)", "bool"):
		return "boolean"
	case has("int") && strings.HasSuffix(info.Name, "_id"):
		return "foreignId"
	case has("bigint", "int8"):
		return "bigInteger"
	case has("tinyint"):
		return "tinyInteger"
	case has("smallint", "int2"):
		return "smallInteger"
	case has("mediumint"):
		return "mediumInteger"
	case has("int"):
		return "integer"
	case has("decimal", "numeric"):
		return "decimal"
	case has("double", "float8", "real"):
		return "double"
	case has("float"):
		return "float"
	case has("timestamp"):
		return "timestamp"
	case has("datetime"):
		return "dateTime"
	case has("date"):
		return "date"
	case has("time"):
		return "time"
	case has("year"):
		return "year"
	case has("mediumtext"):
		return "mediumText"
	case has("longtext"):
		return "longText"
	case has("text", "clob"):
		return "text"
	case has("json"):
		return "json"
	case has("uuid"):
		return "uuid"
	case has("blob", "bytea", "binary"):
		return "binary"
	case has("inet"):
		return "ipAddress"
	case has("macaddr"):
		return "macAddress"
	case has("varchar", "character varying", "nvarchar"):
		return "string"
	case has("char"):
		return "char"
	}

	return "string"
}

// defaultOf reads a column's default as the database reports it, such as
// 'draft'::character varying, or nil for one that isn't a plain value.
func defaultOf(value *string) *string {
	if value == nil {
		return nil
	}
	v := strings.TrimSpace(*value)
	v, _, _ = strings.Cut(v, "::")
	v = strings.Trim(v, "()")
	if strings.HasPrefix(v, "'") && strings.HasSuffix(v, "'") && len(v) >= 2 {
		v = strings.ReplaceAll(v[1:len(v)-1], "''", "'")

		return &v
	}
	if _, err := strconv.ParseFloat(v, 64); err == nil || v == "true" || v == "false" {
		return &v
	}

	return nil
}

// columnsOf loads a scaffold's columns in their order.
func columnsOf(ctx context.Context, id int64) ([]ScaffoldColumn, error) {
	return model.Query[ScaffoldColumn]().WhereEq("scaffold_id", id).OrderBy("position").OrderBy("id").Get(ctx)
}

// optionSources are the sources of a select's options: static ones, and the
// application's models.
func optionSources(dir gosource.Dir) []admin.Option {
	options := []admin.Option{admin.Choice("static", "Static")}
	structs, _, err := gosource.ReadStructs(dir.Path("models"))
	if err != nil {
		return options
	}
	var names []string
	for name := range structs {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		options = append(options, admin.Choice(name, "Model "+name))
	}

	return options
}

func typeOptions() []admin.Option {
	options := make([]admin.Option, 0, len(columnTypes))
	for _, t := range columnTypes {
		options = append(options, admin.Choice(t.name, t.name))
	}

	return options
}

func inputOptions() []admin.Option {
	options := make([]admin.Option, 0, len(inputs))
	for _, input := range inputs {
		options = append(options, admin.Choice(input.name, input.name))
	}

	return options
}
