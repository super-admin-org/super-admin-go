package admin

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"uuid"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

type formPage struct {
	Title  string
	Slug   string
	ID     any
	Fields []formField
	// Viewable is whether the row has a detail page.
	Viewable bool
}

// Uploads reports whether the form sends files, which needs another encoding.
func (p formPage) Uploads() bool {
	return slices.ContainsFunc(p.Fields, func(f formField) bool { return f.Input == "file" || f.Input == "image" })
}

// formField is one field as the views show it.
type formField struct {
	Name        string
	Label       string
	Input       string
	Step        string
	Value       any
	Required    bool
	Help        string
	Placeholder string
	// Options are the choices of a select, multiselect, radio, or checkboxes
	// field.
	Options []Option
	// Empty is whether a select or radio field offers no choice.
	Empty bool
	// File is the stored file of a file or image field, and nil without one.
	File *shownFile
	// Removable is whether the stored file can be removed.
	Removable bool
	// Cell is the value of a display field.
	Cell gridCell
}

// removeName is the input that removes a stored file.
func removeName(column string) string { return "_remove_" + column }

// RemoveName is the name of the checkbox that removes the stored file.
func (f formField) RemoveName() string { return removeName(f.Name) }

// step lets a number input accept decimals for float fields. Without it,
// browsers only submit whole numbers.
func step(f field) string {
	if f.whole() {
		return "1"
	}

	return "any"
}

// mustFill reports whether the field insists on a value. item is nil on the
// create page.
func (ff *FormField[T]) mustFill(item *T) bool {
	if ff.input == "password" && item != nil || ff.shown != nil {
		return false
	}
	if ff.required != nil {
		return *ff.required
	}

	return ff.links == nil && !ff.field.Nullable && ff.field.Kind != boolKind && ff.field.Kind != listKind
}

// current returns the row's value as formValue does.
func (ff *FormField[T]) current(item *T) any {
	v := reflect.ValueOf(item).Elem()
	if ff.links == nil {
		return formValue(v.FieldByIndex(ff.field.Index))
	}

	ids := []string{}
	for _, related := range ff.links.path.values(v) {
		ids = append(ids, valueText(related.FieldByName("ID")))
	}

	return ids
}

// currentTexts returns the row's value as the texts of its choices.
func (ff *FormField[T]) currentTexts(item *T) []string {
	switch value := ff.current(item).(type) {
	case []string:
		return value
	case string:
		if value != "" {
			return []string{value}
		}
	}

	return nil
}

// choicesFor loads the options, with their values as a request sends them. A
// value of the row that isn't an option any more is added, so that saving the
// form can't change it by accident.
func (ff *FormField[T]) choicesFor(ctx context.Context, item *T) ([]Option, error) {
	loaded, err := ff.options(ctx)
	if err != nil {
		return nil, err
	}
	options := make([]Option, len(loaded))
	for i, option := range loaded {
		options[i] = Option{Value: valueText(reflect.ValueOf(option.Value)), Label: option.Label}
	}
	if item == nil {
		return options, nil
	}

	for _, text := range ff.currentTexts(item) {
		if slices.ContainsFunc(options, func(o Option) bool { return o.Value == text }) {
			continue
		}
		label := text
		if ff.related {
			label = "#" + text
		}
		options = append(options, Option{Value: text, Label: label})
	}

	return options, nil
}

// show returns the form's fields for the page of item, or for the create page
// when item is nil.
func (f *Form[T]) show(ctx context.Context, item *T) ([]formField, error) {
	var fields []formField
	for _, ff := range f.fields {
		shown := formField{
			Name: ff.name, Label: ff.label, Input: ff.input, Required: ff.mustFill(item),
			Help: ff.help, Placeholder: ff.placeholder,
		}
		if ff.shown != nil {
			if item != nil {
				shown.Cell = ff.shown.cell(ctx, *item)
				fields = append(fields, shown)
			}
			continue
		}

		if item != nil {
			shown.Value = ff.current(item)
		} else if ff.initial != nil {
			shown.Value = formValue(reflect.ValueOf(ff.initial))
		}
		switch {
		case ff.choosing():
			options, err := ff.choicesFor(ctx, item)
			if err != nil {
				return nil, err
			}
			shown.Options = options
			shown.Empty = !shown.Required || shown.Value == nil || shown.Value == ""
		case ff.input == "date":
			// A time.Time field has a time of the day too.
			if text, ok := shown.Value.(string); ok && len(text) > len("2006-01-02") {
				shown.Value = text[:len("2006-01-02")]
			}
		case ff.input == "number":
			shown.Step = step(*ff.field)
		case ff.input == "password":
			shown.Value = nil
			if item != nil && ff.help == "" {
				shown.Help = "Leave empty to keep the current password."
			}
		case ff.uploads():
			stored, _ := shown.Value.(string)
			shown.Value = nil
			shown.File = showFile(ctx, ff.diskName(), stored)
			shown.Removable = !shown.Required
			// The stored file is enough for a required field.
			shown.Required = shown.Required && shown.File == nil
		}
		fields = append(fields, shown)

		if ff.confirm {
			fields = append(fields, formField{
				Name: ff.name + "_confirmation", Label: ff.label + " confirmation", Input: "password", Required: shown.Required,
			})
		}
	}

	return fields, nil
}

