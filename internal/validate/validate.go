// Package validate checks a decoded JSON value against a contract schema and
// reports every rule the value breaks.
package validate

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"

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

	if list, ok := v.([]any); ok {
		for i, item := range list {
			violations = append(violations, validate(s.Items, item, path+"["+strconv.Itoa(i)+"]")...)
		}
	}

	if obj, ok := v.(map[string]any); ok {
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
