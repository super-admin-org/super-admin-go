package admin

import (
	"encoding"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/numeric"
	"go.laravel.com/str"
)

// field describes one column of a model, read from its struct field.
type field struct {
	Name   string
	Column string
	Label  string
	Kind   fieldKind
	// Input is the form input the panel chooses for the field, or "" when it
	// can't choose one.
	Input    string
	Type     reflect.Type
	Index    []int
	Nullable bool
	// Secret is whether the model keeps the field out of its JSON, or the
	// field is a password. Lists and forms show it only when asked by name.
	Secret bool
	// Defaulted is whether the database fills in the column when its value is
	// zero, from the tag db:",default".
	Defaulted bool
}

// fieldKind is what a field holds, whatever its Go type.
type fieldKind int

const (
	textKind fieldKind = iota
	numberKind
	boolKind
	timeKind
	dateKind
	uuidKind
	// listKind is a db.JSON of a slice, such as db.JSON[[]string].
	listKind
	// mapKind is a db.JSON[map[string]string].
	mapKind
	// nestedKind is a db.JSON of a struct or of a slice of structs, which a
	// Rows or Embeds writes.
	nestedKind
)

var (
	timeType    = reflect.TypeFor[time.Time]()
	dateType    = reflect.TypeFor[date.Date]()
	decimalType = reflect.TypeFor[numeric.Decimal]()
	uuidType    = reflect.TypeFor[uuid.UUID]()
)

// base returns the field's type without the pointer of a nullable field.
func (f field) base() reflect.Type {
	if f.Nullable {
		return f.Type.Elem()
	}

	return f.Type
}

// many reports whether the field holds several values: a list or a map.
func (f field) many() bool { return f.Kind == listKind || f.Kind == mapKind }

// whole reports whether the field is a whole number.
func (f field) whole() bool {
	kind := f.base().Kind()

	return f.Kind == numberKind && kind >= reflect.Int && kind <= reflect.Uint64
}

// modelFields lists the columns of model type t that the panel can show and
// edit, keyed by Go field name, in declaration order.
func modelFields(t reflect.Type) ([]field, error) {
	if t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("%s is not a struct", t)
	}
	if _, ok := t.FieldByName("ID"); !ok {
		return nil, fmt.Errorf("%s has no ID field", t)
	}

	return structFields(t)
}

// structFields lists the fields of struct type t as modelFields does, for a
// struct that a JSON column holds, which needs no ID.
func structFields(t reflect.Type) ([]field, error) {
	if t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("%s is not a struct", t)
	}

	var fields []field
	for _, sf := range reflect.VisibleFields(t) {
		if !sf.IsExported() || sf.Anonymous || sf.Tag.Get("model") != "" {
			continue
		}
		column := columnName(sf)
		if column == "" {
			continue
		}
		f := field{
			Name:     sf.Name,
			Column:   column,
			Label:    headline(sf.Name),
			Type:     sf.Type,
			Index:    sf.Index,
			Nullable: sf.Type.Kind() == reflect.Pointer,
			Secret:   sf.Tag.Get("json") == "-" || sf.Name == "Password",
		}
		_, options, _ := strings.Cut(sf.Tag.Get("db"), ",")
		for option := range strings.SplitSeq(options, ",") {
			f.Defaulted = f.Defaulted || option == "default"
		}
		var ok bool
		if f.Kind, ok = kindOf(f.base()); !ok {
			continue
		}
		f.Input = inputFor(f)
		fields = append(fields, f)
	}

	return fields, nil
}

// headline turns a Go name into words, such as "Speaker ID" for SpeakerID.
func headline(name string) string {
	words := strings.Fields(str.Headline(name))
	for i, word := range words {
		switch word {
		case "Id", "Url":
			words[i] = strings.ToUpper(word)
		}
	}

	return strings.Join(words, " ")
}

func columnName(sf reflect.StructField) string {
	name, _, _ := strings.Cut(sf.Tag.Get("db"), ",")
	if name == "-" {
		return ""
	}
	if name != "" {
		return name
	}

	return db.ColumnName(sf.Name)
}

// kindOf returns what a type holds, and reports false for types the panel
// doesn't know.
func kindOf(t reflect.Type) (fieldKind, bool) {
	switch t {
	case timeType:
		return timeKind, true
	case dateType:
		return dateKind, true
	case decimalType:
		return numberKind, true
	case uuidType:
		return uuidKind, true
	}

	switch kind := t.Kind(); {
	case kind == reflect.String:
		return textKind, true
	case kind >= reflect.Int && kind <= reflect.Uint64, kind == reflect.Float32, kind == reflect.Float64:
		return numberKind, true
	case kind == reflect.Bool:
		return boolKind, true
	case kind == reflect.Struct:
		if elem, ok := listElem(t); ok {
			kind, known := kindOf(elem)

			return listKind, known && (kind == textKind || kind == numberKind)
		}
		if isTextMap(t) {
			return mapKind, true
		}
	}

	return 0, false
}

// listElem returns the element type of a db.JSON[[]E].
func listElem(t reflect.Type) (reflect.Type, bool) {
	if t.PkgPath() != reflect.TypeFor[db.JSON[int]]().PkgPath() || !strings.HasPrefix(t.Name(), "JSON[") {
		return nil, false
	}
	v := t.Field(0).Type
	if v.Kind() != reflect.Slice {
		return nil, false
	}

	return v.Elem(), true
}

