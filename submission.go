package admin

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
	"uuid"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/session"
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
	// Queue holds the IDs of the rows that a batch edit opens next.
	Queue []string
}

// Uploads reports whether the form sends files, which needs another encoding.
func (p formPage) Uploads() bool { return sendsFiles(p.Fields) }

func sendsFiles(fields []formField) bool {
	return slices.ContainsFunc(fields, func(f formField) bool {
		return slices.Contains([]string{"file", "image", "files", "images"}, f.Input) || sendsFiles(f.Children)
	})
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

	// Min and Max limit a number, and are "" without a limit.
	Min, Max string
	// Prepend and Append are shown before and after the input.
	Prepend, Append string
	// Style is "buttons" or "cards" for radio buttons and boxes.
	Style string
	// Items are the values of a tags or list field, and Entries those of a
	// keyvalue field.
	Items   []string
	Entries []keyValue
	// Files are the stored files of a files or images field.
	Files []shownFile
	// End is the second input of a range.
	End *formField
	// HTML is the content of an html item, Children the fields of a
	// fieldset, and Collapsed whether the fieldset starts closed.
	HTML      template.HTML
	Children  []formField
	Collapsed bool
	// Locked is whether the input can't be changed.
	Locked bool
	// ID and Active are the element id of a tab, and whether it is open.
	ID     string
	Active bool
	// Stacked is whether the label is above the input, in a row.
	Stacked bool
	// Columns is the grid class of a row.
	Columns string
	// WhenName and WhenValue are the input and the value that show a when
	// item, and Hidden is whether the input has another value now.
	WhenName, WhenValue string
	Hidden              bool
	// Key is the name of the field's errors when it differs from Name, as in
	// a row of a HasMany or Rows, or in an Embeds.
	Key string
	// Rows are the rows of a HasMany or Rows, Blank the inputs of a new row,
	// and KeyName the name of the input that sends the ID of each row of a
	// HasMany.
	Rows    []shownRow
	Blank   []formField
	KeyName string
}

// shownRow is one row of a HasMany or Rows: its ID, which is "" for a new row
// and in Rows, and its inputs.
type shownRow struct {
	Key   string
	Cells []formField
}

// InputType is the type attribute of the input.
func (f formField) InputType() string { return cmp.Or(inputTypes[f.Input], f.Input) }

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
	if ff.input == "password" && item != nil || ff.shown != nil || ff.layout || ff.nest != nil || ff.locked() {
		return false
	}
	if ff.required != nil {
		return *ff.required
	}

	return ff.links == nil && !ff.field.Nullable && ff.field.Kind != boolKind && !ff.field.many()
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
	var loaded []Option
	var err error
	if ff.itemOptions != nil {
		loaded, err = ff.itemOptions(ctx, item)
	} else {
		loaded, err = ff.options(ctx)
	}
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
		if ff.grouped {
			continue
		}
		shown, err := ff.show(ctx, item)
		if err != nil {
			return nil, err
		}
		fields = append(fields, shown...)
	}

	return groupTabs(fields), nil
}

// rowColumns are the grid classes of rows with two to four fields.
var rowColumns = map[int]string{2: "md:grid-cols-2", 3: "md:grid-cols-3", 4: "md:grid-cols-4"}

// groupTabs puts tabs that follow each other in one set, and opens the first
// tab with an error, or else the first tab.
func groupTabs(fields []formField) []formField {
	var grouped []formField
	for _, f := range fields {
		if f.Input != "tab" {
			grouped = append(grouped, f)
			continue
		}
		if n := len(grouped); n == 0 || grouped[n-1].Input != "tabs" {
			grouped = append(grouped, formField{Input: "tabs"})
		}
		set := &grouped[len(grouped)-1]
		set.Children = append(set.Children, f)
	}
	for i := range grouped {
		if grouped[i].Input != "tabs" {
			continue
		}
		tabs := grouped[i].Children
		open := slices.IndexFunc(tabs, func(tab formField) bool { return tab.Active })
		for j := range tabs {
			tabs[j].Active = j == max(open, 0)
		}
	}

	return grouped
}

