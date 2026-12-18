package helpers

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"go/format"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/str"

	admin "github.com/super-admin-org/super-admin-go"
	"github.com/super-admin-org/super-admin-go/internal/gosource"
)

// columnType is a type of column that the scaffold knows: how the migration
// adds it, and the model's Go type for it.
type columnType struct {
	name string
	// goType is the field's type when the column isn't nullable.
	goType string
	// blueprint is the migration's call, with %q for the column's name.
	blueprint string
	unsigned  bool
}

var columnTypes = []columnType{
	{"string", "string", "String(%q)", false},
	{"char", "string", "Char(%q)", false},
	{"text", "string", "Text(%q)", false},
	{"mediumText", "string", "MediumText(%q)", false},
	{"longText", "string", "LongText(%q)", false},
	{"integer", "int64", "Integer(%q)", false},
	{"tinyInteger", "int64", "TinyInteger(%q)", false},
	{"smallInteger", "int64", "SmallInteger(%q)", false},
	{"mediumInteger", "int64", "MediumInteger(%q)", false},
	{"bigInteger", "int64", "BigInteger(%q)", false},
	{"unsignedInteger", "int64", "Integer(%q)", true},
	{"unsignedTinyInteger", "int64", "TinyInteger(%q)", true},
	{"unsignedSmallInteger", "int64", "SmallInteger(%q)", true},
	{"unsignedBigInteger", "int64", "BigInteger(%q)", true},
	{"foreignId", "int64", "ForeignID(%q)", false},
	{"float", "float64", "Float(%q)", false},
	{"double", "float64", "Double(%q)", false},
	{"decimal", "float64", "Decimal(%q, 8, 2)", false},
	{"boolean", "bool", "Boolean(%q)", false},
	{"date", "time.Time", "Date(%q)", false},
	{"dateTime", "time.Time", "DateTime(%q)", false},
	{"timestamp", "time.Time", "Timestamp(%q)", false},
	{"time", "string", "Time(%q)", false},
	{"year", "int64", "Year(%q)", false},
	{"json", "db.JSON[map[string]string]", "JSON(%q)", false},
	{"uuid", "string", "UUID(%q)", false},
	{"ipAddress", "string", "IPAddress(%q)", false},
	{"macAddress", "string", "MACAddress(%q)", false},
	{"binary", "[]byte", "Binary(%q)", false},
}

// input is an input of the form that the scaffold can write.
type input struct {
	name, method string
	// goTypes are the field types it takes.
	goTypes []string
}

var (
	textual = []string{"string"}
	choices = []string{"string", "int64"}
)

var inputs = []input{
	{"text", "Text", textual},
	{"textarea", "Textarea", textual},
	{"email", "Email", textual},
	{"url", "URL", textual},
	{"phone", "Phone", textual},
	{"color", "Color", textual},
	{"password", "Password", textual},
	{"number", "Number", []string{"int64"}},
	{"decimal", "Decimal", []string{"float64"}},
	{"switch", "Switch", []string{"bool"}},
	{"date", "Date", []string{"time.Time"}},
	{"datetime", "Datetime", []string{"time.Time"}},
	{"time", "Time", textual},
	{"select", "Select", choices},
	{"radio", "Radio", choices},
	{"file", "File", textual},
	{"image", "Image", textual},
	{"keyvalue", "KeyValue", []string{"db.JSON[map[string]string]"}},
	{"hidden", "Hidden", nil},
}

// modelName is the scaffold's model type.
func modelName(s Scaffold) string {
	if s.ModelName != nil && strings.TrimSpace(*s.ModelName) != "" {
		return strings.TrimSpace(*s.ModelName)
	}

	return goName(str.Singular(s.Table))
}

// resourcePath is the resource's path in the panel.
func resourcePath(s Scaffold) string {
	if s.Path != nil && strings.TrimSpace(*s.Path) != "" {
		return strings.TrimSpace(*s.Path)
	}

	return str.Kebab(str.Plural(modelName(s)))
}

