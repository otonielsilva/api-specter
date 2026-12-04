package generator

import (
	"reflect"
	"slices"
	"testing"

	"github.com/otonielsilva/api-specter/internal/contract"
)

// at builds the variants of one input: one Variant per value, in the order given.
func at(in, name string, values []any) []Variant {
	out := make([]Variant, len(values))
	for i, v := range values {
		out[i] = Variant{In: in, Name: name, Value: v}
	}
	return out
}

func TestVariants(t *testing.T) {
	// zeroToOne has two edges: int64(0) and int64(1).
	zeroToOne := &contract.Schema{Type: contract.SchemaTypeInteger, Min: ptr(0.0), Max: ptr(1.0)}
	zeroToOneValues := ints(0, 1)

	// oneChar has two edges: "" and "a".
	oneChar := &contract.Schema{Type: contract.SchemaTypeString, MaxLength: ptr(uint64(1))}
	oneCharValues := as(0, 1)

	// impossible has no value: minimum is above maximum.
	impossible := &contract.Schema{Type: contract.SchemaTypeInteger, Min: ptr(5.0), Max: ptr(1.0)}

	param := func(in contract.ParamIn, name string, required bool, schema *contract.Schema) contract.Param {
		return contract.Param{In: in, Name: name, Required: required, Schema: schema}
	}
	object := func(required []string, props map[string]*contract.Schema) *contract.Schema {
		return &contract.Schema{Type: contract.SchemaTypeObject, Properties: props, Required: required}
	}

	tests := []struct {
		name   string
		params []contract.Param
		body   *contract.Schema
		want   []Variant
	}{
		{name: "nothing to vary", params: nil, body: nil, want: nil},

		// parameters
		{
			name:   "query parameter",
			params: []contract.Param{param(contract.ParamInQuery, "minAge", true, zeroToOne)},
			want:   at("query", "minAge", zeroToOneValues),
		},
		{
			name:   "header parameter",
			params: []contract.Param{param(contract.ParamInHeader, "X-Id", true, oneChar)},
			want:   at("header", "X-Id", oneCharValues),
		},
		{
			name:   "path parameter",
			params: []contract.Param{param(contract.ParamInPath, "id", true, zeroToOne)},
			want:   at("path", "id", zeroToOneValues),
		},
		{
			// the base leaves an optional query parameter out; the variant adds it
			name:   "optional query parameter varies too",
			params: []contract.Param{param(contract.ParamInQuery, "start", false, zeroToOne)},
			want:   at("query", "start", zeroToOneValues),
		},
		{
			name: "two parameters keep the order of the contract",
			params: []contract.Param{
				param(contract.ParamInPath, "id", true, zeroToOne),
				param(contract.ParamInQuery, "minAge", true, oneChar),
			},
			want: slices.Concat(at("path", "id", zeroToOneValues), at("query", "minAge", oneCharValues)),
		},
		{
			name: "enum parameter returns the enum values",
			params: []contract.Param{param(contract.ParamInQuery, "diet", true,
				&contract.Schema{Type: contract.SchemaTypeString, Enum: []any{"a", "b"}})},
			want: at("query", "diet", []any{"a", "b"}),
		},

		// body
		{
			name: "body properties are sorted by name, not by Required",
			body: object([]string{"name", "age"}, map[string]*contract.Schema{"name": oneChar, "age": zeroToOne}),
			want: slices.Concat(at("body", "age", zeroToOneValues), at("body", "name", oneCharValues)),
		},
		{
			name: "optional body property varies too",
			body: object(nil, map[string]*contract.Schema{"age": zeroToOne}),
			want: at("body", "age", zeroToOneValues),
		},
		{
			name:   "parameters come before the body",
			params: []contract.Param{param(contract.ParamInQuery, "minAge", true, zeroToOne)},
			body:   object([]string{"age"}, map[string]*contract.Schema{"age": zeroToOne}),
			want:   slices.Concat(at("query", "minAge", zeroToOneValues), at("body", "age", zeroToOneValues)),
		},

		{
			// the same name in two places is two inputs: In tells them apart
			name:   "same name in a parameter and in the body",
			params: []contract.Param{param(contract.ParamInPath, "id", true, zeroToOne)},
			body:   object(nil, map[string]*contract.Schema{"id": oneChar}),
			want:   slices.Concat(at("path", "id", zeroToOneValues), at("body", "id", oneCharValues)),
		},
		{
			// PATCH /animals/{id} of the zoo: a path parameter and a body
			name: "skipped parameter does not affect the body",
			params: []contract.Param{
				param(contract.ParamInCookie, "session", true, zeroToOne),
				param(contract.ParamInPath, "id", true, zeroToOne),
			},
			body: object(nil, map[string]*contract.Schema{
				"active": {Type: contract.SchemaTypeBoolean},
				"age":    zeroToOne,
			}),
			want: slices.Concat(at("path", "id", zeroToOneValues), at("body", "age", zeroToOneValues)),
		},

		// what Boundaries cannot do is skipped; the siblings still vary
		{
			name: "pattern and format are skipped",
			params: []contract.Param{
				param(contract.ParamInQuery, "email", true, &contract.Schema{Type: contract.SchemaTypeString, Format: "email"}),
				param(contract.ParamInQuery, "minAge", true, zeroToOne),
			},
			want: at("query", "minAge", zeroToOneValues),
		},
		{
			name: "boolean parameter is skipped",
			params: []contract.Param{
				param(contract.ParamInQuery, "active", true, &contract.Schema{Type: contract.SchemaTypeBoolean}),
				param(contract.ParamInQuery, "minAge", true, zeroToOne),
			},
			want: at("query", "minAge", zeroToOneValues),
		},
		{
			name: "cookie is skipped",
			params: []contract.Param{
				param(contract.ParamInCookie, "session", true, zeroToOne),
				param(contract.ParamInQuery, "minAge", true, zeroToOne),
			},
			want: at("query", "minAge", zeroToOneValues),
		},
		{
			name: "boolean body property is skipped",
			body: object(nil, map[string]*contract.Schema{
				"active": {Type: contract.SchemaTypeBoolean},
				"age":    zeroToOne,
			}),
			want: at("body", "age", zeroToOneValues),
		},
		{
			name: "nested object is skipped, only the first level varies",
			body: object(nil, map[string]*contract.Schema{
				"address": object(nil, map[string]*contract.Schema{"zip": zeroToOne}),
				"age":     zeroToOne,
			}),
			want: at("body", "age", zeroToOneValues),
		},
		{
			name: "a body that is not an object has no variants",
			body: &contract.Schema{Type: contract.SchemaTypeArray, Items: zeroToOne},
			want: nil,
		},

		// a broken contract is skipped, not an error: the other inputs of the
		// operation still vary, to get as many variants as possible
		{
			name:   "impossible range in a parameter is skipped",
			params: []contract.Param{param(contract.ParamInQuery, "n", true, impossible)},
			want:   nil,
		},
		{
			name: "impossible range in a body property is skipped",
			body: object(nil, map[string]*contract.Schema{"age": impossible}),
			want: nil,
		},
		{
			name:   "impossible range in a parameter does not stop the body",
			params: []contract.Param{param(contract.ParamInQuery, "n", true, impossible)},
			body:   object(nil, map[string]*contract.Schema{"age": zeroToOne}),
			want:   at("body", "age", zeroToOneValues),
		},
		{
			name:   "impossible range in a body property does not stop the parameters",
			params: []contract.Param{param(contract.ParamInQuery, "minAge", true, zeroToOne)},
			body:   object(nil, map[string]*contract.Schema{"age": impossible}),
			want:   at("query", "minAge", zeroToOneValues),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Variants(tt.params, tt.body)
			if err != nil {
				t.Fatalf("Variants() error = %v", err)
			}
			// nil and an empty slice both mean "nothing to vary".
			if len(got) == 0 && len(tt.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Variants() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestVariantsIsDeterministic runs the same input twice: the body properties
// come from a map, whose iteration order is random in Go, so a missing sort
// shows up here and not in a table with a single property.
func TestVariantsIsDeterministic(t *testing.T) {
	zeroToOne := &contract.Schema{Type: contract.SchemaTypeInteger, Min: ptr(0.0), Max: ptr(1.0)}
	body := &contract.Schema{
		Type: contract.SchemaTypeObject,
		Properties: map[string]*contract.Schema{
			"a": zeroToOne, "b": zeroToOne, "c": zeroToOne, "d": zeroToOne, "e": zeroToOne, "f": zeroToOne,
		},
	}

	first, err := Variants(nil, body)
	if err != nil {
		t.Fatalf("Variants() error = %v", err)
	}
	for range 20 {
		again, err := Variants(nil, body)
		if err != nil {
			t.Fatalf("Variants() error = %v", err)
		}
		if !reflect.DeepEqual(first, again) {
			t.Fatalf("Variants() changed between calls:\n first %v\n again %v", first, again)
		}
	}
}