// hasErrors reports whether a field, or a field inside it, has an error.
func hasErrors(f formField, errs validation.Errors) bool {
	for _, e := range errs {
		if f.Name != "" && (e.Field == f.Name || strings.HasPrefix(e.Field, f.Name+".")) {
			return true
		}
	}
	if f.End != nil && hasErrors(*f.End, errs) {
		return true
	}

	return slices.ContainsFunc(f.Children, func(child formField) bool { return hasErrors(child, errs) })
}

// inputTypes are the type attributes of the inputs that differ from their
// names.
var inputTypes = map[string]string{"ip": "text", "phone": "tel", "year": "number", "datetime": "datetime-local", "slider": "range"}

// show returns the field as the page shows it: none for a Display field on the
// create page, and two for a password with its confirmation.
func (ff *FormField[T]) show(ctx context.Context, item *T) ([]formField, error) {
	shown := formField{
		Name: ff.name, Label: ff.label, Input: ff.input, Required: ff.mustFill(item),
		Help: ff.help, Placeholder: ff.placeholder, Prepend: ff.prepend, Append: ff.append, Style: ff.style,
		Locked: ff.locked(),
	}
	switch {
	case ff.layout:
		shown.HTML, shown.Collapsed = ff.html, ff.collapsed
		for _, member := range ff.members {
			children, err := member.show(ctx, item)
			if err != nil {
				return nil, err
			}
			shown.Children = append(shown.Children, children...)
		}
		shown.Children = groupTabs(shown.Children)
		switch ff.input {
		case "tab":
			shown.ID = fmt.Sprintf("form-tab-%d", slices.Index(ff.form.fields, ff))
			shown.Active = hasErrors(shown, sessionErrors(ctx))
		case "row":
			shown.Columns = rowColumns[len(shown.Children)]
			for i := range shown.Children {
				shown.Children[i].Stacked = true
			}
		case "when":
			shown.WhenName, shown.WhenValue = ff.trigger.name, ff.whenText
			shown.Hidden = !slices.Contains(ff.trigger.texts(ctx, item), ff.whenText)
		}

		return []formField{shown}, nil
	case ff.shown != nil:
		if item == nil {
			return nil, nil
		}
		shown.Cell = ff.shown.cell(ctx, *item)

		return []formField{shown}, nil
	case ff.nest != nil:
		if err := ff.nest.show(ctx, &shown, rowOf(item)); err != nil {
			return nil, err
		}

		return []formField{shown}, nil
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
		// A tree's parent list starts with its own "None (at the top)".
		shown.Empty = !ff.treeParent && (!shown.Required || shown.Value == nil || shown.Value == "")
	case ff.input == "date":
		// A time.Time field has a time of the day too.
		if text, ok := shown.Value.(string); ok && len(text) > len("2006-01-02") {
			shown.Value = text[:len("2006-01-02")]
		}
	case ff.input == "number" || ff.input == "slider":
		shown.Step = cmp.Or(numberText(ff.stepSize), step(*ff.field))
		shown.Min, shown.Max = numberText(ff.low), numberText(ff.high)
	case ff.input == "year":
		shown.Step, shown.Min, shown.Max = "1", "1", "9999"
	case ff.input == "password":
		shown.Value = nil
		if item != nil && ff.help == "" {
			shown.Help = "Leave empty to keep the current password."
		}
	case ff.input == "tags" || ff.input == "list":
		shown.Items, _ = shown.Value.([]string)
		if old, ok := oldInput(ctx, ff.name); ok {
			shown.Items = old
		}
		shown.Value = nil
		if ff.options != nil {
			options, err := ff.choicesFor(ctx, nil)
			if err != nil {
				return nil, err
			}
			shown.Options = options
		}
	case ff.input == "keyvalue":
		shown.Entries, _ = shown.Value.([]keyValue)
		if keys, ok := oldInput(ctx, ff.name+".keys"); ok {
			values, _ := oldInput(ctx, ff.name+".values")
			shown.Entries = pairs(keys, values)
		}
		shown.Value = nil
	case ff.multiple():
		stored, _ := shown.Value.([]string)
		shown.Value = nil
		for _, path := range stored {
			shown.Files = append(shown.Files, *showFile(ctx, ff.diskName(), path))
		}
		shown.Required = shown.Required && len(shown.Files) == 0
	case ff.uploads():
		stored, _ := shown.Value.(string)
		shown.Value = nil
		shown.File = showFile(ctx, ff.diskName(), stored)
		shown.Removable = !shown.Required
		// The stored file is enough for a required field.
		shown.Required = shown.Required && shown.File == nil
	}
	if ff.end != nil {
		ends, err := ff.end.show(ctx, item)
		if err != nil {
			return nil, err
		}
		shown.End, shown.Label = &ends[0], ff.span
	}
	fields := []formField{shown}

	if ff.confirm {
		fields = append(fields, formField{
			Name: ff.name + "_confirmation", Label: ff.label + " confirmation", Input: "password", Required: shown.Required,
		})
	}

	return fields, nil
}

