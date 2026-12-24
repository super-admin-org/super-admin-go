package admin

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"reflect"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
)

// Form describes a resource's create and edit pages. Configure it with
// ResourceOf.Form:
//
//	admin.NewResource[models.Post]("posts", "Posts").Form(func(f *admin.Form[models.Post]) {
//		f.Text("Title").Rules(rule.Max(120))
//		f.Select("Status").Options(admin.Choice("draft", "Draft"), admin.Choice("live", "Live"))
//		f.BelongsTo("User", "Name", "Author")
//		f.Image("Cover")
//	})
//
// The methods name Go fields of the model, and the optional title is the
// input's label. A request can only write the fields that the form shows. A
// field is required unless it is a pointer, a boolean, or a list.
//
// A mistake, such as a field the model doesn't have, stops the application at
// startup with a message.
type Form[T any] struct {
	// grid finds fields, and reads the values of Display fields.
	grid   *Grid[T]
	fields []*FormField[T]
	// disk is where files go unless a field names another disk.
	disk string
	// saving and saved are the resource's hooks.
	saving, saved []func(ctx context.Context, item *T, creating bool) error
}

// FormField is one field of a Form. Its methods return the field, so calls can
// be chained.
type FormField[T any] struct {
	form *Form[T]
	// name is the input's name: the column, or the relationship.
	name  string
	label string
	// titled is whether the application chose the label.
	titled bool
	input  string
	// field is the column the input writes. It is nil for BelongsToMany,
	// which has links, and for Display, which has shown.
	field *field
	links *links
	shown *Column[T]
	// source names the related field that a relationship's input shows, such
	// as "User.Name".
	source string

	help        string
	placeholder string
	initial     any
	// required is nil until Required or Optional is called.
	required *bool
	rules    []validation.Rule
	rulesFor []func(item T) []validation.Rule
	confirm  bool

	// choices are the options given with Options, which are checked at startup.
	choices []Option
	options func(ctx context.Context) ([]Option, error)
	// itemOptions loads the options for the row, in place of options: the
	// rows that a TreeParent can choose. treeParent marks that field.
	itemOptions func(ctx context.Context, item *T) ([]Option, error)
	treeParent  bool
	// related is whether the options are rows of another table.
	related bool

	disk      string
	directory string

	// style is "buttons" or "cards" for radio buttons and boxes, and "" for
	// the plain ones.
	style string
	// prepend and append are shown before and after the input.
	prepend, append string
	// low, high, and stepSize limit a number. They are nil when not set.
	low, high, stepSize *float64
	// end is the second field of a range, such as DateRange.
	end *FormField[T]
	// span is the title of a range's row.
	span string
	// grouped is whether another item shows the field: the end of a range,
	// or a member of a Fieldset.
	grouped bool
	// layout is whether the item writes nothing: a Divider, HTML, or a
	// Fieldset.
	layout bool
	// html is the content of an HTML item.
	html template.HTML
	// members are the items of a Fieldset, and collapsed whether it starts
	// closed.
	members   []*FormField[T]
	collapsed bool
	// readonly and disabled fields show their value, and a request can't
	// change it. A readonly field writes its Default on the create page.
	readonly, disabled bool
	// unique is whether Unique checks the field against the table.
	unique bool
	// trigger and whenText are the field and the value that show a When
	// item, and conditions those that every field inside it needs to count.
	trigger    *FormField[T]
	whenText   string
	conditions []condition[T]
	// nest is the form of a HasMany, Rows, or Embeds.
	nest nestedPart
}

// links is a many-to-many relationship that a field writes.
type links struct {
	path relationPath
	key  field
}

func newForm[T any](fields []field, disk string) *Form[T] {
	return &Form[T]{grid: newGrid[T](fields), disk: disk}
}

// Text adds a one-line text input. The text may have 255 characters unless the
// field has its own Rules.
func (f *Form[T]) Text(name string, title ...string) *FormField[T] {
	return f.add("text", name, title, textKind, uuidKind)
}