// acronyms are the words of a column that a Go name writes in capitals.
var acronyms = []string{"id", "url", "uri", "ip", "uuid", "api", "html", "json", "http", "sql", "ui"}

// goName turns a column such as author_id into a Go name such as AuthorID.
func goName(column string) string {
	var name strings.Builder
	for word := range strings.SplitSeq(column, "_") {
		switch {
		case word == "":
		case slices.Contains(acronyms, word):
			name.WriteString(strings.ToUpper(word))
		default:
			name.WriteString(strings.ToUpper(word[:1]) + word[1:])
		}
	}

	return name.String()
}

func text(s *string) string {
	if s == nil {
		return ""
	}

	return strings.TrimSpace(*s)
}

// outputs are the files and the list entries that a scaffold writes.
type outputs struct {
	model, migration, resource    string
	migrationEntry, resourceEntry string
	slug, title                   string
	menu                          bool
}

// outputsOf works out where a scaffold writes. A migration of the table that
// exists keeps its name.
func outputsOf(dir gosource.Dir, s Scaffold, now time.Time) outputs {
	name := modelName(s)
	plural := str.Plural(name)
	o := outputs{slug: resourcePath(s), title: str.Headline(plural)}
	if slices.Contains(s.Writes.V, "model") {
		o.model = "models/" + str.Snake(name) + ".go"
	}
	if slices.Contains(s.Writes.V, "migration") {
		migration := "create_" + s.Table + "_table"
		stamp := now.Format("2006_01_02_150405")
		if found, _ := filepath.Glob(dir.Path("database/migrations/*_" + migration + ".go")); len(found) > 0 {
			stamp = strings.TrimSuffix(filepath.Base(found[0]), "_"+migration+".go")
		}
		o.migration = "database/migrations/" + stamp + "_" + migration + ".go"
		o.migrationEntry = fmt.Sprintf("{Name: %q, Run: %s},", stamp+"_"+migration, str.Camel(migration))
	}
	if slices.Contains(s.Writes.V, "resource") {
		o.resource = gosource.PanelDir + "/" + str.Snake(plural) + ".go"
		o.resourceEntry = plural + "(),"
		o.menu = slices.Contains(s.Writes.V, "menu")
	}

	return o
}

// file is a Go file that a scaffold writes.
type file struct{ rel, source string }

// scaffoldPlan is what saving a scaffold writes.
type scaffoldPlan struct {
	outputs
	files []file
}

// key tells plans that write to other places apart.
func (p scaffoldPlan) key() string { return fmt.Sprint(p.outputs) }

// field is a column of the scaffold as the model's field.
type field struct {
	column ScaffoldColumn
	t      columnType
	name   string
	goType string
	// input is the form's input, or "" for none.
	input string
	// relation and related are a belongs_to relationship for options of a
	// model, and label its field to show.
	relation, related, label string
	values, labels           []string
}