// oldInput returns the texts that a field sent before a validation error, and
// reports false when there was no error. A list without items sends nothing,
// so after an error it is empty.
func oldInput(ctx context.Context, key string) ([]string, bool) {
	if len(sessionErrors(ctx)) == 0 {
		return nil, false
	}
	value, _ := ctx.(*web.Request).Session().OldInput(key)
	switch value := value.(type) {
	case []any:
		texts := make([]string, len(value))
		for i, item := range value {
			// An empty item may be kept as null.
			if item != nil {
				texts[i] = fmt.Sprint(item)
			}
		}

		return texts, true
	case nil:
		return nil, true
	default:
		return []string{fmt.Sprint(value)}, true
	}
}

// sessionErrors returns the validation errors that sent the admin back to the
// form, if any.
func sessionErrors(ctx context.Context) validation.Errors {
	r, ok := ctx.(*web.Request)
	if !ok || !r.HasSession() {
		return nil
	}

	return r.Session().Errors(session.DefaultBag)
}

// texts returns the field's value as the texts of its inputs: what a request
// sent before an error, or else the row's value, or else the Default.
func (ff *FormField[T]) texts(ctx context.Context, item *T) []string {
	if old, ok := oldInput(ctx, ff.name); ok {
		return old
	}
	var value any
	switch {
	case item != nil:
		value = ff.current(item)
	case ff.initial != nil:
		value = formValue(reflect.ValueOf(ff.initial))
	}
	switch value := value.(type) {
	case []string:
		return value
	case string:
		return []string{value}
	}

	return nil
}

