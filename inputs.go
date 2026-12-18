package admin

import (
	"cmp"
	"fmt"
	"html/template"
	"reflect"
	"slices"
	"strconv"
)

// URL adds an input for a web address that starts with http:// or https://.
func (f *Form[T]) URL(name string, title ...string) *FormField[T] {
	return f.add("url", name, title, textKind)
}

// IP adds an input for an IPv4 or IPv6 address.
func (f *Form[T]) IP(name string, title ...string) *FormField[T] {
	return f.add("ip", name, title, textKind)
}

// Phone adds an input for a phone number: digits, which may be grouped with
// spaces, dashes, dots, or brackets, after an optional +.
func (f *Form[T]) Phone(name string, title ...string) *FormField[T] {
	return f.add("phone", name, title, textKind)
}

// Color adds a color picker beside a text input, for a hex color such as
// #3b82f6.
func (f *Form[T]) Color(name string, title ...string) *FormField[T] {
	return f.add("color", name, title, textKind)
}

// Time adds an input for a time of the day, stored as text such as "14:30" or
// "14:30:15".
func (f *Form[T]) Time(name string, title ...string) *FormField[T] {
	return f.add("time", name, title, textKind)
}

// Month adds an input for a month, stored as text such as "2026-12".
func (f *Form[T]) Month(name string, title ...string) *FormField[T] {
	return f.add("month", name, title, textKind)
}

// Year adds an input for a year from 1 to 9999. A text field stores it with
// four digits, such as "2026".
func (f *Form[T]) Year(name string, title ...string) *FormField[T] {
	ff := f.add("year", name, title, textKind, numberKind)
	if ff.field != nil && ff.field.Kind == numberKind && !ff.field.whole() {
		f.fail(fmt.Errorf("Year needs a text or whole number field, and %q holds decimals", name))
	}

	return ff
}

// Currency adds a number input with a currency symbol before it, "$" unless
// Symbol chooses another.
func (f *Form[T]) Currency(name string, title ...string) *FormField[T] {
	ff := f.add("number", name, title, numberKind)
	ff.prepend = "$"

	return ff
}

// Rate adds a number input for a percentage, with % after it.
func (f *Form[T]) Rate(name string, title ...string) *FormField[T] {
	ff := f.add("number", name, title, numberKind)
	ff.append = "%"

	return ff
}

// Slider adds a slider for a number, from 0 to 100 unless Range sets other
// limits. A slider always holds a value, so it can't be left empty.
func (f *Form[T]) Slider(name string, title ...string) *FormField[T] {
	ff := f.add("slider", name, title, numberKind)
	low, high := 0.0, 100.0
	ff.low, ff.high = &low, &high

	return ff
}

// Icon adds an icon picker, which stores an icon class such as "icon-user".
func (f *Form[T]) Icon(name string, title ...string) *FormField[T] {
	return f.add("icon", name, title, textKind)
}

// Timezone adds a list of the IANA time zones, such as "Asia/Dhaka", for a text
// field.
func (f *Form[T]) Timezone(name string, title ...string) *FormField[T] {
	ff := f.add("select", name, title, textKind)
	options := make([]Option, len(timezones))
	for i, zone := range timezones {
		options[i] = Choice(zone, zone)
	}

	return ff.Options(options...)
}

// Listbox adds a list of boxes with a filter, to choose several values of a
// db.JSON field of a slice. It suits long lists better than Checkbox. It needs
// Options or OptionsFrom.
func (f *Form[T]) Listbox(name string, title ...string) *FormField[T] {
	return f.add("listbox", name, title, listKind)
}

// Tags adds an input where the admin types values of a db.JSON field of a
// slice, each ended with Enter or a comma. Repeated values are kept once.
// Options suggest values, but don't limit them.
func (f *Form[T]) Tags(name string, title ...string) *FormField[T] {
	return f.add("tags", name, title, listKind)
}

// List adds one input for each item of a db.JSON field of a slice, with
// buttons that add and remove items. Empty inputs are left out.
func (f *Form[T]) List(name string, title ...string) *FormField[T] {
	return f.add("list", name, title, listKind)
}

// KeyValue adds a key and a value input for each entry of a
// db.JSON[map[string]string] field, with buttons that add and remove entries.
// A key may appear once.
func (f *Form[T]) KeyValue(name string, title ...string) *FormField[T] {
	return f.add("keyvalue", name, title, mapKind)
}

// MultipleFile adds an upload for several files, for a db.JSON[[]string] field
// that holds their paths. Each stored file can be removed on the edit page, and
// Rules apply to each file.
func (f *Form[T]) MultipleFile(name string, title ...string) *FormField[T] {
	ff := f.addFiles("files", name, title)
	ff.directory = "files"

	return ff
}

// MultipleImage adds an upload for several images. It works as MultipleFile
// does.
func (f *Form[T]) MultipleImage(name string, title ...string) *FormField[T] {
	ff := f.addFiles("images", name, title)
	ff.directory = "images"

	return ff
}