// plan checks a scaffold and writes its code, without saving it.
func plan(dir gosource.Dir, s Scaffold, now time.Time) (scaffoldPlan, error) {
	if !tableNamePattern.MatchString(s.Table) {
		return scaffoldPlan{}, fmt.Errorf("the table %q needs lowercase letters, digits and underscores", s.Table)
	}
	name := modelName(s)
	if !typeNamePattern.MatchString(name) {
		return scaffoldPlan{}, fmt.Errorf("the model %q isn't the name of an exported Go type", name)
	}
	module, err := dir.Module()
	if err != nil {
		return scaffoldPlan{}, err
	}
	p := scaffoldPlan{outputs: outputsOf(dir, s, now)}
	for _, out := range []struct{ rel, what string }{{p.model, "model"}, {p.migration, "migration"}, {p.resource, "resource"}} {
		if out.rel != "" && !ours(dir, out.rel) {
			return scaffoldPlan{}, fmt.Errorf("%s exists already, and the scaffold didn't write it: choose another name, or don't write the %s", out.rel, out.what)
		}
	}
	structs, _, _ := gosource.ReadStructs(dir.Path("models"))
	if _, ok := structs[name]; ok && p.model != "" && !written(dir, p.model) {
		return scaffoldPlan{}, fmt.Errorf("the models have a type %s already: choose another model name, or don't write the model", name)
	}
	if _, ok := structs[name]; !ok && p.model == "" && p.resource != "" {
		return scaffoldPlan{}, fmt.Errorf("the resource needs the model %s, which the models don't have: write the model too", name)
	}

	fields, err := fieldsOf(s, structs)
	if err != nil {
		return scaffoldPlan{}, err
	}
	add := func(rel, source string) error {
		data, err := format.Source([]byte(source))
		if err != nil {
			return fmt.Errorf("the scaffold made Go code that doesn't compile in %s: %w", rel, err)
		}
		p.files = append(p.files, file{rel, string(data)})

		return nil
	}
	if p.model != "" {
		if err := add(p.model, modelSource(dir.PackageName("models", "models"), name, s, fields)); err != nil {
			return scaffoldPlan{}, err
		}
	}
	if p.migration != "" {
		source, err := migrationSource(dir.PackageName("database/migrations", "migrations"), s, fields)
		if err != nil {
			return scaffoldPlan{}, err
		}
		if err := add(p.migration, source); err != nil {
			return scaffoldPlan{}, err
		}
	}
	if p.resource != "" {
		if err := add(p.resource, resourceSource(module, name, p.outputs, s, fields)); err != nil {
			return scaffoldPlan{}, err
		}
	}

	return p, nil
}