// submission is the validated input of a form.
type submission struct {
	columns []submittedColumn
	links   []submittedLinks
	files   []submittedFile
	lists   []submittedList
	nested  []submittedNested
	// after is where the admin goes after saving: "view", "edit", "create",
	// or "" for the list.
	after string
	// queue holds the IDs of the rows that a batch edit opens next.
	queue []string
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

type submittedList struct {
	field  field
	change *filesChange
}

// submittedNested is the rows of a HasMany, which are saved after the row.
type submittedNested struct {
	part nestedPart
	rows []nestedRow
}

// rowOf returns the row for a nestedPart, which is invalid on the create page.
func rowOf[T any](item *T) reflect.Value {
	if item == nil {
		return reflect.Value{}
	}

	return reflect.ValueOf(item)
}

// read validates the request against a struct built at run time from the
// form's fields only, so a request can't set a column the form doesn't show.
// item is nil on the create page.
func (f *Form[T]) read(r *web.Request, item *T, only ...*FormField[T]) (*submission, error) {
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
	var defaults []submittedColumn
	for _, ff := range f.fields {
		if ff.shown != nil || ff.layout {
			continue
		}
		// A field that the request doesn't send, such as one the quick create
		// row leaves out, keeps its default on the create page.
		skipped := len(only) > 0 && !slices.Contains(only, ff)
		if skipped || ff.locked() {
			if (skipped || ff.readonly) && item == nil && ff.initial != nil && ff.field != nil && ff.nest == nil && ff.links == nil {
				value, err := initialValue(*ff.field, ff.initial)
				if err != nil {
					return nil, err
				}
				defaults = append(defaults, submittedColumn{*ff.field, value})
			}
			continue
		}
		fields, positions = append(fields, ff), append(positions, len(columns))
		if ff.nest != nil {
			bind(ff.name, ff.nest.bindType())
			continue
		}
		if ff.links != nil {
			bind(ff.name, reflect.TypeFor[[]string]())
			continue
		}
		bind(ff.name, bindType(*ff.field, ff.input))
		switch {
		case ff.multiple():
			bind(removeName(ff.name), reflect.TypeFor[[]string]())
		case ff.uploads():
			bind(removeName(ff.name), reflect.TypeFor[bool]())
		}
		if ff.confirm {
			bind(ff.name+"_confirmation", reflect.TypeFor[string]())
		}
	}
	after := len(columns)
	bind("_after", reflect.TypeFor[string]())
	bind("_queue", reflect.TypeFor[[]string]())
	input := reflect.New(reflect.StructOf(columns))
	value := func(i int) reflect.Value { return input.Elem().Field(positions[i]) }

	// removed returns the stored files that a files field keeps, without
	// those the admin checked to remove.
	kept := func(i int) []string {
		var old []string
		if item != nil {
			old, _ = fields[i].current(item).([]string)
		}
		removed := input.Elem().Field(positions[i] + 1).Interface().([]string)

		return slices.DeleteFunc(old, func(path string) bool { return slices.Contains(removed, path) })
	}
	starts := map[*FormField[T]]int{}
	index := map[*FormField[T]]int{}
	for i, ff := range fields {
		index[ff] = i
		if ff.end != nil {
			starts[ff.end] = i
		}
	}
	// active reports whether every When around the field has its value.
	active := func(ff *FormField[T]) bool {
		for _, c := range ff.conditions {
			var texts []string
			if j, ok := index[c.trigger]; ok {
				texts = boundTexts(value(j))
			} else if item != nil {
				texts = c.trigger.currentTexts(item)
			}
			if !slices.Contains(texts, c.text) {
				return false
			}
		}

		return true
	}

	chosen := make([][]string, len(fields))
	rules := make([]validation.FieldRules, len(fields))
	for i, ff := range fields {
		if ff.nest != nil {
			label := ff.label
			if !ff.titled {
				label = strings.ToLower(label)
			}
			parts, err := ff.nest.rules(r, label, value(i), rowOf(item))
			if err != nil {
				return nil, err
			}
			for _, part := range parts {
				if len(ff.conditions) > 0 {
					bound := part.(fieldRules)
					bound.rules = onlyIf(func() bool { return active(ff) }, bound.rules)
					part = bound
				}
				rules = append(rules, part)
			}
			continue
		}
		var own []validation.Rule
		if ff.mustFill(item) {
			switch {
			case ff.multiple():
				own = append(own, presence(func(_ context.Context, field validation.Field) error {
					if value(i).Len() == 0 && len(kept(i)) == 0 {
						return field.Fail("The :attribute field is required.")
					}

					return nil
				}))
			case ff.input == "tags" || ff.input == "list":
				own = append(own, presence(func(_ context.Context, field validation.Field) error {
					if len(typedTexts(ff.input, texts(value(i).Interface().([]*string)))) == 0 {
						return field.Fail("The :attribute field is required.")
					}

					return nil
				}))
			case ff.input == "keyvalue":
				own = append(own, presence(func(_ context.Context, field validation.Field) error {
					if len(value(i).Interface().(keyValueInput).entries()) == 0 {
						return field.Fail("The :attribute field is required.")
					}

					return nil
				}))
			}
		}
		if ff.input == "keyvalue" {
			own = append(own, rule.Func(func(_ context.Context, field validation.Field) error {
				return checkEntries(field, value(i).Interface().(keyValueInput).entries())
			}))
		}
		if j, ok := starts[ff]; ok {
			start := strings.ToLower(fields[j].label)
			if fields[j].titled {
				start = fields[j].label
			}
			own = append(own, rule.Func(func(_ context.Context, field validation.Field) error {
				from, to := rangeText(valueText(value(j))), rangeText(valueText(value(i)))
				if from != "" && to != "" && to < from {
					return field.Fail("The :attribute can't be before the " + start + ".")
				}

				return nil
			}))
		}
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
		if len(ff.conditions) > 0 {
			bound := rules[i].(fieldRules)
			bound.rules = onlyIf(func() bool { return active(ff) }, bound.rules)
			rules[i] = bound
		}
	}
	if err := r.ValidateInto(input.Interface(), rules...); err != nil {
		return nil, f.itemErrors(err)
	}

	in := &submission{after: input.Elem().Field(after).String(), columns: defaults}
	in.queue, _ = input.Elem().Field(after + 1).Interface().([]string)
	for i, ff := range fields {
		if !active(ff) {
			continue
		}
		if ff.nest != nil {
			column, rows, err := ff.nest.convert(value(i), rowOf(item))
			if err != nil {
				return nil, err
			}
			if column.IsValid() {
				in.columns = append(in.columns, submittedColumn{*ff.field, column})
			} else {
				in.nested = append(in.nested, submittedNested{ff.nest, rows})
			}
			continue
		}
		if ff.links != nil {
			in.links = append(in.links, submittedLinks{ff.links, chosen[i]})
			continue
		}
		if ff.multiple() {
			change := &filesChange{disk: ff.diskName(), directory: ff.directory, kept: kept(i)}
			change.uploads, _ = value(i).Interface().([]*web.Upload)
			if item != nil {
				old, _ := ff.current(item).([]string)
				change.removed = slices.DeleteFunc(old, func(path string) bool { return slices.Contains(change.kept, path) })
			}
			in.lists = append(in.lists, submittedList{*ff.field, change})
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
		case ff.input == "keyvalue":
			v = mapValue(*ff.field, value(i).Interface().(keyValueInput).entries())
		case ff.typed():
			v, err = choiceValue(*ff.field, typedTexts(ff.input, texts(value(i).Interface().([]*string))))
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

// itemErrors moves the errors of the items of a list, such as tags.2, to the
// list, where the page shows them.
func (f *Form[T]) itemErrors(err error) error {
	var invalid *web.InputError
	if !errors.As(err, &invalid) {
		return err
	}
	var fields validation.Errors
	for _, failed := range invalid.Fields {
		name, _, _ := strings.Cut(failed.Field, ".")
		if i := slices.IndexFunc(f.fields, func(ff *FormField[T]) bool { return ff.name == name && ff.field != nil && ff.field.many() }); i >= 0 {
			failed.Field = name
		}
		if j := slices.IndexFunc(fields, func(e validation.FieldError) bool { return e.Field == failed.Field }); j >= 0 {
			for _, message := range failed.Messages {
				if !slices.Contains(fields[j].Messages, message) {
					fields[j].Messages = append(fields[j].Messages, message)
				}
			}
			continue
		}
		fields = append(fields, validation.FieldError{Field: failed.Field, Messages: slices.Clone(failed.Messages)})
	}
	invalid.Fields = fields

	return invalid
}

// bindRules returns the field's rules, where ptr points at its value in the
// bound struct, and own are the rules of its choices.
func (ff *FormField[T]) bindRules(ptr any, item *T, own []validation.Rule) validation.FieldRules {
	label := ff.label
	if !ff.titled {
		label = strings.ToLower(label)
	}
	rules := own
	if ff.mustFill(item) && !ff.multiple() && !ff.typed() && !(ff.uploads() && item != nil && len(ff.currentTexts(item)) > 0) {
		rules = append([]validation.Rule{rule.Required}, rules...)
	}

	switch {
	case ff.input == "email":
		rules = append(rules, rule.Email)
	case ff.input == "url":
		rules = append(rules, rule.URL)
	case ff.input == "ip":
		rules = append(rules, rule.IP)
	case ff.input == "phone":
		rules = append(rules, rule.Regex(`^\+?\(?[0-9][0-9 ().-]{2,29}$`))
	case ff.input == "color":
		rules = append(rules, rule.HexColor)
	case ff.input == "time":
		rules = append(rules, rule.DateFormat("15:04", "15:04:05"))
	case ff.input == "month":
		rules = append(rules, rule.DateFormat("2006-01"))
	case ff.input == "year" && ff.field.Kind == textKind:
		rules = append(rules, rule.Regex(`^[0-9]{4}$`))
	case ff.input == "year":
		rules = append(rules, rule.Between(1, 9999))
	}
	if ff.low != nil {
		rules = append(rules, rule.Min(*ff.low), rule.Max(*ff.high))
	}

	switch {
	case ff.input == "text" || ff.input == "hidden" || ff.input == "email" || ff.input == "url" || ff.input == "phone":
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
	case ff.input == "tags" || ff.input == "list":
		elem, _ := listElem(ff.field.base())
		switch kind, _ := kindOf(elem); {
		case kind == textKind:
			rules = append(rules, rule.Each(rule.Max(255)).Label(label))
		case elem.Kind() >= reflect.Int && elem.Kind() <= reflect.Uint64:
			rules = append(rules, rule.Each(rule.Integer).Label(label))
		default:
			rules = append(rules, rule.Each(rule.Numeric).Label(label))
		}
	}
	if ff.field != nil && !ff.choosing() && ff.input != "date" && !ff.multiple() {
		switch ff.field.Kind {
		case numberKind:
			rules = append(rules, rangeRules(*ff.field)...)
		case timeKind:
			rules = append(rules, rule.DateFormat(dateTimeLayout, dateTimeSecondsLayout))
		}
	}

	added := slices.Clone(ff.rules)
	for _, more := range ff.rulesFor {
		var row T
		if item != nil {
			row = *item
		}
		added = append(added, more(row)...)
	}
	switch {
	case ff.multiple():
		// The rules of a files field are for each file.
		check := rule.File
		if ff.input == "images" {
			check = rule.Image
		}
		rules = append(rules, rule.Each(append([]validation.Rule{check}, added...)...).Label(label))
	default:
		rules = append(rules, added...)
	}

	return fieldRules{ptr: ptr, rules: rules, label: label}
}

// boundTexts returns a bound input as the texts that a When compares.
func boundTexts(v reflect.Value) []string {
	switch items := v.Interface().(type) {
	case []string:
		return items
	case []*string:
		return texts(items)
	}

	return []string{valueText(v)}
}

// onlyIf makes rules apply only while active reports true.
func onlyIf(active func() bool, rules []validation.Rule) []validation.Rule {
	wrapped := make([]validation.Rule, len(rules))
	for i, r := range rules {
		if each, ok := r.(interface {
			EachSpec() ([]validation.Rule, string, string)
		}); ok {
			inner, label, invalid := each.EachSpec()
			rule := rule.Each(onlyIf(active, inner)...).Label(label)
			if invalid != "" {
				rule = rule.Invalid(invalid)
			}
			wrapped[i] = rule
			continue
		}
		wrapped[i] = conditional{active, r}
	}

	return wrapped
}

// conditional is a rule that applies only while active reports true.
type conditional struct {
	active func() bool
	rule   validation.Rule
}

func (c conditional) Validate(ctx context.Context, field validation.Field) error {
	if !c.active() {
		return nil
	}

	return c.rule.Validate(ctx, field)
}

// Implicit keeps an implicit rule, such as Required, implicit.
func (c conditional) Implicit() bool {
	implicit, ok := c.rule.(interface{ Implicit() bool })

	return ok && implicit.Implicit()
}

// presence is a rule that runs on an empty input too, as Required does.
type presence func(ctx context.Context, field validation.Field) error

func (p presence) Validate(ctx context.Context, field validation.Field) error { return p(ctx, field) }

// Implicit makes the validator run the rule on an empty input.
func (presence) Implicit() bool { return true }

// checkEntries refuses a map with an empty or repeated key, or a key or value
// longer than 255 characters.
func checkEntries(field validation.Field, entries []keyValue) error {
	seen := map[string]bool{}
	for _, entry := range entries {
		switch {
		case entry.Key == "":
			return field.Fail("Each value of the :attribute needs a key.")
		case seen[entry.Key]:
			return field.Fail("The :attribute has the key " + strconv.Quote(entry.Key) + " twice.")
		case utf8.RuneCountInString(entry.Key) > 255 || utf8.RuneCountInString(entry.Value) > 255:
			return field.Fail("A key or value of the :attribute is longer than 255 characters.")
		}
		seen[entry.Key] = true
	}

	return nil
}

// rangeText returns a time as a range compares it, with the seconds that
// browsers leave out when they are zero.
func rangeText(text string) string {
	if len(text) == len("15:04") || len(text) == len(dateTimeLayout) {
		return text + ":00"
	}

	return text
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
	for _, list := range in.lists {
		if !list.change.changed() {
			continue
		}
		if err := list.change.store(ctx); err != nil {
			in.undoFiles(ctx)
			return err
		}
		value, err := choiceValue(list.field, list.change.paths())
		if err != nil {
			in.undoFiles(ctx)
			return err
		}
		in.columns = append(in.columns, submittedColumn{list.field, value})
	}

	err = db.Transaction(ctx, func(ctx context.Context) error {
		v := reflect.ValueOf(item).Elem()
		// Update writes only what differs from the item, so the item keeps
		// its stored values until then.
		before := v.Interface()
		for _, c := range in.columns {
			v.FieldByIndex(c.field.Index).Set(c.value)
		}
		for _, hook := range f.saving {
			if err := hook(ctx, item, creating); err != nil {
				return err
			}
		}
		if err := own(ctx, item, creating); err != nil {
			return err
		}
		// A hook may have changed what the form wrote, or other columns.
		values := db.Values{}
		defaulted := false
		for _, c := range in.columns {
			values[c.field.Column] = v.FieldByIndex(c.field.Index).Interface()
			defaulted = defaulted || c.field.Defaulted
		}
		if !creating {
			stored := reflect.ValueOf(before)
			for _, fd := range f.grid.fields {
				if _, ok := values[fd.Column]; ok || fd.Name == "ID" {
					continue
				}
				if now := v.FieldByIndex(fd.Index).Interface(); !reflect.DeepEqual(now, stored.FieldByIndex(fd.Index).Interface()) {
					values[fd.Column] = now
				}
			}
			v.Set(stored)
		}
		if creating {
			if err := model.Create(ctx, item); err != nil {
				return err
			}
		}
		// A new row has the database's default in place of a zero value, such
		// as an unchecked box. Write what the form said.
		if (!creating || defaulted) && len(values) > 0 {
			if err := model.Update(ctx, item, values); err != nil {
				return err
			}
		}
		for _, l := range in.links {
			if err := syncLinks(ctx, item, l); err != nil {
				return err
			}
		}
		for _, n := range in.nested {
			if err := n.part.save(ctx, reflect.ValueOf(item), n.rows); err != nil {
				return err
			}
		}
		for _, hook := range f.saved {
			if err := hook(ctx, item, creating); err != nil {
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
	for _, list := range in.lists {
		for _, removed := range list.change.removed {
			removeFile[T](ctx, list.change.disk, list.field, removed)
		}
	}

	return nil
}

func (in *submission) undoFiles(ctx context.Context) {
	for i := range in.files {
		in.files[i].change.undo(ctx)
	}
	for _, list := range in.lists {
		list.change.undo(ctx)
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

	return syncIDs(ctx, item, in.links.path.relation, keys)
}

// syncTexts links item to exactly the rows with the keys, which have the kind.
func syncTexts[T any](ctx context.Context, item *T, relation string, kind fieldKind, keys []string) error {
	in := submittedLinks{links: &links{path: relationPath{relation: relation}, key: field{Kind: kind}}, keys: keys}

	return syncLinks(ctx, item, in)
}

// storedFiles returns the files of a row, for deleting them after the row.
func (f *Form[T]) storedFiles(item *T) []submittedFile {
	var files []submittedFile
	for _, ff := range f.fields {
		if !ff.uploads() {
			continue
		}
		if ff.multiple() {
			stored, _ := ff.current(item).([]string)
			for _, path := range stored {
				files = append(files, submittedFile{*ff.field, fileChange{disk: ff.diskName(), old: path}})
			}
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
	if refused, ok := errors.AsType[*refusal](err); ok {
		return web.Invalid("_form", refused.message)
	}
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
