package form

import (
	"reflect"
	"strconv"
	"time"
)

// ExtractType gets the actual underlying type of field value.
// it is exposed for use within you Custom Functions
func ExtractType(current reflect.Value) (reflect.Value, reflect.Kind) {

	switch current.Kind() {
	case reflect.Pointer:

		if current.IsNil() {
			return current, reflect.Pointer
		}

		return ExtractType(current.Elem())

	case reflect.Interface:

		if current.IsNil() {
			return current, reflect.Interface
		}

		return ExtractType(current.Elem())

	default:
		return current, current.Kind()
	}
}

func parseBool(str string) (bool, error) {

	switch str {
	case "1", "t", "T", "true", "TRUE", "True", "on", "yes", "ok":
		return true, nil
	case "", "0", "f", "F", "false", "FALSE", "False", "off", "no":
		return false, nil
	}

	// strconv.NumError mimicing exactly the strconv.ParseBool(..) error and type
	// to ensure compatibility with std library and beyond.
	return false, &strconv.NumError{Func: "ParseBool", Num: str, Err: strconv.ErrSyntax}
}

// hasValue determines if a reflect.Value is it's default value
func hasValue(field reflect.Value) bool {
	switch field.Kind() {
	case reflect.Slice, reflect.Map, reflect.Pointer, reflect.Interface, reflect.Chan, reflect.Func:
		return !field.IsNil()
	default:
		if !field.IsValid() {
			return false
		}
		if !field.Type().Comparable() {
			return true
		}
		return !field.IsZero()
	}
}

// timeLikeType reports whether t is time.Time or a named type defined on top
// of it (e.g. `type MyTime time.Time`), including pointer forms of either.
func timeLikeType(t reflect.Type) bool {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t == timeType || t.Kind() == reflect.Struct && t.ConvertibleTo(timeType)
}

// parseTimeValue parses values[idx] as RFC3339 and assigns it to v,
// supporting time.Time, named types derived from time.Time and their pointers
// (the pointer itself is allocated/handled by the caller through recursion).
func parseTimeValue(v reflect.Value, value string) reflect.Value {
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return reflect.Value{}
	}

	tt := reflect.ValueOf(t)
	if v.Type() != timeType {
		tt = tt.Convert(v.Type())
	}
	return tt
}