// fieldsOf checks the scaffold's columns and turns them into fields.
func fieldsOf(s Scaffold, structs map[string][]gosource.Field) ([]field, error) {
	taken := map[string]string{"id": "ID"}
	if s.Timestamps {
		taken["created_at"], taken["updated_at"] = "CreatedAt", "UpdatedAt"
	}
	names := map[string]bool{"ID": true, "CreatedAt": true, "UpdatedAt": true}
	var fields []field
	for _, c := range s.Columns {
		c.Name = strings.TrimSpace(c.Name)
		if !columnNamePattern.MatchString(c.Name) {
			return nil, fmt.Errorf("the column %q needs lowercase letters, digits and underscores", c.Name)
		}
		if _, ok := taken[c.Name]; ok {
			return nil, fmt.Errorf("the table has the column %s already", c.Name)
		}
		i := slices.IndexFunc(columnTypes, func(t columnType) bool { return t.name == c.Type })
		if i < 0 {
			return nil, fmt.Errorf("the column %s has the type %q, which the scaffold doesn't know", c.Name, c.Type)
		}
		f := field{column: c, t: columnTypes[i], name: goName(c.Name)}
		if names[f.name] {
			return nil, fmt.Errorf("the column %s is the model's field %s, which another column is already", c.Name, f.name)
		}
		taken[c.Name], names[f.name] = f.name, true
		f.goType = f.t.goType
		if c.Nullable && !strings.HasPrefix(f.goType, "db.JSON") && f.goType != "[]byte" {
			f.goType = "*" + f.goType
		}
		if err := checkDefault(f); err != nil {
			return nil, err
		}

		source := text(c.Options)
		f.input = text(c.Input)
		switch source {
		case "":
			if f.input == "select" || f.input == "radio" {
				return nil, fmt.Errorf("the column %s has a %s, which needs options: static ones, or a model's", c.Name, f.input)
			}
		case "static":
			for value := range strings.SplitSeq(text(c.Values), ",") {
				if value = strings.TrimSpace(value); value != "" {
					f.values = append(f.values, value)
				}
			}
			for label := range strings.SplitSeq(text(c.Labels), ",") {
				if label = strings.TrimSpace(label); label != "" {
					f.labels = append(f.labels, label)
				}
			}
			if len(f.values) == 0 {
				return nil, fmt.Errorf("the column %s has static options: give their values, separated by commas", c.Name)
			}
			if len(f.labels) > 0 && len(f.labels) != len(f.values) {
				return nil, fmt.Errorf("the column %s has %d values and %d labels: give a label for every value, or none", c.Name, len(f.values), len(f.labels))
			}
			for _, value := range f.values {
				if _, err := strconv.ParseInt(value, 10, 64); f.t.goType == "int64" && err != nil {
					return nil, fmt.Errorf("the column %s holds whole numbers, and its option %q isn't one", c.Name, value)
				}
			}
			if f.t.goType != "string" && f.t.goType != "int64" {
				return nil, fmt.Errorf("the column %s has options, which need a text or a whole number column", c.Name)
			}
			f.input = cmp.Or(f.input, "select")
		default:
			related, ok := structs[source]
			if !ok {
				return nil, fmt.Errorf("the column %s takes its options from the model %s, which the models don't have", c.Name, source)
			}
			if f.t.goType != "int64" || !strings.HasSuffix(c.Name, "_id") {
				return nil, fmt.Errorf("the column %s takes its options from a model, so its name ends in _id and it holds whole numbers, such as a foreignId", c.Name)
			}
			label := goName(cmp.Or(text(c.Labels), "name"))
			if !slices.ContainsFunc(related, func(rf gosource.Field) bool { return rf.Name == label }) {
				return nil, fmt.Errorf("the column %s shows the field %s of %s, which it doesn't have: name it in Labels", c.Name, label, source)
			}
			f.relation, f.related, f.label = goName(strings.TrimSuffix(c.Name, "_id")), source, label
			if names[f.relation] {
				return nil, fmt.Errorf("the column %s makes the relationship %s, which is a field already", c.Name, f.relation)
			}
			names[f.relation] = true
			f.input = ""
		}
		if f.relation == "" {
			f.input = cmp.Or(f.input, autoInput(f))
		}
		if f.input != "" {
			in := slices.IndexFunc(inputs, func(in input) bool { return in.name == f.input })
			if in < 0 {
				return nil, fmt.Errorf("the column %s has the input %q, which the scaffold doesn't know", c.Name, f.input)
			}
			if inputs[in].goTypes != nil && !slices.Contains(inputs[in].goTypes, f.t.goType) {
				return nil, fmt.Errorf("the column %s of the type %s can't have the input %s", c.Name, c.Type, f.input)
			}
		}
		fields = append(fields, f)
	}

	return fields, nil
}

// autoInput chooses an input for a field by its type and name.
func autoInput(f field) string {
	name := f.column.Name
	switch f.t.goType {
	case "bool":
		return "switch"
	case "int64":
		return "number"
	case "float64":
		return "decimal"
	case "time.Time":
		if f.t.name == "date" {
			return "date"
		}

		return "datetime"
	case "db.JSON[map[string]string]":
		return "keyvalue"
	case "[]byte":
		return ""
	}
	switch {
	case f.t.name == "time":
		return "time"
	case strings.HasSuffix(f.t.name, "ext"):
		return "textarea"
	case strings.Contains(name, "email"):
		return "email"
	case strings.Contains(name, "password"):
		return "password"
	case slices.Contains([]string{"url", "website", "link", "homepage"}, name) || strings.HasSuffix(name, "_url"):
		return "url"
	case strings.Contains(name, "phone"):
		return "phone"
	case strings.Contains(name, "color") || strings.Contains(name, "colour"):
		return "color"
	}

	return "text"
}

// checkDefault refuses a default that the column can't hold.
func checkDefault(f field) error {
	value := text(f.column.Default)
	if value == "" {
		return nil
	}
	var err error
	switch f.t.goType {
	case "bool":
		_, err = strconv.ParseBool(value)
	case "int64":
		_, err = strconv.ParseInt(value, 10, 64)
	case "float64":
		_, err = strconv.ParseFloat(value, 64)
	case "db.JSON[map[string]string]", "[]byte":
		err = errors.New("no default")
	}
	if err != nil {
		return fmt.Errorf("the column %s of the type %s can't have the default %q", f.column.Name, f.t.name, value)
	}

	return nil
}

