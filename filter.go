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
	notEqualFilter
	notInFilter
	startsFilter
	endsFilter
	dayFilter
	monthFilter
	yearFilter
	timeFilter
	groupFilter
	whereFilter
)

// FilterInput is one filter of the panel.
type FilterInput struct {
	kind    filterKind
	field   field
	title   string
	options func(ctx context.Context) ([]Option, error)
	help    string
	hidden  bool
	// key and where are the name and the query of a Where filter.
	key   string
	where func(q any, value string) any
	// header is whether the filter is in its column's heading, and selector
	// whether it is a row of choices above the list.
	header, selector bool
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

// NotEqual keeps the rows without the value. On a time field it leaves out
// the whole day, in UTC.
func (f *Filter[T]) NotEqual(name string, title ...string) *FilterInput {
	return f.add(notEqualFilter, name, title)
}

// NotIn keeps the rows with none of the values the admin checks. It needs
// Select or SelectFrom.
func (f *Filter[T]) NotIn(name string, title ...string) *FilterInput {
	return f.add(notInFilter, name, title)
}

// StartsWith keeps the rows whose text starts with the value, ignoring case.
func (f *Filter[T]) StartsWith(name string, title ...string) *FilterInput {
	return f.add(startsFilter, name, title)
}

// EndsWith keeps the rows whose text ends with the value, ignoring case.
func (f *Filter[T]) EndsWith(name string, title ...string) *FilterInput {
	return f.add(endsFilter, name, title)
}

// Day keeps the rows of a time or date on a day of the month, from 1 to 31,
// in UTC.
func (f *Filter[T]) Day(name string, title ...string) *FilterInput {
	return f.add(dayFilter, name, title)
}

// Month keeps the rows of a time or date in a month, from 1 to 12, of any
// year, in UTC.
func (f *Filter[T]) Month(name string, title ...string) *FilterInput {
	return f.add(monthFilter, name, title)
}

// Year keeps the rows of a time or date in a year, in UTC.
func (f *Filter[T]) Year(name string, title ...string) *FilterInput {
	return f.add(yearFilter, name, title)
}

// Time keeps the rows of a time at an hour and minute of any day, in UTC.
func (f *Filter[T]) Time(name string, title ...string) *FilterInput {
	return f.add(timeFilter, name, title)
}

// Group lets the admin choose how to compare the value: equal, not equal,
// above, below, and for text, contains, starts with, and ends with.
func (f *Filter[T]) Group(name string, title ...string) *FilterInput {
	return f.add(groupFilter, name, title)
}

// Where adds a text input whose value query applies, when the admin enters
// one. key is its name in the URL:
//
//	f.Where("author", "Author", func(q *model.Builder[models.Post], name string) *model.Builder[models.Post] {
//		return q.WhereHas("author", func(q *db.Query) *db.Query { return q.WhereLike("name", "%"+name+"%", false) })
//	})
func (f *Filter[T]) Where(key, title string, query func(q *model.Builder[T], value string) *model.Builder[T]) *FilterInput {
	in := &FilterInput{kind: whereFilter, key: key, title: title}
	in.where = func(q any, value string) any { return query(q.(*model.Builder[T]), value) }
	if key == "" || slices.ContainsFunc(f.inputs, func(other *FilterInput) bool { return other.name() == key }) {
		f.grid.fail(fmt.Errorf("the filter key %q is empty or used twice", key))
	}
	f.inputs = append(f.inputs, in)

	return in
}

// Help shows a line of text below the filter's input.
func (in *FilterInput) Help(text string) *FilterInput {
	in.help = text

	return in
}

// Hidden leaves the filter out of the panel. It still applies its value from
// the URL, so a link can open the list filtered.
func (in *FilterInput) Hidden() *FilterInput {
	in.hidden = true

	return in
}

// Selector shows the filter's options as a row of choices above the list,
// instead of in the panel. A click on one filters the list at once: In picks
// several, and Equal one. It needs Select or SelectFrom.
//
//	f.In("Status").Select(admin.Choice("draft", "Draft"), admin.Choice("live", "Live")).Selector()
func (in *FilterInput) Selector() *FilterInput {
	in.selector = true

	return in
}

// name is the filter's name in the URL, inside filter[...].
func (in *FilterInput) name() string {
	if in.kind == whereFilter {
		return in.key
	}

	return in.field.Column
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

	if slices.ContainsFunc(f.inputs, func(other *FilterInput) bool {
		return other.kind != whereFilter && other.field.Name == name || other.name() == found.Column
	}) {
		f.grid.fail(fmt.Errorf("the field %q has two filters", name))
	}
	if found.many() {
		f.grid.fail(fmt.Errorf("the field %q holds a list or a map, which a filter can't compare. Use a Scope", name))
	}
	switch {
	case (kind == likeFilter || kind == startsFilter || kind == endsFilter) && found.Kind != textKind:
		f.grid.fail(fmt.Errorf("the filters Like, StartsWith, and EndsWith need a text field, and %q isn't one", name))
	case (kind == betweenFilter || kind == gtFilter || kind == ltFilter) && found.Kind != numberKind && found.Kind != timeKind && found.Kind != dateKind:
		f.grid.fail(fmt.Errorf("the filters Between, Gt, and Lt need a number or a time, and %q isn't one", name))
	case (kind == dayFilter || kind == monthFilter || kind == yearFilter) && found.Kind != timeKind && found.Kind != dateKind:
		f.grid.fail(fmt.Errorf("the filters Day, Month, and Year need a time or a date, and %q isn't one", name))
	case kind == timeFilter && found.Kind != timeKind:
		f.grid.fail(fmt.Errorf("the filter Time needs a time.Time field, and %q isn't one", name))
	case kind == notEqualFilter && found.Kind == boolKind:
		in.Select(Choice(1, "Yes"), Choice(0, "No"))
	}
	f.inputs = append(f.inputs, in)

	return in
}

func (f *Filter[T]) check() error {
	for _, in := range f.inputs {
		if (in.kind == inFilter || in.kind == notInFilter) && in.options == nil {
			return fmt.Errorf("the filters In and NotIn on %q need Select or SelectFrom", in.field.Name)
		}
		if in.selector && (in.options == nil || in.kind != inFilter && in.kind != equalFilter || in.header || in.hidden) {
			return fmt.Errorf("the Selector of %q needs an In or Equal filter with Select or SelectFrom, in the panel", in.field.Name)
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
	Help    string
	// Min and Max limit a number input.
	Min, Max string
	// Operator is the comparison of a group filter, and Operators its
	// choices.
	Operator     string
	OperatorName string
	Operators    []filterOption
	// Header is whether the filter is in the heading of the column with the
	// Go field Field.
	Header bool
	Field  string
	// Choices are the links of a Selector, which are nil for another filter.
	Choices []selectorChoice
}

// selectorChoice is a link of a Selector, which picks or drops a value.
type selectorChoice struct {
	Label    string
	URL      string
	Selected bool
}

type filterOption struct {
	Value    string
	Label    string
	Selected bool
}

func (in filterInput) filled() bool {
	return in.Input != "hidden" && (in.Value != "" || in.From != "" || in.To != "" ||
		in.Input == "checkboxes" && slices.ContainsFunc(in.Options, func(o filterOption) bool { return o.Selected }))
}

// groupOperators are the comparisons of a group filter, by their name in the
// URL.
var groupOperators = []filterOption{
	{Value: "eq", Label: "is"}, {Value: "ne", Label: "is not"}, {Value: "gt", Label: "is above"}, {Value: "lt", Label: "is below"},
	{Value: "contains", Label: "contains"}, {Value: "starts", Label: "starts with"}, {Value: "ends", Label: "ends with"},
}

// groupKinds are the filters that the operators of a group filter apply.
var groupKinds = map[string]filterKind{
	"eq": equalFilter, "ne": notEqualFilter, "gt": gtFilter, "lt": ltFilter,
	"contains": likeFilter, "starts": startsFilter, "ends": endsFilter,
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
	shown, err := in.inputOf(ctx, p)
	if in.selector && err == nil {
		shown.Choices = selectorChoices(shown, p)
	}

	return shown, err
}

func (in *FilterInput) inputOf(ctx context.Context, p params) (filterInput, error) {
	name := "filter[" + in.name() + "]"
	shown := filterInput{Label: in.title, Name: name, Input: "text", Type: "text", Value: p.text(name), Help: in.help, Header: in.header, Field: in.field.Name}
	if in.field.Kind == numberKind {
		shown.Type, shown.Step = "number", step(in.field)
	}
	if in.field.Kind == timeKind || in.field.Kind == dateKind {
		shown.Type = "date"
	}
	switch in.kind {
	case dayFilter:
		shown.Type, shown.Step, shown.Min, shown.Max = "number", "1", "1", "31"
	case monthFilter:
		shown.Type, shown.Step, shown.Min, shown.Max = "number", "1", "1", "12"
	case yearFilter:
		shown.Type, shown.Step, shown.Min, shown.Max = "number", "1", "1", "9999"
	case timeFilter:
		shown.Type = "time"
	case whereFilter:
		shown.Type = "text"
	case groupFilter:
		shown.Input, shown.Name = "group", name+"[value]"
		shown.Value, shown.Operator, shown.OperatorName = p.text(shown.Name), p.text(name+"[op]"), name+"[op]"
		for _, op := range groupOperators {
			if groupKinds[op.Value] >= startsFilter || groupKinds[op.Value] == likeFilter {
				if in.field.Kind != textKind {
					continue
				}
			}
			if (op.Value == "gt" || op.Value == "lt") && in.field.Kind != numberKind && in.field.Kind != timeKind && in.field.Kind != dateKind {
				continue
			}
			op.Selected = op.Value == shown.Operator
			shown.Operators = append(shown.Operators, op)
		}
	}

	selected := []string{shown.Value}
	switch {
	case in.hidden && in.kind != inFilter && in.kind != notInFilter && in.kind != betweenFilter && in.kind != groupFilter:
		shown.Input = "hidden"

		return shown, nil
	case in.kind == betweenFilter:
		shown.Input, shown.Value = "range", ""
		shown.From, shown.To = p.text(name+"[from]"), p.text(name+"[to]")

		return shown, nil
	case in.kind == inFilter || in.kind == notInFilter:
		shown.Input, shown.Name, shown.Value = "checkboxes", name+"[]", ""
		selected = p.texts(shown.Name)
	case in.options != nil && in.kind != groupFilter:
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
	if in.hidden {
		shown.Input = "hidden"
	}

	return shown, nil
}

func applyFilter[T any](q *model.Builder[T], in *FilterInput, shown filterInput, p params, dialect db.Dialect) (*model.Builder[T], error) {
	column := in.field.Column
	kind := in.kind
	if kind == groupFilter {
		if shown.Value == "" {
			return q, nil
		}
		i := slices.IndexFunc(shown.Operators, func(o filterOption) bool { return o.Value == shown.Operator })
		if i < 0 {
			return nil, problem("Choose how to compare.")
		}
		kind = groupKinds[shown.Operator]
	}

	switch kind {
	case whereFilter:
		if shown.Value == "" {
			return q, nil
		}

		return in.where(q, shown.Value).(*model.Builder[T]), nil
	case notInFilter:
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
			// A row without a value has none of them either.
			q = q.WhereGroup(func(q *model.Builder[T]) *model.Builder[T] {
				return q.WhereGroup(func(q *model.Builder[T]) *model.Builder[T] {
					for _, value := range values {
						q = q.WhereNe(column, value)
					}

					return q
				}).OrWhereRaw(quoted[T](dialect, column) + " is null")
			})
		}

		return q, nil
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
	switch kind {
	case likeFilter, startsFilter, endsFilter:
		return q.WhereGroup(func(q *model.Builder[T]) *model.Builder[T] {
			return orWhereMatches(q, dialect, column, shown.Value, kind)
		}), nil
	case dayFilter, monthFilter, yearFilter, timeFilter:
		return wherePart(q, dialect, column, kind, shown.Value)
	}
	value, err := queryValue(dialect, in.field, shown.Value)
	if err != nil {
		return nil, err
	}
	day, isDay := value.(time.Time)
	switch kind {
	case notEqualFilter:
		if isDay {
			return q.WhereGroup(func(q *model.Builder[T]) *model.Builder[T] {
				return q.WhereLt(column, day).OrWhereGe(column, day.AddDate(0, 0, 1)).OrWhereRaw(quoted[T](dialect, column) + " is null")
			}), nil
		}

		return q.WhereGroup(func(q *model.Builder[T]) *model.Builder[T] {
			return q.WhereNe(column, value).OrWhereRaw(quoted[T](dialect, column) + " is null")
		}), nil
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
	return orWhereMatches(q, dialect, column, text, likeFilter)
}

// orWhereMatches adds an OR condition that column contains text, starts with
// it, or ends with it, by the kind of filter.
func orWhereMatches[T any](q *model.Builder[T], dialect db.Dialect, column, text string, kind filterKind) *model.Builder[T] {
	escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(text)
	pattern := "%" + escaped + "%"
	switch kind {
	case startsFilter:
		pattern = escaped + "%"
	case endsFilter:
		pattern = "%" + escaped
	}
	if dialect == db.SQLite {
		// Only SQLite has no escape character unless the query names one.
		return q.OrWhereRaw(dialect.Quote(tableName[T]()+"."+column)+` like ? escape '\'`, pattern)
	}

	return q.OrWhereLike(column, pattern, false)
}

// quoted returns a column of the model's table, quoted for a raw condition.
func quoted[T any](dialect db.Dialect, column string) string {
	return dialect.Quote(tableName[T]() + "." + column)
}

// wherePart keeps the rows whose time or date has a day of the month, a month,
// a year, or an hour and minute, as text gives it.
func wherePart[T any](q *model.Builder[T], dialect db.Dialect, column string, kind filterKind, text string) (*model.Builder[T], error) {
	col := quoted[T](dialect, column)
	if kind == timeFilter {
		at, err := time.Parse("15:04", text)
		if err != nil {
			return nil, problem("Enter a time.")
		}
		switch dialect {
		case db.Postgres:
			return q.WhereRaw("to_char("+col+", 'HH24:MI') = ?", at.Format("15:04")), nil
		case db.MySQL:
			return q.WhereRaw("date_format("+col+", '%H:%i') = ?", at.Format("15:04")), nil
		}

		return q.WhereRaw("strftime('%H:%M', "+col+") = ?", at.Format("15:04")), nil
	}

	limit := map[filterKind]int64{dayFilter: 31, monthFilter: 12, yearFilter: 9999}[kind]
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil || n < 1 || n > limit {
		return nil, problem(fmt.Sprintf("Enter a whole number from 1 to %d.", limit))
	}
	part := map[filterKind][3]string{
		dayFilter:   {"day", "%d", "day"},
		monthFilter: {"month", "%m", "month"},
		yearFilter:  {"year", "%Y", "year"},
	}[kind]
	switch dialect {
	case db.Postgres:
		return q.WhereRaw("extract("+part[0]+" from "+col+") = ?", n), nil
	case db.MySQL:
		return q.WhereRaw(part[2]+"("+col+") = ?", n), nil
	}

	return q.WhereRaw("cast(strftime('"+part[1]+"', "+col+") as integer) = ?", n), nil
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

// selectorChoices returns the links of a Selector: All, and one for each
// option, which adds or removes it, or picks it alone for an Equal filter.
func selectorChoices(shown filterInput, p params) []selectorChoice {
	var picked []string
	for _, o := range shown.Options {
		if o.Selected {
			picked = append(picked, o.Value)
		}
	}
	choices := []selectorChoice{{Label: "All", URL: p.withValues(shown.Name, nil), Selected: len(picked) == 0}}
	for _, o := range shown.Options {
		values := []string{o.Value}
		switch {
		case shown.Input == "checkboxes" && o.Selected:
			values = slices.DeleteFunc(slices.Clone(picked), func(v string) bool { return v == o.Value })
		case shown.Input == "checkboxes":
			values = append(slices.Clone(picked), o.Value)
		case o.Selected:
			values = nil
		}
		choices = append(choices, selectorChoice{Label: o.Label, URL: p.withValues(shown.Name, values), Selected: o.Selected})
	}

	return choices
}

// withValues returns a link to the same list, on its first page, with the
// values of one parameter replaced.
func (p params) withValues(name string, values []string) string {
	link := url.Values{}
	for key, v := range p.Values {
		if key != name && key != "_export" && key != p.prefix+"page" {
			link[key] = v
		}
	}
	if len(values) > 0 {
		link[name] = values
	}

	return "?" + link.Encode()
}