// Textarea adds a text input with several lines.
func (f *Form[T]) Textarea(name string, title ...string) *FormField[T] {
	return f.add("textarea", name, title, textKind)
}

// Email adds an input for one email address.
func (f *Form[T]) Email(name string, title ...string) *FormField[T] {
	return f.add("email", name, title, textKind)
}

// Password adds a password input. The panel stores the password hashed and
// never shows it. On the edit page, an empty input keeps the old password.
func (f *Form[T]) Password(name string, title ...string) *FormField[T] {
	return f.add("password", name, title, textKind)
}

// Number adds a number input. It accepts decimals when the field does.
func (f *Form[T]) Number(name string, title ...string) *FormField[T] {
	return f.add("number", name, title, numberKind)
}

// Decimal adds a number input for a float or numeric.Decimal field.
func (f *Form[T]) Decimal(name string, title ...string) *FormField[T] {
	ff := f.add("number", name, title, numberKind)
	if ff.field != nil && ff.field.whole() {
		f.fail(fmt.Errorf("Decimal needs a float or numeric.Decimal field, and %q holds whole numbers", name))
	}

	return ff
}

// Select adds a list to choose one value from. It needs Options or
// OptionsFrom.
func (f *Form[T]) Select(name string, title ...string) *FormField[T] {
	return f.add("select", name, title, textKind, numberKind, boolKind, uuidKind)
}

// Radio adds one radio button for each option. It needs Options or
// OptionsFrom.
func (f *Form[T]) Radio(name string, title ...string) *FormField[T] {
	return f.add("radio", name, title, textKind, numberKind, boolKind, uuidKind)
}

// MultipleSelect adds a list to choose several values from, for a db.JSON
// field of a slice. It needs Options or OptionsFrom.
func (f *Form[T]) MultipleSelect(name string, title ...string) *FormField[T] {
	return f.add("multiselect", name, title, listKind)
}

// Checkbox adds one box for a boolean field. For a db.JSON field of a slice it
// adds a box for each option, and needs Options or OptionsFrom.
func (f *Form[T]) Checkbox(name string, title ...string) *FormField[T] {
	ff := f.add("checkbox", name, title, boolKind, listKind)
	if ff.field != nil && ff.field.Kind == listKind {
		ff.input = "checkboxes"
	}

	return ff
}

// Switch adds an on/off switch for a boolean field.
func (f *Form[T]) Switch(name string, title ...string) *FormField[T] {
	return f.add("switch", name, title, boolKind)
}

// Date adds an input for a day. A time.Time field holds the start of the day
// in UTC.
func (f *Form[T]) Date(name string, title ...string) *FormField[T] {
	return f.add("date", name, title, dateKind, timeKind)
}

// Datetime adds an input for a day and a time, in UTC.
func (f *Form[T]) Datetime(name string, title ...string) *FormField[T] {
	return f.add("datetime", name, title, timeKind)
}

// Hidden adds an input that the page doesn't show. The admin can still change
// its value with the browser's tools, so don't put a decision of the
// application in it.
func (f *Form[T]) Hidden(name string) *FormField[T] {
	return f.add("hidden", name, nil, textKind, numberKind, boolKind, timeKind, dateKind, uuidKind)
}

// Display shows a value on the edit page without an input. name works as in
// Grid.Column, so "User.Name" shows a relationship. Use Show to show anything
// else.
func (f *Form[T]) Display(name string, title ...string) *FormField[T] {
	c := newColumn(f.grid, name)
	ff := &FormField[T]{form: f, name: name, label: c.title, input: "display", shown: c}
	if len(title) > 0 {
		ff.label = title[0]
	}
	f.fields = append(f.fields, ff)

	return ff
}

// File adds a file upload. The field holds the file's path on a disk. The
// panel deletes a file when another one replaces it or its row is deleted.
func (f *Form[T]) File(name string, title ...string) *FormField[T] {
	ff := f.add("file", name, title, textKind)
	ff.directory = "files"

	return ff
}

