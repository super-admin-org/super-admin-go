package admin

import (
	"fmt"
	"math"
	"reflect"
	"time"
	"uuid"

	"go.laravel.com/date"
	"go.laravel.com/numeric"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

// dateTimeLayout is what a browser sends for <input type="datetime-local">.
// The value has no time zone, so the panel reads and shows it as UTC.
// Browsers add the seconds only when they aren't zero.
const (
	dateTimeLayout        = "2006-01-02T15:04"
	dateTimeSecondsLayout = "2006-01-02T15:04:05"
)

// fieldRules is validation.FieldRules for a pointer whose type is only known
// at run time, which rule.Field can't take.
type fieldRules struct {
	ptr   any
	rules []validation.Rule
	label string
}

func (f fieldRules) FieldSpec() (ptr any, rules []validation.Rule, label, invalid string) {
	return f.ptr, f.rules, f.label, ""
}

// bindType returns the plain type a request binds into for f, shown as the
// given input. A model's own type may not bind directly: a time.Time needs an
// offset that browsers don't send, and a named string type would miss the
// string rules.
func bindType(f field, input string) reflect.Type {
	switch input {
	case "file", "image":
		return reflect.TypeFor[*web.Upload]()
	case "checkboxes", "multiselect":
		return reflect.TypeFor[[]string]()
	case "select", "radio":
		return reflect.TypeFor[string]()
	case "date":
		return reflect.TypeFor[*date.Date]()
	}

	// A plain number binds an empty input as 0, so numbers bind into pointers
	// and the Required rule rejects the empty ones.
	t := f.base()
	switch f.Kind {
	case numberKind:
		switch {
		case t == decimalType:
			return reflect.TypeFor[*numeric.Decimal]()
		case t.Kind() >= reflect.Int && t.Kind() <= reflect.Int64:
			return reflect.TypeFor[*int64]()
		case f.whole():
			return reflect.TypeFor[*uint64]()
		}

		return reflect.TypeFor[*float64]()
	case dateKind:
		return reflect.TypeFor[*date.Date]()
	case uuidKind:
		return reflect.TypeFor[*uuid.UUID]()
	}

	plain := reflect.TypeFor[string]()
	if f.Kind == boolKind {
		plain = reflect.TypeFor[bool]()
	}
	if f.Nullable {
		return reflect.PointerTo(plain)
	}

	return plain
}

// rangeRules keeps a number inside its Go type, so 300 fails validation on an
// int8 field rather than being stored as 44.
func rangeRules(f field) []validation.Rule {
	t := f.base()
	if t == decimalType {
		return nil
	}
	bits := t.Bits()

	switch kind := t.Kind(); {
	case kind >= reflect.Int && kind <= reflect.Int64 && bits < 64:
		return []validation.Rule{rule.Min(int64(-1) << (bits - 1)), rule.Max(int64(1)<<(bits-1) - 1)}
	case kind >= reflect.Uint && kind <= reflect.Uint64 && bits < 64:
		return []validation.Rule{rule.Max(uint64(1)<<bits - 1)}
	case kind == reflect.Float32:
		return []validation.Rule{rule.Min(-math.MaxFloat32), rule.Max(math.MaxFloat32)}
	}

	return nil
}

// modelValue converts a validated input back to the model field's own type.
func modelValue(input reflect.Value, f field) (reflect.Value, error) {
	if input.Kind() == reflect.Pointer {
		if input.IsNil() {
			return reflect.Zero(f.Type), nil
		}
		input = input.Elem()
	}

	value := input
	if f.base() == timeType {
		if day, ok := input.Interface().(date.Date); ok {
			value = reflect.ValueOf(day.In(time.UTC))
		} else {
			if input.String() == "" {
				return reflect.Zero(f.Type), nil
			}
			parsed, err := time.Parse(dateTimeLayout, input.String())
			if err != nil {
				parsed, err = time.Parse(dateTimeSecondsLayout, input.String())
			}
			if err != nil {
				return reflect.Value{}, fmt.Errorf("super admin: %s: %w", f.Name, err)
			}
			value = reflect.ValueOf(parsed)
		}
	}

	return f.wrap(value.Convert(f.base())), nil
}

// wrap returns a value of the field's base type as the field's own type.
func (f field) wrap(value reflect.Value) reflect.Value {
	if !f.Nullable {
		return value
	}
	ptr := reflect.New(f.base())
	ptr.Elem().Set(value)

	return ptr
}

// choiceValue converts the texts of the chosen options to the field's type.
// No choice in a nullable field is nil.
func choiceValue(f field, texts []string) (reflect.Value, error) {
	if f.Kind != listKind {
		if len(texts) == 0 || texts[0] == "" && (f.Nullable || f.Kind != textKind) {
			return reflect.Zero(f.Type), nil
		}
		value, err := textValue(f.base(), texts[0])

		return f.wrap(value), err
	}

	if len(texts) == 0 && f.Nullable {
		return reflect.Zero(f.Type), nil
	}
	list := reflect.New(f.base()).Elem()
	elem, _ := listElem(f.base())
	items := reflect.MakeSlice(reflect.SliceOf(elem), 0, len(texts))
	for _, text := range texts {
		item, err := textValue(elem, text)
		if err != nil {
			return reflect.Value{}, err
		}
		items = reflect.Append(items, item)
	}
	list.Field(0).Set(items)

	return f.wrap(list), nil
}
