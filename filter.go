package admin

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/numeric"
	"go.laravel.com/web"
)

// Option is one choice of a select or a set of checkboxes.
type Option struct {
	Value any
	Label string
}

// Choice returns an Option. Choices keep the order they are given in:
//
//	f.Equal("Status").Select(admin.Choice("draft", "Draft"), admin.Choice("live", "Live"))
func Choice(value any, label string) Option { return Option{Value: value, Label: label} }

// Filter describes a Grid's filter panel and its scopes. The filters name Go
// fields of the model, and each field can have one. title is the filter's
// label. Without it, the label comes from the field's name.
type Filter[T any] struct {
	grid   *Grid[T]
	inputs []*FilterInput
	scopes []scope[T]
}

type scope[T any] struct {
	key   string
	label string
	query func(*model.Builder[T]) *model.Builder[T]
}

type filterKind int

const (
	likeFilter filterKind = iota
	equalFilter
	inFilter
	betweenFilter
	gtFilter
	ltFilter
)

// FilterInput is one filter of the panel.
type FilterInput struct {
	kind    filterKind
	field   field
	title   string
	options func(ctx context.Context) ([]Option, error)
}

// Like keeps the rows whose text contains the value, ignoring case.
func (f *Filter[T]) Like(name string, title ...string) *FilterInput {
	return f.add(likeFilter, name, title)
}

// Equal keeps the rows with the value. A boolean field offers Yes and No, and
// a time field matches the whole day, in UTC.
func (f *Filter[T]) Equal(name string, title ...string) *FilterInput {
	return f.add(equalFilter, name, title)
}

// In keeps the rows with one of the values the admin checks. It needs Select
// or SelectFrom.
func (f *Filter[T]) In(name string, title ...string) *FilterInput {
	return f.add(inFilter, name, title)
}

// Between keeps the rows from one value up to and including another. Either
// may be left empty. On a time field it is a range of days, in UTC.
func (f *Filter[T]) Between(name string, title ...string) *FilterInput {
	return f.add(betweenFilter, name, title)
}

// Gt keeps the rows above the value, or after the day.
func (f *Filter[T]) Gt(name string, title ...string) *FilterInput {
	return f.add(gtFilter, name, title)
}

// Lt keeps the rows below the value, or before the day.
func (f *Filter[T]) Lt(name string, title ...string) *FilterInput {
	return f.add(ltFilter, name, title)
}

// Scope adds a tab above the table that shows only the rows of a query. key
// is its name in the URL.
func (f *Filter[T]) Scope(key, label string, query func(q *model.Builder[T]) *model.Builder[T]) {
	if key == "" || slices.ContainsFunc(f.scopes, func(s scope[T]) bool { return s.key == key }) {
		f.grid.fail(fmt.Errorf("the scope key %q is empty or used twice", key))
	}
	f.scopes = append(f.scopes, scope[T]{key, label, query})
}

// Select turns the filter's input into a list of choices.
func (in *FilterInput) Select(options ...Option) *FilterInput {
	in.options = func(context.Context) ([]Option, error) { return options, nil }

	return in
}

// SelectFrom loads the choices for each request, such as from another table.
func (in *FilterInput) SelectFrom(options func(ctx context.Context) ([]Option, error)) *FilterInput {
	in.options = options

	return in
}

func (f *Filter[T]) add(kind filterKind, name string, title []string) *FilterInput {
	in := &FilterInput{kind: kind}
	// A misspelled name is recorded, and the filter isn't added.
	found, ok := f.grid.field(name)
	if !ok {
		return in
	}
	in.field, in.title = found, found.Label
	if len(title) > 0 {
		in.title = title[0]
	}
	if found.Kind == boolKind && kind == equalFilter {
		in.Select(Choice(1, "Yes"), Choice(0, "No"))
	}

	if slices.ContainsFunc(f.inputs, func(other *FilterInput) bool { return other.field.Name == name }) {
		f.grid.fail(fmt.Errorf("the field %q has two filters", name))
	}
	if found.Kind == listKind {
		f.grid.fail(fmt.Errorf("the field %q holds a list, which a filter can't compare. Use a Scope", name))
	}
	if kind == likeFilter && found.Kind != textKind {
		f.grid.fail(fmt.Errorf("the filter Like needs a text field, and %q isn't one", name))
	}
	if kind >= betweenFilter && found.Kind != numberKind && found.Kind != timeKind && found.Kind != dateKind {
		f.grid.fail(fmt.Errorf("the filters Between, Gt, and Lt need a number or a time, and %q isn't one", name))
	}
	f.inputs = append(f.inputs, in)

	return in
}

func (f *Filter[T]) check() error {
	for _, in := range f.inputs {
		if in.kind == inFilter && in.options == nil {
			return fmt.Errorf("the filter In on %q needs Select or SelectFrom", in.field.Name)
		}
	}

	return nil
}