// Image adds an upload for a JPEG, PNG, GIF, BMP, or WebP image, and shows the
// stored image. It works as File does.
func (f *Form[T]) Image(name string, title ...string) *FormField[T] {
	ff := f.add("image", name, title, textKind)
	ff.directory = "images"

	return ff
}

// BelongsTo adds a list of the rows of a belongs_to relationship, which writes
// the relationship's foreign key. label is the field of the related model that
// names a row:
//
//	f.BelongsTo("User", "Name", "Author")
//
// The list holds every related row. Use OptionsFrom to offer fewer.
func (f *Form[T]) BelongsTo(relation, label string, title ...string) *FormField[T] {
	ff := &FormField[T]{form: f, name: relation, label: headline(relation), input: "select", related: true, source: relation + "." + label}
	f.titled(ff, title)

	path, tag, err := f.relation(relation, "belongs_to")
	if err != nil {
		f.fail(err)
		return ff
	}
	foreignKey := tag["foreign_key"]
	if foreignKey == "" {
		foreignKey = db.ColumnName(relation) + "_id"
	}
	i := slices.IndexFunc(f.grid.fields, func(f field) bool { return f.Column == foreignKey })
	if i < 0 {
		f.fail(fmt.Errorf("BelongsTo(%q) writes the column %q, and the model has no such field", relation, foreignKey))
		return ff
	}
	ff.field, ff.name = &f.grid.fields[i], foreignKey
	ownerKey := tag["owner_key"]
	if ownerKey == "" {
		ownerKey = "id"
	}
	_, ff.options, err = relatedRows(path.last, ownerKey, label)
	f.fail(err)
	if tag["scope"] != "" {
		// Reading the choices without the scope would offer rows it leaves out.
		ff.options = nil
	}
	f.fields = append(f.fields, ff)

	return ff
}

// BelongsToMany adds a box for each row of a belongs_to_many relationship, and
// links the checked ones. label is the field of the related model that names a
// row:
//
//	f.BelongsToMany("Tags", "Name")
func (f *Form[T]) BelongsToMany(relation, label string, title ...string) *FormField[T] {
	ff := &FormField[T]{form: f, name: db.ColumnName(relation), label: headline(relation), input: "checkboxes", related: true, source: relation + "." + label}
	f.titled(ff, title)

	path, tag, err := f.relation(relation, "belongs_to_many", "morph_to_many", "morphed_by_many")
	if err != nil {
		f.fail(err)
		return ff
	}
	ff.links = &links{path: path}
	ff.links.key, ff.options, err = relatedRows(path.last, "id", label)
	f.fail(err)
	if tag["scope"] != "" {
		ff.options = nil
	}
	f.fields = append(f.fields, ff)

	return ff
}

// relation finds a relationship of the model, with one of the given kinds, and
// the options of its tag.
func (f *Form[T]) relation(name string, kinds ...string) (relationPath, map[string]string, error) {
	path, err := followRelations(reflect.TypeFor[T](), name)
	if err != nil {
		return path, nil, err
	}
	sf, ok := reflect.TypeFor[T]().FieldByName(name)
	if !ok {
		return path, nil, fmt.Errorf("a form can't write %q, the relationship of another model", name)
	}
	kind, rest, _ := strings.Cut(sf.Tag.Get("model"), ",")
	if !slices.Contains(kinds, kind) {
		return path, nil, fmt.Errorf("the relationship %q is a %s, and this field needs a %s", name, kind, strings.Join(kinds, " or "))
	}
	options := map[string]string{}
	for option := range strings.SplitSeq(rest, ",") {
		key, value, _ := strings.Cut(option, "=")
		options[key] = value
	}

	return path, options, nil
}

