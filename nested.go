package admin

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
)

// rowInputs are the inputs that the form of a HasMany, Rows, or Embeds can
// hold: those that send one value.
var rowInputs = []string{
	"text", "textarea", "email", "url", "ip", "phone", "number", "year", "color",
	"date", "datetime", "time", "month", "select", "switch", "checkbox", "hidden",
}

// keyName is the input that sends the ID of each row of a HasMany.
const keyName = "_key"

// nestedPart is the form inside a HasMany, Rows, or Embeds. Its fields belong
// to another type than the outer form's, so the outer form reaches it through
// these methods, with its own row as a reflect.Value of a *T. That value is
// invalid on the create page.
type nestedPart interface {
	check() error
	// relation is the relationship that the edit page loads, or "".
	relation() string
	show(ctx context.Context, shown *formField, parent reflect.Value) error
	bindType() reflect.Type
	rules(ctx context.Context, name string, bound reflect.Value, parent reflect.Value) ([]validation.FieldRules, error)
	// convert returns the value of a Rows or Embeds column, or the rows that
	// save writes for a HasMany.
	convert(bound reflect.Value, parent reflect.Value) (reflect.Value, []nestedRow, error)
	save(ctx context.Context, parent reflect.Value, rows []nestedRow) error
	// limit takes the rows that the signed-in admin doesn't reach out of the
	// loaded outer row, and tracks are the models that the form writes.
	limit(ctx context.Context, parent reflect.Value)
	tracks() []Tracked
}

// nestedRow is one row that a HasMany writes: its ID, or "" for a new row, and
// the value of each field of its form.
type nestedRow struct {
	key    string
	values []reflect.Value
}

// nestedForm is a nestedPart whose rows are a C.
type nestedForm[C any] struct {
	form *Form[C]
	// mode is "hasmany", "table", or "embeds".
	mode string
	// title names the item in mistakes, such as `HasMany("Comments")`.
	title string
	// index finds the relationship or the column in the outer row.
	index []int
	// path is the relationship of a HasMany, which the edit page loads.
	path relationPath
	// foreignKey is the field of a row that refers to the outer row, and
	// localKey the outer row's field that it holds.
	foreignKey, localKey field
}

// HasMany adds a table of the rows of a has_many relationship, which the admin
// can change, add to, and remove from. build adds the inputs of a row:
//
//	admin.HasMany(f, "Comments", func(f *admin.Form[models.Comment]) {
//		f.Text("Author")
//		f.Textarea("Body")
//	})
//
// A row holds inputs that send one value: text, number, date and time
// inputs, Select, Switch, Checkbox, and Hidden. Saving writes the rows in the
// transaction of the outer row, with the foreign key of the relationship, and
// deletes the rows that the admin removed.
func HasMany[T, C any](f *Form[T], relation string, build func(f *Form[C]), title ...string) *FormField[T] {
	n := &nestedForm[C]{mode: "hasmany", title: fmt.Sprintf("HasMany(%q)", relation)}
	ff := &FormField[T]{form: f, name: db.ColumnName(relation), label: headline(relation), input: "rows", nest: n}
	f.titled(ff, title)

	path, tag, err := f.relation(relation, "has_many")
	if err != nil {
		f.fail(err)
		return ff
	}
	sf, _ := reflect.TypeFor[T]().FieldByName(relation)
	if sf.Type != reflect.TypeFor[[]C]() {
		f.fail(fmt.Errorf("%s holds %s, and its form is for %s", n.title, sf.Type, reflect.TypeFor[C]()))
		return ff
	}
	if tag["scope"] != "" {
		f.fail(fmt.Errorf("%s has a scope, and the form would remove the rows that it leaves out", n.title))
		return ff
	}
	fields, err := modelFields(reflect.TypeFor[C]())
	if err != nil {
		f.fail(err)
		return ff
	}
	foreignKey := cmp.Or(tag["foreign_key"], db.ColumnName(reflect.TypeFor[T]().Name())+"_id")
	i := slices.IndexFunc(fields, func(f field) bool { return f.Column == foreignKey })
	if i < 0 {
		f.fail(fmt.Errorf("%s refers to the column %q, and %s has no such field", n.title, foreignKey, reflect.TypeFor[C]()))
		return ff
	}
	localKey := cmp.Or(tag["local_key"], "id")
	j := slices.IndexFunc(f.grid.fields, func(f field) bool { return f.Column == localKey })
	if j < 0 {
		f.fail(fmt.Errorf("%s needs the column %q, and the model has no such field", n.title, localKey))
		return ff
	}
	n.index, n.path, n.foreignKey, n.localKey = sf.Index, path, fields[i], f.grid.fields[j]
	n.build(fields, f.disk, build)
	f.fields = append(f.fields, ff)

	return ff
}