func (f *Form[T]) addFiles(input, name string, title []string) *FormField[T] {
	ff := f.add(input, name, title, listKind)
	if ff.field != nil {
		if elem, _ := listElem(ff.field.base()); elem.Kind() != reflect.String {
			f.fail(fmt.Errorf("the field %q holds a list of %s, and the paths of files need strings", name, elem))
		}
	}

	return ff
}

// DateRange adds two date inputs in one row, for the start and the end of a
// period. The end can't be before the start. The returned field is the start:
// Required and Optional change both, and other methods only the start.
func (f *Form[T]) DateRange(start, end string, title ...string) *FormField[T] {
	return f.between("date", start, end, title, dateKind, timeKind)
}

// DatetimeRange adds two inputs for a day and a time, in UTC, as DateRange
// does.
func (f *Form[T]) DatetimeRange(start, end string, title ...string) *FormField[T] {
	return f.between("datetime", start, end, title, timeKind)
}

// TimeRange adds two inputs for a time of the day, as DateRange does, for text
// fields such as those of Time.
func (f *Form[T]) TimeRange(start, end string, title ...string) *FormField[T] {
	return f.between("time", start, end, title, textKind)
}

func (f *Form[T]) between(input, start, end string, title []string, kinds ...fieldKind) *FormField[T] {
	first := f.add(input, start, nil, kinds...)
	last := f.add(input, end, nil, kinds...)
	if first.field == nil || last.field == nil {
		return first
	}
	if first.field.Kind != last.field.Kind {
		f.fail(fmt.Errorf("the range of %q and %q needs two fields of one kind", start, end))
	}
	first.end, last.grouped = last, true
	first.span = first.label + " – " + last.label
	if len(title) > 0 {
		first.span = title[0]
	}

	return first
}

// Divider adds a line between fields, with an optional title.
func (f *Form[T]) Divider(title ...string) {
	item := &FormField[T]{form: f, input: "divider", layout: true}
	if len(title) > 0 {
		item.label = title[0]
	}
	f.fields = append(f.fields, item)
}

// HTML adds content of the application's own between fields, with an optional
// title beside it. The content is shown as it is, so never build it from input.
func (f *Form[T]) HTML(content template.HTML, title ...string) {
	item := &FormField[T]{form: f, input: "html", layout: true, html: content}
	if len(title) > 0 {
		item.label = title[0]
	}
	f.fields = append(f.fields, item)
}

// Fieldset groups the fields that build adds under a title, in a box that the
// admin can close and open:
//
//	f.Fieldset("Shipping", func(f *admin.Form[models.Order]) {
//		f.Text("Street")
//		f.Text("City")
//	}).Collapsed()
func (f *Form[T]) Fieldset(title string, build func(f *Form[T])) *FormField[T] {
	return f.group("fieldset", title, build)
}

// Collapsed starts a Fieldset closed. It opens when one of its fields has an
// error.
func (ff *FormField[T]) Collapsed() *FormField[T] {
	if ff.input != "fieldset" {
		ff.form.fail(fmt.Errorf("the field %q isn't a Fieldset, so it can't be Collapsed", ff.name))
	}
	ff.collapsed = true

	return ff
}

// Buttons shows the options of a Radio or a Checkbox list as a row of buttons.
func (ff *FormField[T]) Buttons() *FormField[T] { return ff.styled("buttons", "Buttons") }

// Cards shows the options of a Radio or a Checkbox list as cards.
func (ff *FormField[T]) Cards() *FormField[T] { return ff.styled("cards", "Cards") }

func (ff *FormField[T]) styled(style, method string) *FormField[T] {
	if ff.input != "radio" && ff.input != "checkboxes" {
		ff.form.fail(fmt.Errorf("the field %q isn't a Radio or a Checkbox list, so it has no %s", ff.name, method))
	}
	ff.style = style

	return ff
}

// Prepend shows a short text, such as a unit, before the input.
func (ff *FormField[T]) Prepend(text string) *FormField[T] {
	ff.checkAddon("Prepend")
	ff.prepend = text

	return ff
}

// Append shows a short text, such as a unit, after the input.
func (ff *FormField[T]) Append(text string) *FormField[T] {
	ff.checkAddon("Append")
	ff.append = text

	return ff
}

// Symbol sets the currency symbol of a Currency field. It is the same as
// Prepend.
func (ff *FormField[T]) Symbol(symbol string) *FormField[T] { return ff.Prepend(symbol) }

func (ff *FormField[T]) checkAddon(method string) {
	switch ff.input {
	case "text", "email", "url", "ip", "phone", "number", "year":
	default:
		ff.form.fail(fmt.Errorf("the field %q can't %s a text, because it isn't a one-line text or number input", ff.name, method))
	}
}

// Range limits a number input or a Slider to the values from low to high.
func (ff *FormField[T]) Range(low, high float64) *FormField[T] {
	ff.checkNumber("Range")
	ff.low, ff.high = &low, &high

	return ff
}