// filterInput is one filter as the view shows it.
type filterInput struct {
	Label string
	Name  string
	// Input is text, number, date, select, checkboxes, or range.
	Input string
	// Type and Step are the HTML input's.
	Type    string
	Step    string
	Value   string
	From    string
	To      string
	Options []filterOption
	Error   string
}

type filterOption struct {
	Value    string
	Label    string
	Selected bool
}

func (in filterInput) filled() bool {
	return in.Value != "" || in.From != "" || in.To != "" ||
		in.Input == "checkboxes" && slices.ContainsFunc(in.Options, func(o filterOption) bool { return o.Selected })
}

func (f *Filter[T]) apply(r *web.Request, l *listing[T], dialect db.Dialect) error {
	for _, s := range f.scopes {
		if s.key == l.params.get("_scope") {
			l.query = l.query.Scope(s.query)
		}
	}
	for _, in := range f.inputs {
		shown, err := in.shown(r, l.params)
		if err != nil {
			return err
		}
		q, err := applyFilter(l.query, in, shown, l.params, dialect)
		if err != nil {
			shown.Error = err.Error()
			l.invalid = true
		} else {
			l.query = q
		}
		l.filters = append(l.filters, shown)
	}
	if l.invalid {
		l.query = l.query.WhereRaw("1 = 0")
	}

	return nil
}

// shown reads the filter's values from the URL: filter[title],
// filter[price][from], or filter[status][].
func (in *FilterInput) shown(ctx context.Context, p params) (filterInput, error) {
	name := "filter[" + in.field.Column + "]"
	shown := filterInput{Label: in.title, Name: name, Input: "text", Type: "text", Value: p.text(name)}
	if in.field.Kind == numberKind {
		shown.Type, shown.Step = "number", step(in.field)
	}
	if in.field.Kind == timeKind || in.field.Kind == dateKind {
		shown.Type = "date"
	}

	selected := []string{shown.Value}
	switch {
	case in.kind == betweenFilter:
		shown.Input, shown.Value = "range", ""
		shown.From, shown.To = p.text(name+"[from]"), p.text(name+"[to]")

		return shown, nil
	case in.kind == inFilter:
		shown.Input, shown.Name, shown.Value = "checkboxes", name+"[]", ""
		selected = p.texts(shown.Name)
	case in.options != nil:
		shown.Input = "select"
	default:
		return shown, nil
	}

	options, err := in.options(ctx)
	if err != nil {
		return shown, err
	}
	for _, o := range options {
		value := valueText(reflect.ValueOf(o.Value))
		shown.Options = append(shown.Options, filterOption{Value: value, Label: o.Label, Selected: slices.Contains(selected, value)})
	}

	return shown, nil
}

func applyFilter[T any](q *model.Builder[T], in *FilterInput, shown filterInput, p params, dialect db.Dialect) (*model.Builder[T], error) {
	column := in.field.Column

	switch in.kind {
	case inFilter:
		var values []any
		for _, text := range p.texts(shown.Name) {
			if text == "" {
				continue
			}
			value, err := queryValue(dialect, in.field, text)
			if err != nil {
				return nil, err
			}
			values = append(values, value)
		}
		if len(values) > 0 {
			q = whereAny(q, column, values)
		}

		return q, nil
	case betweenFilter:
		if shown.From != "" {
			from, err := queryValue(dialect, in.field, shown.From)
			if err != nil {
				return nil, err
			}
			q = q.WhereGe(column, from)
		}
		if shown.To != "" {
			to, err := queryValue(dialect, in.field, shown.To)
			if err != nil {
				return nil, err
			}
			if day, ok := to.(time.Time); ok {
				return q.WhereLt(column, day.AddDate(0, 0, 1)), nil
			}
			q = q.WhereLe(column, to)
		}

		return q, nil
	}

	if shown.Value == "" {
		return q, nil
	}
	if in.kind == likeFilter {
		return q.WhereGroup(func(q *model.Builder[T]) *model.Builder[T] {
			return orWhereContains(q, dialect, column, shown.Value)
		}), nil
	}
	value, err := queryValue(dialect, in.field, shown.Value)
	if err != nil {
		return nil, err
	}
	day, isDay := value.(time.Time)
	switch in.kind {
	case gtFilter:
		if isDay {
			return q.WhereGe(column, day.AddDate(0, 0, 1)), nil
		}

		return q.WhereGt(column, value), nil
	case ltFilter:
		return q.WhereLt(column, value), nil
	}
	if isDay {
		return q.WhereGe(column, day).WhereLt(column, day.AddDate(0, 0, 1)), nil
	}

	return q.WhereEq(column, value), nil
}