// Rows adds a table of rows that a db.JSON[[]C] column holds, which the admin
// can change, add to, and remove from. build adds the inputs of a row, as for
// HasMany:
//
//	admin.Rows(f, "Prices", func(f *admin.Form[models.Price]) {
//		f.Number("Quantity")
//		f.Number("Amount")
//	})
//
// The rows are saved as the form shows them, so a field of C that the form
// leaves out is empty.
func Rows[T, C any](f *Form[T], name string, build func(f *Form[C]), title ...string) *FormField[T] {
	return jsonPart[T](f, "table", fmt.Sprintf("Rows(%q)", name), name, reflect.TypeFor[db.JSON[[]C]](), build, title)
}

// Embeds adds the inputs of an object that a db.JSON[C] column holds. build adds
// them, as for HasMany:
//
//	admin.Embeds(f, "Address", func(f *admin.Form[models.Address]) {
//		f.Text("Street")
//		f.Text("City")
//	})
//
// A field of C that the form leaves out keeps its value.
func Embeds[T, C any](f *Form[T], name string, build func(f *Form[C]), title ...string) *FormField[T] {
	return jsonPart[T](f, "embeds", fmt.Sprintf("Embeds(%q)", name), name, reflect.TypeFor[db.JSON[C]](), build, title)
}

func jsonPart[T, C any](f *Form[T], mode, what, name string, want reflect.Type, build func(f *Form[C]), title []string) *FormField[T] {
	n := &nestedForm[C]{mode: mode, title: what}
	input := "rows"
	if mode == "embeds" {
		input = "embeds"
	}
	ff := &FormField[T]{form: f, name: db.ColumnName(name), label: headline(name), input: input, nest: n}
	f.titled(ff, title)

	sf, ok := reflect.TypeFor[T]().FieldByName(name)
	if !ok || !sf.IsExported() {
		f.fail(fmt.Errorf("the model has no field %q the panel can use", name))
		return ff
	}
	if sf.Type != want {
		f.fail(fmt.Errorf("%s needs a field of the type %s, and %s is a %s", what, want, name, sf.Type))
		return ff
	}
	column := columnName(sf)
	if column == "" {
		f.fail(fmt.Errorf("the field %q has no column", name))
		return ff
	}
	fields, err := structFields(reflect.TypeFor[C]())
	if err != nil {
		f.fail(err)
		return ff
	}
	ff.field = &field{Name: sf.Name, Column: column, Label: headline(sf.Name), Kind: nestedKind, Type: sf.Type, Index: sf.Index}
	ff.name = column
	n.index = sf.Index
	n.build(fields, f.disk, build)
	f.fields = append(f.fields, ff)

	return ff
}

func (n *nestedForm[C]) build(fields []field, disk string, build func(f *Form[C])) {
	n.form = newForm[C](fields, disk)
	build(n.form)
}

// inputs returns the fields of the form, without the items that write nothing.
func (n *nestedForm[C]) inputs() []*FormField[C] {
	return slices.DeleteFunc(slices.Clone(n.form.fields), func(ff *FormField[C]) bool { return ff.layout })
}

func (n *nestedForm[C]) check() error {
	if n.form == nil {
		return nil
	}
	seen := map[string]bool{}
	for _, ff := range n.form.fields {
		switch {
		case ff.layout || ff.shown != nil || ff.links != nil || ff.nest != nil || ff.end != nil || !slices.Contains(rowInputs, ff.input):
			n.form.fail(fmt.Errorf("%s can't hold the input %s of %q. It holds inputs that send one value", n.title, ff.input, cmp.Or(ff.name, ff.label)))
			continue
		case ff.locked() || len(ff.conditions) > 0:
			n.form.fail(fmt.Errorf("the field %q of %s can't be Readonly, disabled, or inside When", ff.name, n.title))
		case ff.field != nil && n.mode == "hasmany" && ff.field.Column == n.foreignKey.Column:
			n.form.fail(fmt.Errorf("the field %q of %s is its foreign key, which the panel writes", ff.name, n.title))
		case seen[ff.name]:
			n.form.fail(fmt.Errorf("two fields of %s write %q", n.title, ff.name))
		}
		seen[ff.name] = true
		n.form.fail(ff.check())
	}
	if len(n.form.fields) == 0 {
		n.form.fail(fmt.Errorf("%s has no fields", n.title))
	}

	return errors.Join(n.form.grid.errs...)
}