// isTextMap reports whether t is a db.JSON[map[string]string].
func isTextMap(t reflect.Type) bool {
	if t.PkgPath() != reflect.TypeFor[db.JSON[int]]().PkgPath() || !strings.HasPrefix(t.Name(), "JSON[") {
		return false
	}

	return t.Field(0).Type == reflect.TypeFor[map[string]string]()
}

// keyValue is one entry of a map, as a form and a page show it.
type keyValue struct {
	Key   string
	Value string
}

// mapEntries returns the entries of a map[string]string, ordered by key.
func mapEntries(v reflect.Value) []keyValue {
	entries := make([]keyValue, 0, v.Len())
	for _, key := range v.MapKeys() {
		entries = append(entries, keyValue{key.String(), v.MapIndex(key).String()})
	}
	slices.SortFunc(entries, func(a, b keyValue) int { return strings.Compare(a.Key, b.Key) })

	return entries
}

// inputFor picks the form input for a field.
func inputFor(f field) string {
	switch f.Kind {
	case timeKind:
		return "datetime"
	case dateKind:
		return "date"
	case numberKind:
		return "number"
	case boolKind:
		return "checkbox"
	case listKind:
		return ""
	case mapKind:
		return "keyvalue"
	case uuidKind:
		return "text"
	}

	switch f.Name {
	case "Body", "Content", "Description", "Notes", "Text":
		return "textarea"
	case "Email":
		return "email"
	case "Password":
		return "password"
	}

	return "text"
}

// display formats a field's value for a grid cell or a show page.
func display(v reflect.Value) string {
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return ""
		}
		v = v.Elem()
	}
	switch value := v.Interface().(type) {
	case time.Time:
		if value.IsZero() {
			return ""
		}

		return value.UTC().Format("2006-01-02 15:04")
	case date.Date:
		if value.IsZero() {
			return ""
		}
	}
	if v.Kind() == reflect.Bool {
		if v.Bool() {
			return "Yes"
		}

		return "No"
	}
	if _, ok := listElem(v.Type()); ok {
		return strings.Join(listTexts(v.Field(0)), ", ")
	}
	if isTextMap(v.Type()) {
		var texts []string
		for _, entry := range mapEntries(v.Field(0)) {
			texts = append(texts, entry.Key+": "+entry.Value)
		}

		return strings.Join(texts, ", ")
	}
	if v.Kind() == reflect.Float32 || v.Kind() == reflect.Float64 {
		return valueText(v)
	}

	return fmt.Sprint(v.Interface())
}

// formValue returns a value as an edit form's input holds it. A list gives one
// text for each item.
func formValue(v reflect.Value) any {
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	switch value := v.Interface().(type) {
	case time.Time:
		if value.IsZero() {
			return ""
		}
		if value.Second() != 0 {
			return value.UTC().Format(dateTimeSecondsLayout)
		}

		return value.UTC().Format(dateTimeLayout)
	case date.Date:
		if value.IsZero() {
			return ""
		}
	}
	if _, ok := listElem(v.Type()); ok {
		v = v.Field(0)
	}
	if isTextMap(v.Type()) {
		return mapEntries(v.Field(0))
	}
	if v.Kind() == reflect.Slice {
		return listTexts(v)
	}

	return valueText(v)
}

func listTexts(v reflect.Value) []string {
	texts := make([]string, v.Len())
	for i := range texts {
		texts[i] = valueText(v.Index(i))
	}

	return texts
}

// valueText returns a value as a request sends it: "1" for true, and the
// stored value of an enum even when the enum has a String method.
func valueText(v reflect.Value) string {
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return ""
		}
		v = v.Elem()
	}

	switch kind := v.Kind(); {
	case !v.IsValid():
		return ""
	case kind == reflect.String:
		return v.String()
	case kind == reflect.Bool:
		if v.Bool() {
			return "1"
		}

		return "0"
	case kind >= reflect.Int && kind <= reflect.Int64:
		return strconv.FormatInt(v.Int(), 10)
	case kind >= reflect.Uint && kind <= reflect.Uint64:
		return strconv.FormatUint(v.Uint(), 10)
	case kind == reflect.Float32 || kind == reflect.Float64:
		return strconv.FormatFloat(v.Float(), 'f', -1, v.Type().Bits())
	}

	return fmt.Sprint(v.Interface())
}

// textValue is the opposite of valueText for a value of type t.
func textValue(t reflect.Type, text string) (reflect.Value, error) {
	v := reflect.New(t).Elem()
	switch t {
	case decimalType, dateType, uuidType:
		return v, v.Addr().Interface().(encoding.TextUnmarshaler).UnmarshalText([]byte(text))
	}

	switch kind := t.Kind(); {
	case kind == reflect.String:
		v.SetString(text)
	case kind == reflect.Bool:
		if text != "1" && text != "0" {
			return v, fmt.Errorf("%q isn't 1 or 0", text)
		}
		v.SetBool(text == "1")
	case kind >= reflect.Int && kind <= reflect.Int64:
		n, err := strconv.ParseInt(text, 10, t.Bits())
		if err != nil {
			return v, err
		}
		v.SetInt(n)
	case kind >= reflect.Uint && kind <= reflect.Uint64:
		n, err := strconv.ParseUint(text, 10, t.Bits())
		if err != nil {
			return v, err
		}
		v.SetUint(n)
	case kind == reflect.Float32 || kind == reflect.Float64:
		n, err := strconv.ParseFloat(text, t.Bits())
		if err != nil {
			return v, err
		}
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return v, errors.New("the number isn't finite")
		}
		v.SetFloat(n)
	default:
		return v, fmt.Errorf("a %s can't be read from a choice", t)
	}

	return v, nil
}