// Step sets how much a number input or a Slider changes with each step.
func (ff *FormField[T]) Step(step float64) *FormField[T] {
	ff.checkNumber("Step")
	if step <= 0 {
		ff.form.fail(fmt.Errorf("the field %q needs a Step above 0", ff.name))
	}
	ff.stepSize = &step

	return ff
}

func (ff *FormField[T]) checkNumber(method string) {
	if ff.input != "number" && ff.input != "slider" {
		ff.form.fail(fmt.Errorf("the field %q isn't a number input or a Slider, so it has no %s", ff.name, method))
	}
}

// numberText returns a limit as an attribute of an input, or "" without one.
func numberText(n *float64) string {
	if n == nil {
		return ""
	}

	return strconv.FormatFloat(*n, 'f', -1, 64)
}

// Readonly shows the field's value without letting the admin change it. A
// request can't change it either. On the create page the field writes its
// Default, if it has one.
func (ff *FormField[T]) Readonly() *FormField[T] {
	ff.checkLockable("Readonly")
	ff.readonly = true

	return ff
}

// Disable shows the field's value without letting the admin change it, and
// the field writes nothing, not even its Default.
func (ff *FormField[T]) Disable() *FormField[T] {
	ff.checkLockable("Disable")
	ff.disabled = true

	return ff
}

func (ff *FormField[T]) checkLockable(method string) {
	if ff.layout || ff.shown != nil || ff.links != nil || ff.nest != nil {
		ff.form.fail(fmt.Errorf("the item %q can't be %s: only an input of a field can", cmp.Or(ff.name, ff.label), method))
	}
}

func (ff *FormField[T]) locked() bool { return ff.readonly || ff.disabled }

// initialValue converts a Default to the type of the field.
func initialValue(f field, initial any) (reflect.Value, error) {
	v := reflect.ValueOf(initial)
	if v.Type().ConvertibleTo(f.base()) && v.Kind() != reflect.Slice {
		return f.wrap(v.Convert(f.base())), nil
	}
	switch texts := formValue(v).(type) {
	case []string:
		return choiceValue(f, texts)
	case string:
		return choiceValue(f, []string{texts})
	}

	return reflect.Value{}, fmt.Errorf("super admin: the Default of %q isn't a %s", f.Name, f.Type)
}

// Tab puts the fields that build adds on a tab. Tabs that follow each other
// form one set, and the page opens the first tab with an error, or else the
// first tab:
//
//	f.Tab("Profile", func(f *admin.Form[models.User]) { f.Text("Name") })
//	f.Tab("Address", func(f *admin.Form[models.User]) { f.Text("City") })
func (f *Form[T]) Tab(title string, build func(f *Form[T])) *FormField[T] {
	return f.group("tab", title, build)
}

// Row shows the fields that build adds side by side, from two to four, with
// their labels above them.
func (f *Form[T]) Row(build func(f *Form[T])) *FormField[T] {
	row := f.group("row", "", build)
	if n := len(row.members); n < 2 || n > 4 {
		f.fail(fmt.Errorf("a Row has %d fields, and it needs two to four", n))
	}

	return row
}

// group adds a layout item with the items that build adds.
func (f *Form[T]) group(input, title string, build func(f *Form[T])) *FormField[T] {
	set := &FormField[T]{form: f, label: title, input: input, layout: true}
	f.fields = append(f.fields, set)
	from := len(f.fields)
	build(f)
	for _, ff := range f.fields[from:] {
		if !ff.grouped {
			ff.grouped = true
			set.members = append(set.members, ff)
		}
	}
	if len(set.members) == 0 {
		f.fail(fmt.Errorf("the %s %q has no fields", input, title))
	}

	return set
}

// condition is a value that a field must have for another field to count.
type condition[T any] struct {
	trigger *FormField[T]
	text    string
}

// When shows the fields that build adds only while the field has the value,
// such as one choice of a Select or Radio, or true for a Checkbox or Switch.
// While it has another value, a request neither checks nor writes them, so the
// row keeps what they held:
//
//	f.Radio("Kind").Options(admin.Choice("person", "Person"), admin.Choice("company", "Company")).
//		When("company", func(f *admin.Form[models.Customer]) {
//			f.Text("CompanyName")
//		})
//
// When returns the field, so it can be called again for another value.
func (ff *FormField[T]) When(value any, build func(f *Form[T])) *FormField[T] {
	f := ff.form
	if ff.layout || ff.shown != nil || ff.nest != nil || ff.field == nil && ff.links == nil {
		f.fail(fmt.Errorf("the item %q has no value, so it can't have When", cmp.Or(ff.name, ff.label)))
		return ff
	}
	text := valueText(reflect.ValueOf(value))
	when := f.group("when", "", build)
	when.trigger, when.whenText = ff, text
	for _, member := range f.fields[slices.Index(f.fields, when)+1:] {
		member.conditions = append(member.conditions, condition[T]{ff, text})
	}

	return ff
}