func (n *nestedForm[C]) relation() string {
	if n.mode != "hasmany" {
		return ""
	}

	return n.path.relation
}

// stored returns the rows of the outer row, or none on the create page.
func (n *nestedForm[C]) stored(parent reflect.Value) []C {
	if !parent.IsValid() || n.index == nil {
		return nil
	}
	v := parent.Elem().FieldByIndex(n.index)
	switch n.mode {
	case "hasmany":
		return v.Interface().([]C)
	case "table":
		return v.Field(0).Interface().([]C)
	}

	return []C{v.Field(0).Interface().(C)}
}

func (n *nestedForm[C]) show(ctx context.Context, shown *formField, parent reflect.Value) error {
	stored := n.stored(parent)
	var blanks []formField
	for _, ff := range n.inputs() {
		cells, err := ff.show(ctx, nil)
		if err != nil {
			return err
		}
		blank := cells[0]
		blank.Value = cellText(ff, blank.Value)
		if ff.choosing() {
			// The rows may hold values that aren't options any more.
			for i := range stored {
				text := valueText(reflect.ValueOf(stored[i]).FieldByIndex(ff.field.Index))
				if text != "" && !slices.ContainsFunc(blank.Options, func(o Option) bool { return o.Value == text }) {
					blank.Options = append(blank.Options, Option{Value: text, Label: text})
				}
			}
		}
		blanks = append(blanks, blank)
	}

	if n.mode == "embeds" {
		for j, ff := range n.inputs() {
			cell := blanks[j]
			cell.Name, cell.Key = shown.Name+"["+ff.name+"]", shown.Name+"."+ff.name
			if old, ok := oldInput(ctx, cell.Key); ok {
				cell.Value = strings.Join(old, "")
			} else if len(stored) > 0 {
				cell.Value = cellText(ff, ff.current(&stored[0]))
			}
			cell.Empty = cell.Empty || cell.Value == ""
			cell.Stacked = true
			shown.Children = append(shown.Children, cell)
		}

		return nil
	}

	for j, ff := range n.inputs() {
		blanks[j].Name = shown.Name + "[" + ff.name + "][]"
	}
	shown.Blank = blanks
	if len(blanks) > 0 {
		// A failure of the whole table, such as rows that don't line up.
		shown.Key = shown.Name + "." + n.inputs()[0].name
	}
	if n.mode == "hasmany" {
		shown.KeyName = shown.Name + "[" + keyName + "][]"
	}

	row := func(i int, key string, text func(j int, ff *FormField[C]) string) {
		cells := slices.Clone(blanks)
		for j, ff := range n.inputs() {
			cells[j].Value = text(j, ff)
			cells[j].Key = fmt.Sprintf("%s.%s.%d", shown.Name, ff.name, i)
			cells[j].Empty = !cells[j].Required || cells[j].Value == ""
		}
		shown.Rows = append(shown.Rows, shownRow{Key: key, Cells: cells})
	}
	if len(sessionErrors(ctx)) > 0 {
		inputs := n.inputs()
		columns := make([][]string, len(inputs))
		count := 0
		for j, ff := range inputs {
			columns[j], _ = oldInput(ctx, shown.Name+"."+ff.name)
			count = max(count, len(columns[j]))
		}
		keys, _ := oldInput(ctx, shown.Name+"."+keyName)
		for i := range count {
			key := ""
			if i < len(keys) {
				key = keys[i]
			}
			row(i, key, func(j int, _ *FormField[C]) string {
				if i < len(columns[j]) {
					return columns[j][i]
				}

				return ""
			})
		}

		return nil
	}
	for i := range stored {
		key := ""
		if n.mode == "hasmany" {
			key = valueText(reflect.ValueOf(stored[i]).FieldByName("ID"))
		}
		row(i, key, func(_ int, ff *FormField[C]) string { return cellText(ff, ff.current(&stored[i])) })
	}

	return nil
}

