package admin

import (
	"fmt"
	"reflect"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/str"
)

// field describes one column of a model, read from its struct field.
type field struct {
	Name     string
	Column   string
	Label    string
	Input    string
	Type     reflect.Type
	Index    []int
	Nullable bool
}

var timeType = reflect.TypeFor[time.Time]()

// modelFields lists the columns of model type t that the panel can show and
// edit, keyed by Go field name, in declaration order.
func modelFields(t reflect.Type) ([]field, error) {
	if t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("%s is not a struct", t)
	}
	if _, ok := t.FieldByName("ID"); !ok {
		return nil, fmt.Errorf("%s has no ID field", t)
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
		input, ok := inputFor(sf)
		if !ok {
			continue
		}
		fields = append(fields, field{
			Name:     sf.Name,
			Column:   column,
			Label:    str.Headline(sf.Name),
			Input:    input,
			Type:     sf.Type,
			Index:    sf.Index,
			Nullable: sf.Type.Kind() == reflect.Pointer,
		})
	}

	return fields, nil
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

// inputFor picks the form input for a field's type, and reports false for
// types the panel can't edit yet.
func inputFor(sf reflect.StructField) (string, bool) {
	t := sf.Type
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == timeType {
		return "datetime", true
	}

	switch t.Kind() {
	case reflect.String:
		switch sf.Name {
		case "Body", "Content", "Description", "Notes", "Text":
			return "textarea", true
		}

		return "text", true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return "number", true
	case reflect.Bool:
		return "checkbox", true
	}

	return "", false
}

// display formats a field's value for a grid cell or a show page.
func display(v reflect.Value) string {
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return ""
		}
		v = v.Elem()
	}
	if v.Type() == timeType {
		t := v.Interface().(time.Time)
		if t.IsZero() {
			return ""
		}

		return t.UTC().Format("2006-01-02 15:04")
	}
	if v.Kind() == reflect.Bool {
		if v.Bool() {
			return "Yes"
		}

		return "No"
	}

	return fmt.Sprint(v.Interface())
}

// formValue returns a field's current value for an edit form's input.
func formValue(v reflect.Value) any {
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	if v.Type() == timeType {
		t := v.Interface().(time.Time)
		if t.IsZero() {
			return ""
		}

		if t.Second() != 0 {
			return t.UTC().Format(dateTimeSecondsLayout)
		}

		return t.UTC().Format(dateTimeLayout)
	}

	return v.Interface()
}