// submission is the validated input of a form.
type submission struct {
	columns []submittedColumn
	links   []submittedLinks
	files   []submittedFile
}

type submittedColumn struct {
	field field
	value reflect.Value
}

type submittedLinks struct {
	links *links
	keys  []string
}

type submittedFile struct {
	field  field
	change fileChange
}

// read validates the request against a struct built at run time from the
// form's fields only, so a request can't set a column the form doesn't show.
// item is nil on the create page.
func (f *Form[T]) read(r *web.Request, item *T) (*submission, error) {
	var fields []*FormField[T]
	var columns []reflect.StructField
	// positions holds the struct field of each form field. A file's checkbox
	// and a password's confirmation come right after it.
	var positions []int
	bind := func(name string, t reflect.Type) {
		columns = append(columns, reflect.StructField{
			Name: fmt.Sprintf("Field%d", len(columns)),
			Type: t,
			Tag:  reflect.StructTag(fmt.Sprintf(`json:%q`, name)),
		})
	}
	for _, ff := range f.fields {
		if ff.shown != nil {
			continue
		}
		fields, positions = append(fields, ff), append(positions, len(columns))
		if ff.links != nil {
			bind(ff.name, reflect.TypeFor[[]string]())
			continue
		}
		bind(ff.name, bindType(*ff.field, ff.input))
		if ff.uploads() {
			bind(removeName(ff.name), reflect.TypeFor[bool]())
		}
		if ff.confirm {
			bind(ff.name+"_confirmation", reflect.TypeFor[string]())
		}
	}
	input := reflect.New(reflect.StructOf(columns))
	value := func(i int) reflect.Value { return input.Elem().Field(positions[i]) }

	chosen := make([][]string, len(fields))
	rules := make([]validation.FieldRules, len(fields))
	for i, ff := range fields {
		var own []validation.Rule
		if ff.choosing() {
			options, err := ff.choicesFor(r, item)
			if err != nil {
				return nil, err
			}
			own = append(own, rule.Func(func(_ context.Context, field validation.Field) error {
				var ok bool
				if chosen[i], ok = pickChoices(options, value(i)); !ok {
					return field.Fail("The selected :attribute is invalid.")
				}

				return nil
			}))
		}
		rules[i] = ff.bindRules(value(i).Addr().Interface(), item, own)
	}
	if err := r.ValidateInto(input.Interface(), rules...); err != nil {
		return nil, err
	}

	in := &submission{}
	for i, ff := range fields {
		if ff.links != nil {
			in.links = append(in.links, submittedLinks{ff.links, chosen[i]})
			continue
		}
		if ff.uploads() {
			change := fileChange{disk: ff.diskName(), directory: ff.directory}
			change.upload, _ = value(i).Interface().(*web.Upload)
			change.remove = input.Elem().Field(positions[i]+1).Bool() && !ff.mustFill(item)
			if item != nil {
				change.old, _ = ff.current(item).(string)
			}
			in.files = append(in.files, submittedFile{*ff.field, change})
			continue
		}

		var v reflect.Value
		var err error
		switch {
		case ff.choosing():
			v, err = choiceValue(*ff.field, chosen[i])
		case ff.input == "password":
			password := valueText(value(i))
			if password == "" && item != nil {
				continue
			}
			if password == "" {
				v = reflect.Zero(ff.field.Type)
				break
			}
			if password, err = hash.Make(r, password); err == nil {
				v = ff.field.wrap(reflect.ValueOf(password).Convert(ff.field.base()))
			}
		default:
			v, err = modelValue(value(i), *ff.field)
		}
		if err != nil {
			return nil, err
		}
		in.columns = append(in.columns, submittedColumn{*ff.field, v})
	}

	return in, nil
}

// bindRules returns the field's rules, where ptr points at its value in the
// bound struct, and own are the rules of its choices.
func (ff *FormField[T]) bindRules(ptr any, item *T, own []validation.Rule) validation.FieldRules {
	rules := own
	if ff.mustFill(item) && !(ff.uploads() && item != nil && len(ff.currentTexts(item)) > 0) {
		rules = append([]validation.Rule{rule.Required}, rules...)
	}

	switch {
	case ff.input == "email":
		rules = append(rules, rule.Email)
		fallthrough
	case ff.input == "text" || ff.input == "hidden":
		// The size of a string column, unless the application knows better.
		if ff.field.Kind == textKind && len(ff.rules)+len(ff.rulesFor) == 0 {
			rules = append(rules, rule.Max(255))
		}
	case ff.input == "password":
		rules = append(rules, hash.Password)
		if ff.confirm {
			rules = append(rules, rule.Confirmed)
		}
	case ff.input == "file":
		rules = append(rules, rule.File)
	case ff.input == "image":
		rules = append(rules, rule.Image)
	}
	if ff.field != nil && !ff.choosing() && ff.input != "date" {
		switch ff.field.Kind {
		case numberKind:
			rules = append(rules, rangeRules(*ff.field)...)
		case timeKind:
			rules = append(rules, rule.DateFormat(dateTimeLayout, dateTimeSecondsLayout))
		}
	}

	rules = append(rules, ff.rules...)
	for _, more := range ff.rulesFor {
		var row T
		if item != nil {
			row = *item
		}
		rules = append(rules, more(row)...)
	}

	label := ff.label
	if !ff.titled {
		label = strings.ToLower(label)
	}

	return fieldRules{ptr: ptr, rules: rules, label: label}
}