// cellText returns a value of formValue as the text of the field's input.
func cellText[C any](ff *FormField[C], value any) string {
	text := ""
	if value != nil {
		text = fmt.Sprint(value)
	}
	// A time.Time field has a time of the day too.
	if ff.input == "date" && len(text) > len("2006-01-02") {
		text = text[:len("2006-01-02")]
	}

	return text
}

// bindType is a struct with a list for each input of a table, or the value of
// each input of an Embeds.
func (n *nestedForm[C]) bindType() reflect.Type {
	var columns []reflect.StructField
	add := func(name string, t reflect.Type) {
		columns = append(columns, reflect.StructField{
			Name: fmt.Sprintf("Field%d", len(columns)),
			Type: t,
			Tag:  reflect.StructTag(fmt.Sprintf(`json:%q`, name)),
		})
	}
	// An empty item of a list of strings would fail as required, so the
	// items are pointers, which are nil when empty.
	if n.mode == "hasmany" {
		add(keyName, reflect.TypeFor[[]*string]())
	}
	for _, ff := range n.inputs() {
		t := bindType(*ff.field, ff.input)
		if n.mode != "embeds" {
			if t.Kind() != reflect.Pointer {
				t = reflect.PointerTo(t)
			}
			t = reflect.SliceOf(t)
		}
		add(ff.name, t)
	}

	return reflect.StructOf(columns)
}

// columns returns the bound input of each field, after the IDs of a HasMany.
func (n *nestedForm[C]) columns(bound reflect.Value) []reflect.Value {
	first := 0
	if n.mode == "hasmany" {
		first = 1
	}
	columns := make([]reflect.Value, bound.NumField()-first)
	for j := range columns {
		columns[j] = bound.Field(first + j)
	}

	return columns
}

func (n *nestedForm[C]) rules(ctx context.Context, name string, bound reflect.Value, parent reflect.Value) ([]validation.FieldRules, error) {
	stored := n.stored(parent)
	columns := n.columns(bound)
	var all []validation.FieldRules
	for j, ff := range n.inputs() {
		var own []validation.Rule
		if ff.choosing() {
			options, err := ff.choicesFor(ctx, nil)
			if err != nil {
				return nil, err
			}
			allowed := make([]string, 0, len(options))
			for _, option := range options {
				allowed = append(allowed, option.Value.(string))
			}
			for i := range stored {
				allowed = append(allowed, valueText(reflect.ValueOf(stored[i]).FieldByIndex(ff.field.Index)))
			}
			own = append(own, rule.Func(func(_ context.Context, field validation.Field) error {
				if text := field.String(); text != "" && !slices.Contains(allowed, text) {
					return field.Fail("The selected :attribute is invalid.")
				}

				return nil
			}))
		}
		inner := ff.bindRules(nil, nil, own).(fieldRules)
		if n.mode == "embeds" {
			inner.ptr = columns[j].Addr().Interface()
			all = append(all, inner)
			continue
		}
		rules := []validation.Rule{rule.Each(inner.rules...).Label(inner.label)}
		if j == 0 {
			// Every input of a row sends a value, so the lists line up.
			rules = append([]validation.Rule{presence(func(_ context.Context, field validation.Field) error {
				for k := range bound.NumField() {
					if bound.Field(k).Len() != columns[0].Len() {
						return field.Fail("The rows of the " + name + " don't line up. Reload the page.")
					}
				}

				return nil
			})}, rules...)
		}
		all = append(all, fieldRules{ptr: columns[j].Addr().Interface(), rules: rules, label: inner.label})
	}

	return all, nil
}

// cellValue converts the bound input of a field to the type of its field.
func cellValue[C any](ff *FormField[C], input reflect.Value) (reflect.Value, error) {
	if ff.choosing() {
		return choiceValue(*ff.field, []string{valueText(input)})
	}

	return modelValue(input, *ff.field)
}