// relatedRows returns the key field of model type t, and the function that
// reads its rows as options, ordered by their label.
func relatedRows(t reflect.Type, keyColumn, label string) (field, func(ctx context.Context) ([]Option, error), error) {
	fields, err := modelFields(t)
	if err != nil {
		return field{}, nil, err
	}
	k := slices.IndexFunc(fields, func(f field) bool { return f.Column == keyColumn })
	l := slices.IndexFunc(fields, func(f field) bool { return f.Name == label })
	if k < 0 {
		return field{}, nil, fmt.Errorf("%s has no key %q of a type the panel can use", t, keyColumn)
	}
	if l < 0 || fields[l].many() {
		return field{}, nil, fmt.Errorf("%s has no field %q that can name a row", t, label)
	}
	key, name := fields[k], fields[l]

	columns := []reflect.StructField{{Name: "Key", Type: key.Type, Tag: reflect.StructTag(fmt.Sprintf(`db:%q`, key.Column))}}
	if key.Column != name.Column {
		columns = append(columns, reflect.StructField{Name: "Label", Type: name.Type, Tag: reflect.StructTag(fmt.Sprintf(`db:%q`, name.Column))})
	}
	rows := reflect.SliceOf(reflect.StructOf(columns))

	return key, func(ctx context.Context) ([]Option, error) {
		found := reflect.New(rows)
		names := []string{key.Column}
		if key.Column != name.Column {
			names = append(names, name.Column)
		}
		query := db.Table(tableNameOf(t)).Select(names...)
		if column, owners, limited := ownersOf(ctx, t); limited {
			query = query.WhereIn(column, owners)
		}
		if err := query.OrderBy(name.Column).OrderBy(key.Column).GetInto(ctx, found.Interface()); err != nil {
			return nil, err
		}

		options := make([]Option, found.Elem().Len())
		for i := range options {
			row := found.Elem().Index(i)
			options[i].Value = valueText(row.Field(0))
			options[i].Label = display(row.Field(row.NumField() - 1))
			if options[i].Label == "" {
				options[i].Label = fmt.Sprintf("#%s", options[i].Value)
			}
		}

		return options, nil
	}, nil
}

func (f *Form[T]) titled(ff *FormField[T], title []string) {
	if len(title) > 0 {
		ff.label, ff.titled = title[0], true
	}
}

// add adds an input for a field that holds one of the given kinds.
func (f *Form[T]) add(input, name string, title []string, kinds ...fieldKind) *FormField[T] {
	ff := &FormField[T]{form: f, name: name, input: input}
	// A mistake is recorded, and the field isn't added.
	found, ok := f.grid.field(name)
	if !ok {
		return ff
	}
	if !slices.Contains(kinds, found.Kind) {
		f.fail(fmt.Errorf("the field %q is a %s, which the input %s can't edit", name, found.Type, input))
		return ff
	}
	if name == "ID" {
		f.fail(errors.New("a form can't write the ID. Use Display to show it"))
		return ff
	}
	ff.field, ff.name, ff.label = &found, found.Column, found.Label
	f.titled(ff, title)
	f.fields = append(f.fields, ff)

	return ff
}

// auto adds the input that suits a field.
func (f *Form[T]) auto(found field) {
	if found.Input == "" {
		f.fail(fmt.Errorf("the field %q needs choices. Use Form with Checkbox or MultipleSelect", found.Name))
		return
	}
	f.add(found.Input, found.Name, nil, found.Kind)
}

func (f *Form[T]) fail(err error) { f.grid.fail(err) }

// check returns every mistake made while the form was configured.
func (f *Form[T]) check() (err error) {
	if err := f.checkFields(); err != nil {
		return err
	}

	// The framework panics when it can't use a relationship.
	defer func() {
		if problem := recover(); problem != nil {
			err = fmt.Errorf("%v", problem)
		}
	}()
	model.Query[T]().With(f.relations()...)

	return nil
}

// checkFields checks the fields, for a form that saves no model too.
func (f *Form[T]) checkFields() error {
	seen := map[string]bool{}
	for _, ff := range f.fields {
		if ff.trigger != nil && ff.trigger.locked() {
			f.fail(fmt.Errorf("the field %q is Readonly or disabled, so its When can't change", ff.trigger.name))
		}
		if ff.layout {
			continue
		}
		f.fail(ff.check())
		if seen[ff.name] {
			f.fail(fmt.Errorf("two fields write %q", ff.name))
		}
		seen[ff.name] = true
	}
	if len(f.fields) == 0 {
		f.fail(errors.New("the form has no fields"))
	}

	return errors.Join(f.grid.errs...)
}