// literal is a column's default in Go.
func literal(f field) string {
	value := text(f.column.Default)
	switch f.t.goType {
	case "bool":
		b, _ := strconv.ParseBool(value)
		return strconv.FormatBool(b)
	case "int64", "float64":
		return value
	}

	return strconv.Quote(value)
}

// tag is a field's struct tag: its column in JSON, and in db when the
// field's name doesn't give it.
func tag(name, column string, extra ...string) string {
	parts := []string{fmt.Sprintf("json:%q", column)}
	if db.ColumnName(name) != column {
		parts = append(parts, fmt.Sprintf("db:%q", column))
	}

	return "`" + strings.Join(append(parts, extra...), " ") + "`"
}

func modelSource(pkg, name string, s Scaffold, fields []field) string {
	var imports []string
	var lines []string
	lines = append(lines, "ID int64 "+tag("ID", "id"))
	for _, f := range fields {
		line := f.name + " " + f.goType + " " + tag(f.name, f.column.Name)
		if comment := text(f.column.Comment); comment != "" {
			line += " // " + strings.ReplaceAll(comment, "\n", " ")
		}
		lines = append(lines, line)
	}
	if s.Timestamps {
		lines = append(lines, "CreatedAt time.Time "+tag("CreatedAt", "created_at"), "UpdatedAt time.Time "+tag("UpdatedAt", "updated_at"))
	}
	var relations []string
	for _, f := range fields {
		if f.relation != "" {
			relations = append(relations, fmt.Sprintf("%s *%s `json:\"%s,omitzero\" model:\"belongs_to\"`", f.relation, f.related, str.Snake(f.relation)))
		}
	}
	if len(relations) > 0 {
		lines = append(lines, "")
		lines = append(lines, relations...)
	}
	source := strings.Join(lines, "\n")
	if strings.Contains(source, "time.Time") {
		imports = append(imports, `"time"`)
	}
	if strings.Contains(source, "db.JSON") {
		imports = append(imports, `"go.laravel.com/db"`)
	}
	tableName := ""
	if db.TableName(name) != s.Table {
		tableName = fmt.Sprintf("\n// TableName names the model's table.\nfunc (%s) TableName() string { return %q }\n", name, s.Table)
	}

	return fmt.Sprintf(`package %s

import (
	%s
)

// %s is a row of the table %s. Super Admin's scaffold wrote it.
type %[3]s struct {
	%[5]s
}
%[6]s`, pkg, strings.Join(imports, "\n"), name, s.Table, source, tableName)
}

func migrationSource(pkg string, s Scaffold, fields []field) (string, error) {
	lines := []string{"table.ID()"}
	for _, f := range fields {
		line := "table." + fmt.Sprintf(f.t.blueprint, f.column.Name)
		if f.t.unsigned {
			line += ".Unsigned()"
		}
		if f.column.Nullable {
			line += ".Nullable()"
		}
		if text(f.column.Default) != "" {
			line += ".Default(" + literal(f) + ")"
		}
		switch text(f.column.Index) {
		case "unique":
			line += ".Unique()"
		case "index":
			line += ".Index()"
		}
		if comment := text(f.column.Comment); comment != "" {
			line += fmt.Sprintf(".Comment(%q)", comment)
		}
		lines = append(lines, line)
	}
	if s.Timestamps {
		lines = append(lines, "table.Timestamps()")
	}
	function := str.Camel("create_" + s.Table + "_table")

	return fmt.Sprintf(`package %s

import (
	"context"

	"go.laravel.com/schema"
)

// %s creates the table %s. Super Admin's scaffold wrote it.
func %[2]s(ctx context.Context) error {
	return schema.Create(ctx, %[3]q, func(table *schema.Blueprint) {
		%s
	})
}
`, pkg, function, s.Table, strings.Join(lines, "\n")), nil
}