func (n *nestedForm[C]) convert(bound reflect.Value, parent reflect.Value) (reflect.Value, []nestedRow, error) {
	inputs, columns := n.inputs(), n.columns(bound)
	count := 1
	if n.mode != "embeds" && len(columns) > 0 {
		count = columns[0].Len()
	}
	rows := make([]nestedRow, count)
	for i := range rows {
		if n.mode == "hasmany" {
			rows[i].key = valueText(bound.Field(0).Index(i))
		}
		rows[i].values = make([]reflect.Value, len(inputs))
		for j, ff := range inputs {
			input := columns[j]
			if n.mode != "embeds" {
				input = input.Index(i)
			}
			value, err := cellValue(ff, input)
			if err != nil {
				return reflect.Value{}, nil, err
			}
			rows[i].values[j] = value
		}
	}

	switch n.mode {
	case "table":
		items := make([]C, len(rows))
		for i, row := range rows {
			n.set(&items[i], row)
		}
		column := reflect.New(reflect.TypeFor[db.JSON[[]C]]()).Elem()
		column.Field(0).Set(reflect.ValueOf(items))

		return column, nil, nil
	case "embeds":
		// The fields that the form leaves out keep their values.
		var object C
		if stored := n.stored(parent); len(stored) > 0 {
			object = stored[0]
		}
		n.set(&object, rows[0])
		column := reflect.New(reflect.TypeFor[db.JSON[C]]()).Elem()
		column.Field(0).Set(reflect.ValueOf(object))

		return column, nil, nil
	}

	return reflect.Value{}, rows, nil
}

// set writes the values of a row to item.
func (n *nestedForm[C]) set(item *C, row nestedRow) {
	v := reflect.ValueOf(item).Elem()
	for j, ff := range n.inputs() {
		v.FieldByIndex(ff.field.Index).Set(row.values[j])
	}
}

// save writes the rows of a HasMany: it changes the rows with an ID, adds the
// new ones, and deletes the stored rows that the request left out.
func (n *nestedForm[C]) save(ctx context.Context, parent reflect.Value, rows []nestedRow) error {
	stored := map[string]*C{}
	items := n.stored(parent)
	for i := range items {
		stored[valueText(reflect.ValueOf(items[i]).FieldByName("ID"))] = &items[i]
	}
	owner, err := ownerKey(parent.Elem().FieldByIndex(n.localKey.Index), n.foreignKey)
	if err != nil {
		return err
	}

	for _, row := range rows {
		if row.key == "" {
			var item C
			n.set(&item, row)
			reflect.ValueOf(&item).Elem().FieldByIndex(n.foreignKey.Index).Set(owner)
			if err := own(ctx, &item, true); err != nil {
				return err
			}
			if err := model.Create(ctx, &item); err != nil {
				return err
			}
			continue
		}
		item, ok := stored[row.key]
		if !ok {
			return Refuse("Nothing was saved, because a row of the " + strings.ToLower(headline(n.path.relation)) + " was deleted meanwhile. Reload the page.")
		}
		delete(stored, row.key)
		values := db.Values{}
		for j, ff := range n.inputs() {
			values[ff.field.Column] = row.values[j].Interface()
		}
		if err := model.Update(ctx, item, values); err != nil {
			return err
		}
		if err := own(ctx, item, false); err != nil {
			return err
		}
	}
	for _, item := range stored {
		if err := model.Delete(ctx, item); err != nil {
			return err
		}
	}

	return nil
}

func (n *nestedForm[C]) limit(ctx context.Context, parent reflect.Value) {
	if n.mode != "hasmany" {
		return
	}
	rows := parent.Elem().FieldByIndex(n.index)
	reached := slices.DeleteFunc(slices.Clone(rows.Interface().([]C)), func(item C) bool { return !reaches(ctx, &item) })
	rows.Set(reflect.ValueOf(reached))
}

// ownerKey converts the key of the outer row to the type of the foreign key.
func ownerKey(key reflect.Value, foreignKey field) (reflect.Value, error) {
	if key.Kind() == reflect.Pointer {
		if key.IsNil() {
			return reflect.Zero(foreignKey.Type), nil
		}
		key = key.Elem()
	}
	if !key.Type().ConvertibleTo(foreignKey.base()) {
		return reflect.Value{}, fmt.Errorf("super admin: the key %s can't be held by the foreign key %s", key.Type(), foreignKey.Type)
	}

	return foreignKey.wrap(key.Convert(foreignKey.base())), nil
}