// pickChoices returns the options that a request chose, in the order of the
// options, and reports false when it chose anything else.
func pickChoices(options []Option, input reflect.Value) ([]string, bool) {
	var texts []string
	if input.Kind() == reflect.Slice {
		texts = input.Interface().([]string)
	} else {
		texts = []string{input.String()}
	}

	var picked []string
	for _, option := range options {
		if text := option.Value.(string); slices.Contains(texts, text) && !slices.Contains(picked, text) {
			picked = append(picked, text)
		}
	}
	for _, text := range texts {
		if !slices.Contains(picked, text) {
			return nil, false
		}
	}

	return picked, true
}

// save writes the submission to item, as a new row when creating, with its
// files and links. Nothing is kept when a part of it fails.
func (f *Form[T]) save(ctx context.Context, item *T, in *submission, creating bool) (err error) {
	for i := range in.files {
		file := &in.files[i]
		if !file.change.changed() {
			continue
		}
		if err := file.change.store(ctx); err != nil {
			in.undoFiles(ctx)
			return err
		}
		value, err := choiceValue(file.field, []string{file.change.stored})
		if err != nil {
			in.undoFiles(ctx)
			return err
		}
		in.columns = append(in.columns, submittedColumn{file.field, value})
	}

	values := db.Values{}
	defaulted := false
	for _, c := range in.columns {
		values[c.field.Column] = c.value.Interface()
		defaulted = defaulted || c.field.Defaulted
	}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if creating {
			v := reflect.ValueOf(item).Elem()
			for _, c := range in.columns {
				v.FieldByIndex(c.field.Index).Set(c.value)
			}
			if err := model.Create(ctx, item); err != nil {
				return err
			}
		}
		// A new row has the database's default in place of a zero value, such
		// as an unchecked box. Write what the form said.
		if !creating || defaulted {
			if err := model.Update(ctx, item, values); err != nil {
				return err
			}
		}
		for _, l := range in.links {
			if err := syncLinks(ctx, item, l); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		in.undoFiles(ctx)
		return err
	}

	for _, file := range in.files {
		if file.change.changed() {
			removeUnused[T](ctx, file.change.disk, file.field.Column, file.change.old)
		}
	}

	return nil
}

func (in *submission) undoFiles(ctx context.Context) {
	for i := range in.files {
		in.files[i].change.undo(ctx)
	}
}

// syncLinks links item to exactly the chosen rows. The keys need the type that
// the join table's column reads as.
func syncLinks[T any](ctx context.Context, item *T, in submittedLinks) error {
	var err error
	switch in.links.key.Kind {
	case numberKind:
		err = syncKeys[T, int64](ctx, item, in)
	case uuidKind:
		err = syncKeys[T, uuid.UUID](ctx, item, in)
	default:
		err = syncKeys[T, string](ctx, item, in)
	}

	return err
}

func syncKeys[T, K any](ctx context.Context, item *T, in submittedLinks) error {
	keys := make([]K, len(in.keys))
	for i, text := range in.keys {
		key, err := textValue(reflect.TypeFor[K](), text)
		if err != nil {
			return err
		}
		keys[i] = key.Interface().(K)
	}
	_, err := model.Sync(ctx, item, in.links.path.relation, keys)

	return err
}

// storedFiles returns the files of a row, for deleting them after the row.
func (f *Form[T]) storedFiles(item *T) []submittedFile {
	var files []submittedFile
	for _, ff := range f.fields {
		if !ff.uploads() {
			continue
		}
		if stored, _ := ff.current(item).(string); stored != "" {
			files = append(files, submittedFile{*ff.field, fileChange{disk: ff.diskName(), old: stored}})
		}
	}

	return files
}

// saveFailed explains the failures an admin can do something about.
func saveFailed(ctx context.Context, err error) *web.Response {
	switch db.FailureOf(err) {
	case db.UniqueViolation:
		return web.Invalid("_form", "Nothing was saved, because another record already has one of these values.")
	case db.ForeignKeyViolation:
		return web.Invalid("_form", "Nothing was saved, because a record that this one refers to doesn't exist.")
	case db.InvalidValue, db.CheckViolation:
		slog.WarnContext(ctx, "super admin: the database refused a form", "error", err)

		return web.Invalid("_form", "Nothing was saved, because the database doesn't accept one of these values.")
	}

	return web.Fail(err)
}
