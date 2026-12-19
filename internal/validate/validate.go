// Package validate checks a decoded JSON value against a contract schema and
// reports every rule the value breaks.
package validate

import (
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/otonielsilva/api-specter/internal/contract"
)

// Violation is one rule of a schema that a value breaks.
type Violation struct {
	// Path locates the value in the document, e.g. "$" for the root or
	// "$.pets[0].age".
	Path string
	// Rule names the schema keyword that was broken, e.g. "type".
	Rule string
	// Message explains the violation to a person.
	Message string
}

// Validate reports the rules of s that v breaks, or none when v fits s. v is
// a value decoded by encoding/json into an any: numbers are float64. A nil
// schema, or one without a type, accepts every value. null fits only a schema
// of type null or a nullable one.
func Validate(s *contract.Schema, v any) []Violation {
	return validate(s, v, "$")
}

// validate is Validate for the value at path, so that violations deep in a
// document carry where they are.
func validate(s *contract.Schema, v any, path string) []Violation {
	violations := []Violation{}

	if s == nil || s.Type == "" {
		return violations
	}

	if v == nil && s.Nullable {
		return violations
	}

	if !fits(s.Type, v) {
		violations = append(violations, Violation{
			Path:    path,
			Rule:    "type",
			Message: fmt.Sprintf("expected %s, got %T %v", s.Type, v, v),
		})
		return violations
	}

	switch x := v.(type) {
	case float64:
		violations = append(violations, checkNumber(s, x, path)...)
	case string:
		violations = append(violations, checkString(s, x, path)...)
	case []any:
		violations = append(violations, checkArray(s, x, path)...)
	case map[string]any:
		violations = append(violations, checkObject(s, x, path)...)
	}
	// The enum comes after the rules of the type, whatever the type is.
	violations = append(violations, checkEnum(s, v, path)...)
	return violations
}

// checkEnum reports an "enum" violation when s lists the values it accepts
// and v is none of them. The values are compared with reflect.DeepEqual,
// because == panics when both sides hold a map or a slice, as an enum of
// objects does.
func checkEnum(s *contract.Schema, v any, path string) []Violation {
	if len(s.Enum) == 0 {
		return nil
	}
	equal := func(e any) bool { return reflect.DeepEqual(e, v) }
	if slices.ContainsFunc(s.Enum, equal) {
		return nil
	}
	return []Violation{{
		Path:    path,
		Rule:    "enum",
		Message: fmt.Sprintf("%v is not one of %v", v, s.Enum),
	}}
}

// checkString reports the length bounds of s that str is outside of. Both
// bounds are inclusive, and the length counts characters (runes), not bytes:
// "ação" is 4 long, though it takes 6 bytes.
func checkString(s *contract.Schema, str string, path string) []Violation {
	violations := []Violation{}
	length := uint64(utf8.RuneCountInString(str)) //nolint:gosec // a count is never negative
	if s.MinLength != nil && *s.MinLength > length {
		violations = append(violations, Violation{
			Path:    path,
			Rule:    "minLength",
			Message: fmt.Sprintf("length %d is below the minimum %d", length, *s.MinLength),
		})
	}
	if s.MaxLength != nil && *s.MaxLength < length {
		violations = append(violations, Violation{
			Path:    path,
			Rule:    "maxLength",
			Message: fmt.Sprintf("length %d is above the maximum %d", length, *s.MaxLength),
		})
	}
	return violations
}

// checkNumber reports the bounds of s that n is outside of. Both bounds are
// inclusive, and an integer is checked as the float64 it was decoded into.
func checkNumber(s *contract.Schema, n float64, path string) []Violation {
	var violations []Violation
	if s.Min != nil && n < *s.Min {
		violations = append(violations, Violation{
			Path:    path,
			Rule:    "minimum",
			Message: fmt.Sprintf("%v is below the minimum %v", n, *s.Min),
		})
	}
	if s.Max != nil && n > *s.Max {
		violations = append(violations, Violation{
			Path:    path,
			Rule:    "maximum",
			Message: fmt.Sprintf("%v is above the maximum %v", n, *s.Max),
		})
	}
	return violations
}

// checkArray reports the item counts of s that list is outside of, then the
// violations of each item against s.Items, in index order.
func checkArray(s *contract.Schema, list []any, path string) []Violation {
	violations := []Violation{}
	length := uint64(len(list))
	if s.MinItems != nil && *s.MinItems > length {
		violations = append(violations, Violation{
			Path:    path,
			Rule:    "minItems",
			Message: fmt.Sprintf("%v items, below the minimum %v", length, *s.MinItems),
		})
	}
	if s.MaxItems != nil && *s.MaxItems < length {
		violations = append(violations, Violation{
			Path:    path,
			Rule:    "maxItems",
			Message: fmt.Sprintf("%v items, above the maximum %v", length, *s.MaxItems),
		})
	}

	for i, item := range list {
		violations = append(violations, validate(s.Items, item, path+"["+strconv.Itoa(i)+"]")...)
	}
	return violations
}

// checkObject reports the required properties missing from obj, in the order
// of s.Required, then the violations of each present property, by name. A
// property obj has but s does not describe is not checked.
func checkObject(s *contract.Schema, obj map[string]any, path string) []Violation {
	violations := []Violation{}
	for _, required := range s.Required {
		if _, present := obj[required]; !present {
			violations = append(violations,
				Violation{Path: path + "." + required, Rule: "required", Message: fmt.Sprintf("%s is required", required)})
		}
	}

	for _, p := range slices.Sorted(maps.Keys(s.Properties)) {
		schema := s.Properties[p]
		item, present := obj[p]
		if !present {
			continue
		}
		violations = append(violations, validate(schema, item, path+"."+p)...)
	}
	return violations
}

// fits reports whether v, a value decoded by encoding/json, has the JSON
// type t. An integer is a float64 with no fractional part.
func fits(t contract.SchemaType, v any) bool {
	switch t {
	case contract.SchemaTypeObject:
		_, ok := v.(map[string]any)
		return ok
	case contract.SchemaTypeArray:
		_, ok := v.([]any)
		return ok
	case contract.SchemaTypeString:
		_, ok := v.(string)
		return ok
	case contract.SchemaTypeInteger:
		if i, ok := v.(float64); ok {
			return !math.IsNaN(i) && !math.IsInf(i, 0) && math.Trunc(i) == i
		}
	case contract.SchemaTypeNumber:
		_, ok := v.(float64)
		return ok
	case contract.SchemaTypeBoolean:
		_, ok := v.(bool)
		return ok
	case contract.SchemaTypeNull:
		if v == nil {
			return true
		}
	}
	return false // a type the model does not know
}