func resourceSource(module, name string, o outputs, s Scaffold, fields []field) string {
	model := "models." + name
	grid := []string{`g.Column("ID").Sortable()`}
	show := []string{`s.Field("ID")`}
	var form []string
	searchable := false
	for _, f := range fields {
		if f.relation != "" {
			path := f.relation + "." + f.label
			grid = append(grid, fmt.Sprintf("g.Column(%q, %q)", path, str.Headline(f.relation)))
			show = append(show, fmt.Sprintf("s.Field(%q, %q)", path, str.Headline(f.relation)))
			form = append(form, fmt.Sprintf("f.BelongsTo(%q, %q)", f.relation, f.label))

			continue
		}
		if f.input == "" {
			form = append(form, fmt.Sprintf("// %s (%s) needs an input of your choice.", f.name, f.goType))
			if f.goType != "[]byte" {
				show = append(show, fmt.Sprintf("s.Field(%q)", f.name))
			}

			continue
		}
		hidden := slices.Contains([]string{"password", "hidden"}, f.input)
		if !hidden && !slices.Contains([]string{"textarea", "keyvalue", "file", "image"}, f.input) {
			column := fmt.Sprintf("g.Column(%q)", f.name)
			switch {
			case f.t.goType == "string" && !searchable && f.input != "color":
				column += ".Sortable().Searchable()"
				searchable = true
			case f.t.goType != "bool":
				column += ".Sortable()"
			}
			grid = append(grid, column)
		}
		if !hidden {
			show = append(show, fmt.Sprintf("s.Field(%q)", f.name))
		}

		method := inputs[slices.IndexFunc(inputs, func(in input) bool { return in.name == f.input })].method
		line := fmt.Sprintf("f.%s(%q)", method, f.name)
		if len(f.values) > 0 {
			var options []string
			for i, value := range f.values {
				label := value
				if i < len(f.labels) {
					label = f.labels[i]
				}
				v := strconv.Quote(value)
				if f.t.goType == "int64" {
					v = "int64(" + value + ")"
				}
				options = append(options, fmt.Sprintf("admin.Choice(%s, %q)", v, label))
			}
			line += ".Options(" + strings.Join(options, ", ") + ")"
		}
		if text(f.column.Default) != "" && f.input != "password" && f.input != "file" && f.input != "image" {
			line += ".Default(" + literal(f) + ")"
		}
		if comment := text(f.column.Comment); comment != "" {
			line += fmt.Sprintf(".Help(%q)", comment)
		}
		form = append(form, line)
	}
	if s.Timestamps {
		grid = append(grid, `g.Column("CreatedAt", "Created").Sortable()`)
		show = append(show, `s.Field("CreatedAt", "Created")`, `s.Field("UpdatedAt", "Updated")`)
	}
	function := str.Plural(name)

	return fmt.Sprintf(`package panel

import (
	admin "github.com/super-admin-org/super-admin-go"

	%q
)

// %s is the panel's resource for %s.
// Super Admin's scaffold wrote it: change its list, detail page and form here:
// https://super-admin.org/go/resources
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
`, module+"/models", function, model, o.slug, o.title,
		strings.Join(grid, "\n"), strings.Join(show, "\n"), strings.Join(form, "\n"))
}

// migrationsFile is a new database/migrations/migrations.go, with %s for its
// first entry.
const migrationsFile = `package migrations

import "go.laravel.com/db"

// All are the application's migrations, in the order they run.
var All = []db.Migration{
	%s
}
`