// relations returns the relationships that the edit page shows.
func (f *Form[T]) relations() []string {
	relations := slices.Clone(f.grid.relation)
	for _, ff := range f.fields {
		if ff.links != nil && !slices.Contains(relations, ff.links.path.relation) {
			relations = append(relations, ff.links.path.relation)
		}
		if ff.nest != nil && ff.nest.relation() != "" && !slices.Contains(relations, ff.nest.relation()) {
			relations = append(relations, ff.nest.relation())
		}
	}

	return relations
}

func (ff *FormField[T]) choosing() bool {
	return slices.Contains([]string{"select", "radio", "multiselect", "checkboxes", "listbox"}, ff.input)
}

// uploads reports whether the field stores uploaded files.
func (ff *FormField[T]) uploads() bool {
	return ff.input == "file" || ff.input == "image" || ff.multiple()
}

// multiple reports whether the field stores a list of uploaded files.
func (ff *FormField[T]) multiple() bool { return ff.input == "files" || ff.input == "images" }

// typed reports whether the field holds free input for each item of a list or
// a map.
func (ff *FormField[T]) typed() bool {
	return ff.input == "tags" || ff.input == "list" || ff.input == "keyvalue"
}

// check returns the field's mistake, if it has one.
func (ff *FormField[T]) check() error {
	if ff.shown != nil {
		return ff.shown.check()
	}
	if ff.nest != nil {
		if ff.initial != nil || ff.required != nil || len(ff.rules)+len(ff.rulesFor) > 0 {
			return fmt.Errorf("the item %q takes no Default, Required, Optional, or Rules. Give them to the fields of its form", ff.name)
		}

		return ff.nest.check()
	}
	if ff.choosing() && ff.options == nil && !ff.treeParent {
		return fmt.Errorf("the field %q needs Options or OptionsFrom", ff.name)
	}
	if ff.low != nil && ff.high != nil && *ff.low > *ff.high {
		return fmt.Errorf("the field %q has a Range whose minimum is above its maximum", ff.name)
	}
	if ff.required != nil && !*ff.required && ff.field != nil && !ff.field.Nullable &&
		ff.field.Kind != textKind && ff.field.Kind != boolKind && !ff.field.many() {
		return fmt.Errorf("the field %q can't be Optional, because it has no empty value. Make it a pointer, such as *%s", ff.name, ff.field.Type)
	}
	for _, option := range ff.choices {
		if err := ff.checkChoice(option); err != nil {
			return err
		}
	}

	return nil
}

func (ff *FormField[T]) checkChoice(option Option) error {
	text := valueText(reflect.ValueOf(option.Value))
	if text == "" {
		return fmt.Errorf("a choice of %q is empty. Call Optional, or use a pointer field, to let the admin choose nothing", ff.name)
	}
	t := ff.choiceType()
	if _, err := textValue(t, text); err != nil {
		return fmt.Errorf("the choice %q of %q isn't a %s", text, ff.name, t)
	}

	return nil
}

// choiceType is the type of the value behind one choice.
func (ff *FormField[T]) choiceType() reflect.Type {
	if ff.links != nil {
		return ff.links.key.base()
	}
	if elem, ok := listElem(ff.field.base()); ok {
		return elem
	}

	return ff.field.base()
}

// Help shows a line of text below the input.
func (ff *FormField[T]) Help(text string) *FormField[T] {
	ff.help = text

	return ff
}

// Placeholder shows a hint in an empty text or number input.
func (ff *FormField[T]) Placeholder(text string) *FormField[T] {
	ff.placeholder = text

	return ff
}

// Default fills in the input on the create page. For a field with several
// values, give a slice.
func (ff *FormField[T]) Default(value any) *FormField[T] {
	if ff.uploads() || ff.shown != nil || ff.layout || ff.input == "password" {
		ff.form.fail(fmt.Errorf("the field %q can't have a Default", ff.name))
	}
	ff.initial = value

	return ff
}

