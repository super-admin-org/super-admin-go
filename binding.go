package admin

import (
	"fmt"
	"math"
	"reflect"
	"time"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
)

// dateTimeLayout is what a browser sends for <input type="datetime-local">.
// The value has no time zone, so the panel reads and shows it as UTC.
// Browsers add the seconds only when they aren't zero.
const (
	dateTimeLayout        = "2006-01-02T15:04"
	dateTimeSecondsLayout = "2006-01-02T15:04:05"
)

// bindType returns the plain type a request binds into for f. A model's own
// type may not bind directly: a time.Time needs an offset that browsers don't
// send, and a named string type would miss the string rules.
func bindType(f field) reflect.Type {
	t := f.Type
	if f.Nullable {
		t = t.Elem()
	}

	var plain reflect.Type
	switch {
	case t == timeType, t.Kind() == reflect.String:
		plain = reflect.TypeFor[string]()
	case t.Kind() == reflect.Bool:
		plain = reflect.TypeFor[bool]()
	case t.Kind() >= reflect.Int && t.Kind() <= reflect.Int64:
		plain = reflect.TypeFor[int64]()
	case t.Kind() >= reflect.Uint && t.Kind() <= reflect.Uint64:
		plain = reflect.TypeFor[uint64]()
	default:
		plain = reflect.TypeFor[float64]()
	}
	// A plain number binds an empty input as 0, so numbers bind into pointers
	// and the Required rule rejects the empty ones.
	if f.Nullable || (f.Input == "number") {
		return reflect.PointerTo(plain)
	}

	return plain
}

// bindRules returns the rules for f, where ptr points at f's value in the
// bound struct.
func bindRules(ptr any, f field) validation.FieldRules {
	var rules []validation.Rule
	if required(f) {
		rules = append(rules, rule.Required)
	}

	switch f.Input {
	case "text":
		rules = append(rules, rule.Max(255))
	case "datetime":
		rules = append(rules, rule.DateFormat(dateTimeLayout, dateTimeSecondsLayout))
	case "number":
		rules = append(rules, rangeRules(f)...)
	}

	switch p := ptr.(type) {
	case *string:
		return rule.Field(p, rules...)
	case **string:
		return rule.Field(p, rules...)
	case **int64:
		return rule.Field(p, rules...)
	case **uint64:
		return rule.Field(p, rules...)
	case **float64:
		return rule.Field(p, rules...)
	case *bool:
		return rule.Field(p, rules...)
	case **bool:
		return rule.Field(p, rules...)
	}

	panic(fmt.Sprintf("super admin: no rules for a field bound as %T", ptr))
}

// rangeRules keeps a number inside its Go type, so 300 fails validation on an
// int8 field rather than being stored as 44.
func rangeRules(f field) []validation.Rule {
	t := f.Type
	if f.Nullable {
		t = t.Elem()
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

	t := f.Type
	if f.Nullable {
		t = t.Elem()
	}

	value := input
	if t == timeType {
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
	value = value.Convert(t)

	if f.Nullable {
		ptr := reflect.New(t)
		ptr.Elem().Set(value)

		return ptr, nil
	}

	return value, nil
}