// write writes the plan's files, adds them to their lists, and adds the
// resource's menu item. A file that is there already is copied to
// storage/scaffold_backups first.
func (p scaffoldPlan) write(ctx context.Context, dir gosource.Dir, now time.Time) error {
	var lists []gosource.List
	if p.migrationEntry != "" {
		l, err := dir.AddTo("database/migrations/migrations.go", "All", p.migrationEntry, migrationsFile)
		if err != nil {
			return err
		}
		lists = append(lists, l)
	}
	if p.resourceEntry != "" {
		l, err := dir.AddTo(gosource.PanelDir+"/panel.go", "Resources", p.resourceEntry, gosource.PanelFile)
		if err != nil {
			return err
		}
		lists = append(lists, l)
	}

	for _, f := range p.files {
		if err := backUp(dir, f.rel, now); err != nil {
			return err
		}
		if err := dir.Write(f.rel, f.source); err != nil {
			return err
		}
	}
	for _, l := range lists {
		if !l.Created {
			if err := backUp(dir, l.Rel, now); err != nil {
				return err
			}
		}
		if err := dir.Save(l); err != nil {
			return err
		}
	}
	if !p.menu {
		return nil
	}

	items, err := model.Query[admin.Menu]().Get(ctx)
	if err != nil {
		return err
	}
	order := int64(1)
	for _, item := range items {
		if item.URI != nil && strings.Trim(*item.URI, "/") == p.slug {
			return nil
		}
		if item.ParentID == 0 {
			order = max(order, item.Order+1)
		}
	}
	slug := p.slug

	return model.Create(ctx, &admin.Menu{Title: p.title, Icon: "icon-file", URI: &slug, Order: order})
}

// removeFiles removes what a scaffold wrote: its files, their list entries,
// and its menu item. The files are copied to storage/scaffold_backups first.
func removeFiles(ctx context.Context, dir gosource.Dir, s Scaffold, now time.Time) ([]string, error) {
	o := outputsOf(dir, s, now)
	var removed []string
	for _, rel := range []string{o.model, o.migration, o.resource} {
		if rel == "" {
			continue
		}
		if !written(dir, rel) || !ours(dir, rel) {
			continue
		}
		if err := backUp(dir, rel, now); err != nil {
			return removed, err
		}
		if err := os.Remove(dir.Path(rel)); err != nil {
			return removed, err
		}
		removed = append(removed, rel)
	}
	for _, list := range []struct{ rel, name, entry string }{
		{"database/migrations/migrations.go", "All", o.migrationEntry},
		{gosource.PanelDir + "/panel.go", "Resources", o.resourceEntry},
	} {
		if list.entry == "" {
			continue
		}
		l, found, err := dir.RemoveFrom(list.rel, list.name, list.entry)
		if err != nil {
			return removed, err
		}
		if !found {
			continue
		}
		if err := backUp(dir, list.rel, now); err != nil {
			return removed, err
		}
		if err := dir.Save(l); err != nil {
			return removed, err
		}
	}
	if o.menu {
		items, err := model.Query[admin.Menu]().WhereEq("uri", o.slug).Get(ctx)
		if err != nil {
			return removed, err
		}
		for i := range items {
			if err := model.Delete(ctx, &items[i]); err != nil {
				return removed, err
			}
		}
	}

	return removed, nil
}

// mark is in the comment of every file that the scaffold writes.
const mark = "Super Admin's scaffold wrote it"

// written is whether there is a file at rel.
func written(dir gosource.Dir, rel string) bool {
	_, err := os.Stat(dir.Path(rel))

	return err == nil
}

// ours is whether the scaffold may write the file at rel: there is none, or
// the scaffold wrote it.
func ours(dir gosource.Dir, rel string) bool {
	data, err := os.ReadFile(dir.Path(rel))

	return errors.Is(err, fs.ErrNotExist) || err == nil && strings.Contains(strings.Join(strings.Fields(string(data)), " "), mark)
}

// backUp copies the file at rel, if there is one, to
// storage/scaffold_backups/<time>/<rel>.bak, where the build doesn't see it.
func backUp(dir gosource.Dir, rel string, now time.Time) error {
	data, err := os.ReadFile(dir.Path(rel))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	to := dir.Path("storage/scaffold_backups/" + now.Format("2006_01_02_150405") + "/" + rel + ".bak")
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}

	return os.WriteFile(to, data, 0o644)
}