// Required refuses an empty input. The fields that aren't pointers, booleans,
// or lists are already required.
func (ff *FormField[T]) Required() *FormField[T] {
	required := true
	ff.required = &required
	if ff.end != nil {
		ff.end.Required()
	}

	return ff
}

// Optional accepts an empty input for a string that isn't a pointer, which is
// then stored as "".
func (ff *FormField[T]) Optional() *FormField[T] {
	required := false
	ff.required = &required
	if ff.end != nil {
		ff.end.Optional()
	}

	return ff
}

// Rules adds validation rules of the framework's rule package:
//
//	f.Text("Slug").Rules(rule.AlphaDash, rule.Max(60))
//
// A rule that reads another field by pointer, such as rule.Same, can't be
// used. Use RulesFor when a rule depends on the row.
func (ff *FormField[T]) Rules(rules ...validation.Rule) *FormField[T] {
	ff.rules = append(ff.rules, rules...)

	return ff
}

// RulesFor adds the rules that a function returns for the row. On the create
// page, the row is empty and its ID is zero.
func (ff *FormField[T]) RulesFor(rules func(item T) []validation.Rule) *FormField[T] {
	ff.rulesFor = append(ff.rulesFor, rules)

	return ff
}

// Unique refuses a value that another row has.
func (ff *FormField[T]) Unique() *FormField[T] {
	if ff.field == nil || ff.field.many() || ff.uploads() || ff.nest != nil {
		ff.form.fail(fmt.Errorf("the field %q can't be Unique", ff.name))
		return ff
	}
	ff.unique = true

	return ff.RulesFor(func(item T) []validation.Rule {
		unique := model.Unique[T](ff.field.Column)
		if id := reflect.ValueOf(idOf(item)); !id.IsZero() {
			unique = unique.Ignore(id.Interface())
		}

		return []validation.Rule{unique}
	})
}

// Confirmed adds a second input, in which the admin repeats the password.
func (ff *FormField[T]) Confirmed() *FormField[T] {
	if ff.input != "password" {
		ff.form.fail(fmt.Errorf("the field %q isn't a Password, so it can't be Confirmed", ff.name))
	}
	ff.confirm = true

	return ff
}

// Options sets the choices of a field. A request with another value is
// refused, except the value that the row already has.
func (ff *FormField[T]) Options(options ...Option) *FormField[T] {
	ff.choices = options

	return ff.OptionsFrom(func(context.Context) ([]Option, error) { return options, nil })
}

// OptionsFrom loads the choices for each request, such as from another table.
func (ff *FormField[T]) OptionsFrom(options func(ctx context.Context) ([]Option, error)) *FormField[T] {
	if !ff.choosing() && ff.input != "tags" {
		ff.form.fail(fmt.Errorf("the field %q has no choices", ff.name))
	}
	ff.options = options

	return ff
}

// Show chooses what a Display field shows, as Column.Display does.
func (ff *FormField[T]) Show(show func(item T) any) *FormField[T] {
	if ff.shown == nil {
		ff.form.fail(fmt.Errorf("the field %q isn't a Display, so it can't Show a value", ff.name))
		return ff
	}
	ff.shown.Display(show)

	return ff
}

// Disk sets the storage disk of an upload. The default is ADMIN_UPLOAD_DISK.
func (ff *FormField[T]) Disk(name string) *FormField[T] {
	ff.checkUpload("Disk")
	ff.disk = name

	return ff
}

// Directory sets the directory of an upload on its disk. The default is
// "files" or "images". The file itself gets a random name.
func (ff *FormField[T]) Directory(directory string) *FormField[T] {
	ff.checkUpload("Directory")
	ff.directory = strings.Trim(directory, "/")

	return ff
}

func (ff *FormField[T]) checkUpload(method string) {
	if !ff.uploads() {
		ff.form.fail(fmt.Errorf("the field %q doesn't store files, so it has no %s", ff.name, method))
	}
}

func (ff *FormField[T]) diskName() string {
	if ff.disk != "" {
		return ff.disk
	}

	return ff.form.disk
}