// orWhereContains adds an OR condition that column contains text, ignoring
// case. The characters %, _, and \ in text stand for themselves.
func orWhereContains[T any](q *model.Builder[T], dialect db.Dialect, column, text string) *model.Builder[T] {
	pattern := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(text) + "%"
	if dialect == db.SQLite {
		// Only SQLite has no escape character unless the query names one.
		return q.OrWhereRaw(dialect.Quote(tableName[T]()+"."+column)+` like ? escape '\'`, pattern)
	}

	return q.OrWhereLike(column, pattern, false)
}

// whereAny keeps the rows whose column equals one of the values. WhereIn can't
// take the expressions that queryValue returns.
func whereAny[T any](q *model.Builder[T], column string, values []any) *model.Builder[T] {
	return q.WhereGroup(func(q *model.Builder[T]) *model.Builder[T] {
		q = q.WhereRaw("1 = 0")
		for _, value := range values {
			q = q.OrWhereEq(column, value)
		}

		return q
	})
}

// queryValue is parseText for a value to compare with a column. PostgreSQL
// fails when a number doesn't fit the column's type, such as 99999999999 for
// an integer, unless the query casts the number to a wider type.
func queryValue(dialect db.Dialect, f field, text string) (any, error) {
	value, err := parseText(f, text)
	if n, ok := value.(int64); ok && dialect == db.Postgres {
		return db.Raw("cast(? as bigint)", n), nil
	}

	return value, err
}

// tableName returns the table of model T by the framework's rule.
func tableName[T any]() string { return tableNameOf(reflect.TypeFor[T]()) }

func tableNameOf(t reflect.Type) string {
	if named, ok := reflect.New(t).Interface().(interface{ TableName() string }); ok {
		return named.TableName()
	}

	return db.TableName(t.Name())
}

// problem is a message for the admin about a value they entered.
type problem string

func (p problem) Error() string { return string(p) }

// parseText reads a value of the field's type from a URL or a form, as a type
// the database accepts. A time is the start of a day, in UTC.
func parseText(f field, text string) (any, error) {
	t := f.base()
	switch t {
	case uuidType:
		id, err := uuid.Parse(text)
		if err != nil {
			return nil, problem("Enter a UUID.")
		}

		return id, nil
	case decimalType:
		n, err := numeric.Parse(text)
		if err != nil {
			return nil, problem("Enter a number.")
		}

		return n, nil
	case timeType, dateType:
		day, err := time.Parse(time.DateOnly, text)
		// PostgreSQL and MySQL have no year 0.
		if err != nil || day.Year() < 1 {
			return nil, problem("Enter a date.")
		}
		if t == dateType {
			return date.Of(day), nil
		}

		return day, nil
	}

	switch kind := t.Kind(); {
	case kind == reflect.String:
		return text, nil
	case kind == reflect.Bool:
		if text != "1" && text != "0" {
			return nil, problem("Choose Yes or No.")
		}

		return text == "1", nil
	case kind >= reflect.Int && kind <= reflect.Int64:
		n, err := strconv.ParseInt(text, 10, t.Bits())
		if err != nil {
			return nil, problem("Enter a whole number.")
		}

		return n, nil
	case kind >= reflect.Uint && kind <= reflect.Uint64:
		// Databases have no unsigned 64-bit parameters.
		n, err := strconv.ParseUint(text, 10, min(t.Bits(), 63))
		if err != nil {
			return nil, problem("Enter a whole number, 0 or higher.")
		}

		return int64(n), nil
	default:
		n, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, problem("Enter a number.")
		}

		return n, nil
	}
}

// params are the parameters of the list's URL. prefix starts the names of the
// parameters of a related table, since a page can have several.
type params struct {
	url.Values
	prefix string
}

// get returns one of the list's own parameters.
func (p params) get(name string) string { return p.Get(p.prefix + name) }

// text returns a parameter without the spaces around it and without the bytes
// that PostgreSQL refuses in text.
func (p params) text(name string) string {
	return cleanText(p.get(name))
}

// texts returns every value of a parameter such as ids[], cleaned as text does.
func (p params) texts(name string) []string {
	texts := make([]string, len(p.Values[name]))
	for i, value := range p.Values[name] {
		texts[i] = cleanText(value)
	}

	return texts
}

func cleanText(text string) string {
	return strings.TrimSpace(strings.ReplaceAll(strings.ToValidUTF8(text, ""), "\x00", ""))
}

// url returns a link to the same list with one parameter changed, on the
// first page, unless the change is an export of the page.
func (p params) url(name, value string) string {
	name = p.prefix + name
	page := p.prefix + "page"
	values := url.Values{}
	for key, v := range p.Values {
		if key != name && key != "_export" && (key != page || value == "page") {
			values[key] = v
		}
	}
	if value != "" {
		values.Set(name, value)
	}

	return "?" + values.Encode()
}

// only returns a link to the same list with no other parameters than these.
func (p params) only(names ...string) string {
	values := url.Values{}
	for _, name := range names {
		if value := p.Get(name); value != "" {
			values.Set(name, value)
		}
	}

	return "?" + values.Encode()
}
