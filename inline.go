package admin

import (
	"context"
	"fmt"
	"html/template"
	"reflect"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

// Editable lets the admin change the value in the list: a click on it opens an
// input, and Enter saves it. The form must have a field of the same name, whose
// rules check what the admin enters, and the Saving and Saved hooks run as on
// the edit page. The input has the type of the form's input, such as a number
// or a date.
func (c *Column[T]) Editable() *Column[T] { return c.editAs("text", nil) }

// Textarea is Editable with a box of several lines.
func (c *Column[T]) Textarea() *Column[T] { return c.editAs("textarea", nil) }

// Switch shows a bool as a switch, which saves at once when the admin turns it.
func (c *Column[T]) Switch() *Column[T] { return c.editAs("switch", nil) }

// Select shows a menu that saves at once when the admin picks another value.
// Without options, it has the options of the form's field.
func (c *Column[T]) Select(options ...Option) *Column[T] { return c.editAs("select", options) }

// Radio is Editable with one radio button for each option. Without options, it
// has the options of the form's field.
func (c *Column[T]) Radio(options ...Option) *Column[T] { return c.editAs("radio", options) }

// Checkbox is Editable with a checkbox for each option, for a field that holds
// a list. Without options, it has the options of the form's field.
func (c *Column[T]) Checkbox(options ...Option) *Column[T] { return c.editAs("checkbox", options) }

// Orderable shows arrows that move the row up or down the order of a number
// field, such as a position: a move swaps the row's number with that of the
// row before or after it. The list should sort by the field:
//
//	g.Column("Position").Orderable()
//	g.OrderBy("Position")
func (c *Column[T]) Orderable() *Column[T] { return c.editAs("order", nil) }

func (c *Column[T]) editAs(kind string, options []Option) *Column[T] {
	c.edit, c.editOptions = kind, options
	if c.field != nil {
		c.edits = []string{c.field.Name}
	}

	return c
}

// SwitchGroup adds a column with a switch for each of the named bool fields,
// each of which saves at once. title is the column's heading.
//
//	g.SwitchGroup("Flags", "Public", "Featured")
func (g *Grid[T]) SwitchGroup(title string, names ...string) *Column[T] {
	c := &Column[T]{grid: g, name: title, title: title, edit: "switches", edits: names}
	c.display = func(T) any { return nil }
	g.columns = append(g.columns, c)

	return c
}

// linkEdits finds the form's field for each value that a column edits, once
// the grid and the form are built.
func (res *ResourceOf[T]) linkEdits() error {
	for _, c := range res.grid.columns {
		if c.edit == "" {
			continue
		}
		if res.readOnly {
			return fmt.Errorf("the column %q can't be edited, because the resource has no edit pages", c.name)
		}
		if c.path.relation != "" || c.field == nil && c.edit != "switches" {
			return fmt.Errorf("the column %q can't be edited, because it doesn't show a column of the model's own table", c.name)
		}
		if len(c.edits) == 0 {
			return fmt.Errorf("the SwitchGroup %q names no fields", c.name)
		}
		c.route = "admin." + res.routeName() + ".update"
		c.inputs = nil
		if c.edit == "order" {
			if kind := c.field.Type.Kind(); kind < reflect.Int || kind > reflect.Int64 {
				return fmt.Errorf("Orderable needs a whole number field, and %q isn't one", c.name)
			}
			continue
		}
		for _, name := range c.edits {
			ff := res.form.fieldNamed(name)
			if ff == nil {
				return fmt.Errorf("the column %q edits %q, but the form has no field %q to check and save it. Add one", c.name, name, name)
			}
			if err := c.checkEdit(ff); err != nil {
				return err
			}
			c.inputs = append(c.inputs, ff)
		}
	}

	return nil
}

func (c *Column[T]) checkEdit(ff *FormField[T]) error {
	switch {
	case ff.locked(), ff.nest != nil, ff.links != nil, ff.uploads(), ff.confirm, ff.input == "password":
		return fmt.Errorf("the column %q can't edit %q in the list: the form's field is locked, uploads files, holds rows, or is a password", c.name, ff.field.Name)
	case (c.edit == "switch" || c.edit == "switches") && ff.field.Kind != boolKind:
		return fmt.Errorf("Switch and SwitchGroup need a bool field, and %q isn't one", ff.field.Name)
	case c.edit == "checkbox" && !ff.field.many():
		return fmt.Errorf("the Checkbox of %q needs a field that holds a list", c.name)
	case c.edit == "select" || c.edit == "radio" || c.edit == "checkbox":
		if len(c.editOptions) == 0 && ff.options == nil {
			return fmt.Errorf("the column %q needs options: pass them, or give the form's field %q options", c.name, ff.field.Name)
		}
	}

	return nil
}

// fieldNamed returns the form's field for the Go field name, or nil.
func (f *Form[T]) fieldNamed(name string) *FormField[T] {
	for _, ff := range f.fields {
		if ff.field != nil && ff.field.Name == name && ff.shown == nil && !ff.layout {
			return ff
		}
	}

	return nil
}

// gridEdit is a cell that the admin can change in the list.
type gridEdit struct {
	// Kind is "text", "textarea", "switch", "select", "radio", "checkbox",
	// "switches", or "order".
	Kind string
	// Name is the name of the input, and Cell the index of the column.
	Name string
	Cell int
	// Route and ID give the link that saves the change.
	Route string
	ID    any
	// Type is the type of a text input.
	Type    string
	Value   string
	Options []editOption
	// Switches are the switches of a SwitchGroup, or the one of a Switch.
	Switches []editSwitch
	// Shown is what the cell shows, which a click opens for editing.
	Shown gridCell
}

type editOption struct {
	Value, Label string
	Selected     bool
}

type editSwitch struct {
	Name, Label string
	On          bool
}

// editable puts what the cell shows into an editor.
func (c *Column[T]) editable(ctx context.Context, item T, shown gridCell) gridCell {
	edit := &gridEdit{Kind: c.edit, Cell: slices.Index(c.grid.columns, c), Route: c.route, ID: idOf(item), Shown: shown}
	if c.edit == "order" {
		edit.Name = c.field.Column

		return gridCell{Edit: edit, full: shown.plain()}
	}
	if c.edit == "switches" {
		for _, ff := range c.inputs {
			edit.Switches = append(edit.Switches, editSwitch{Name: ff.name, Label: ff.label, On: slices.Equal(ff.currentTexts(&item), []string{"1"})})
		}

		return gridCell{Edit: edit, full: shown.plain()}
	}

	ff := c.inputs[0]
	edit.Name = ff.name
	values := ff.currentTexts(&item)
	switch c.edit {
	case "switch":
		edit.Switches = []editSwitch{{Name: ff.name, Label: c.title, On: slices.Equal(values, []string{"1"})}}
	case "text", "textarea":
		edit.Type = editType(ff)
		if len(values) > 0 {
			edit.Value = values[0]
			if edit.Type == "date" && len(edit.Value) > 10 {
				edit.Value = edit.Value[:10]
			}
		}
	default:
		options := c.editOptions
		if len(options) == 0 {
			loaded, err := ff.choicesFor(ctx, &item)
			if err != nil {
				return gridCell{Text: "The options didn't load."}
			}
			options = loaded
		}
		for _, option := range options {
			value := valueText(reflect.ValueOf(option.Value))
			edit.Options = append(edit.Options, editOption{Value: value, Label: option.Label, Selected: slices.Contains(values, value)})
		}
		if len(values) > 0 {
			edit.Value = values[0]
		}
	}

	return gridCell{Edit: edit, full: shown.plain()}
}

// editType is the type of the input that edits ff's value in the list.
func editType(ff interface{ inputType() string }) string {
	switch t := ff.inputType(); t {
	case "number", "email", "url", "tel", "date", "datetime-local", "time", "month", "color":
		return t
	}

	return "text"
}

func (ff *FormField[T]) inputType() string { return formField{Input: ff.input}.InputType() }

// inline saves one value that a cell of the list changed, and answers with the
// cell as it now shows.
func (res *ResourceOf[T]) inline(r *web.Request, item *T) *web.Response {
	var in struct {
		Name string `json:"_inline"`
		Cell int    `json:"_cell"`
	}
	if err := r.BindInto(&in); err != nil {
		return web.Fail(err)
	}
	if in.Cell < 0 || in.Cell >= len(res.grid.columns) {
		return web.Invalid("_inline", "This value can't be changed in the list.")
	}
	c := res.grid.columns[in.Cell]
	if c.edit == "order" && in.Name == c.field.Column {
		return res.move(r, item, c)
	}
	i := slices.IndexFunc(c.inputs, func(ff *FormField[T]) bool { return ff.name == in.Name })
	if i < 0 {
		return web.Invalid("_inline", "This value can't be changed in the list.")
	}

	submitted, err := res.form.read(r, item, c.inputs[i])
	if err != nil {
		return web.Fail(err)
	}
	if err := res.form.save(r, item, submitted, false); err != nil {
		return saveFailed(r, err)
	}
	if len(res.grid.relation) > 0 {
		if err := model.Load(r, item, res.grid.relation...); err != nil {
			return web.Fail(err)
		}
	}
	cell, err := render(r, "partials.cell", c.cell(r, *item))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"cell": template.HTML(cell), "message": res.title + " saved."})
}

// move swaps the row's number with that of the row before or after it, as
// _move says, and answers that the list must load again.
func (res *ResourceOf[T]) move(r *web.Request, item *T, c *Column[T]) *web.Response {
	var in struct {
		Move string `json:"_move"`
	}
	if err := r.ValidateInto(&in, rule.Field(&in.Move, rule.Required, rule.In("up", "down"))); err != nil {
		return web.Fail(err)
	}
	column := c.field.Column
	current := reflect.ValueOf(item).Elem().FieldByIndex(c.field.Index).Int()
	query := Owned(r, model.Query[T]()).WhereGt(column, current).OrderBy(column)
	if in.Move == "up" {
		query = Owned(r, model.Query[T]()).WhereLt(column, current).OrderByDesc(column)
	}
	err := db.Transaction(r, func(ctx context.Context) error {
		other, err := query.OrderBy(res.grid.idColumn).First(ctx)
		if db.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		next := reflect.ValueOf(other).FieldByIndex(c.field.Index).Int()
		if err := model.Update(ctx, item, db.Values{column: next}); err != nil {
			return err
		}

		return model.Update(ctx, &other, db.Values{column: current})
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{"reload": true, "message": res.title + " moved."})
}
