package validate

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/otonielsilva/api-specter/internal/contract"
)

// decode parses a JSON document the way a response body is decoded: numbers
// become float64, objects map[string]any, arrays []any and null nil.
func decode(t *testing.T, doc string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(doc), &v); err != nil {
		t.Fatalf("decode %q: %v", doc, err)
	}
	return v
}

// pathRule is the part of a Violation the tests compare. The message is for
// people and is free to change.
type pathRule struct {
	Path string
	Rule string
}

func pathRules(vs []Violation) []pathRule {
	out := make([]pathRule, 0, len(vs))
	for _, v := range vs {
		out = append(out, pathRule{v.Path, v.Rule})
	}
	return out
}

func TestValidateType(t *testing.T) {
	typed := func(st contract.SchemaType) *contract.Schema {
		return &contract.Schema{Type: st}
	}
	nullable := func(st contract.SchemaType) *contract.Schema {
		return &contract.Schema{Type: st, Nullable: true}
	}
	typeAtRoot := []pathRule{{Path: "$", Rule: "type"}}

	tests := []struct {
		name   string
		schema *contract.Schema
		doc    string
		want   []pathRule // nil means valid
	}{
		// A schema that says nothing accepts everything.
		{"nil schema, object", nil, `{"a":1}`, nil},
		{"nil schema, null", nil, `null`, nil},
		{"no type, string", &contract.Schema{}, `"x"`, nil},
		{"no type, array", &contract.Schema{}, `[1]`, nil},

		// Each type accepts its own JSON values.
		{"object", typed(contract.SchemaTypeObject), `{}`, nil},
		{"array", typed(contract.SchemaTypeArray), `[]`, nil},
		{"string", typed(contract.SchemaTypeString), `""`, nil},
		{"integer", typed(contract.SchemaTypeInteger), `42`, nil},
		{"negative integer", typed(contract.SchemaTypeInteger), `-7`, nil},
		{"integer written with an exponent", typed(contract.SchemaTypeInteger), `1e3`, nil},
		{"integer written with a zero fraction", typed(contract.SchemaTypeInteger), `5.0`, nil},
		{"number with a fraction", typed(contract.SchemaTypeNumber), `3.5`, nil},
		{"number that is whole", typed(contract.SchemaTypeNumber), `3`, nil},
		{"boolean", typed(contract.SchemaTypeBoolean), `false`, nil},
		{"null", typed(contract.SchemaTypeNull), `null`, nil},

		// And refuses the others.
		{"integer with a fraction", typed(contract.SchemaTypeInteger), `3.5`, typeAtRoot},
		{"integer as a string", typed(contract.SchemaTypeInteger), `"42"`, typeAtRoot},
		{"number as a string", typed(contract.SchemaTypeNumber), `"3.5"`, typeAtRoot},
		{"string as a number", typed(contract.SchemaTypeString), `7`, typeAtRoot},
		{"string as a boolean", typed(contract.SchemaTypeString), `true`, typeAtRoot},
		{"boolean as a string", typed(contract.SchemaTypeBoolean), `"true"`, typeAtRoot},
		{"object as an array", typed(contract.SchemaTypeObject), `[]`, typeAtRoot},
		{"array as an object", typed(contract.SchemaTypeArray), `{}`, typeAtRoot},
		{"null type with a value", typed(contract.SchemaTypeNull), `0`, typeAtRoot},

		// null is a type of its own: only nullable lets it in.
		{"null for a string", typed(contract.SchemaTypeString), `null`, typeAtRoot},
		{"null for an object", typed(contract.SchemaTypeObject), `null`, typeAtRoot},
		{"null for a nullable string", nullable(contract.SchemaTypeString), `null`, nil},
		{"null for a nullable integer", nullable(contract.SchemaTypeInteger), `null`, nil},
		{"value for a nullable string", nullable(contract.SchemaTypeString), `"x"`, nil},
		{"wrong value for a nullable string", nullable(contract.SchemaTypeString), `1`, typeAtRoot},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := pathRules(Validate(tt.schema, decode(t, tt.doc)))
			if !slices.Equal(got, tt.want) {
				t.Errorf("Validate(%s) = %v, want %v", tt.doc, got, tt.want)
			}
		})
	}
}

// A violation carries a message for people, so a report can say more than
// the rule's name.
func TestValidateTypeMessage(t *testing.T) {
	vs := Validate(&contract.Schema{Type: contract.SchemaTypeInteger}, decode(t, `"42"`))
	if len(vs) != 1 {
		t.Fatalf("Validate = %v, want one violation", vs)
	}
	if vs[0].Message == "" {
		t.Error("Message is empty")
	}
}

// Values that encoding/json never produces must not panic: the validator may
// be handed a value built by hand.
func TestValidateUnexpectedGoValue(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Validate panicked: %v", r)
		}
	}()
	got := Validate(&contract.Schema{Type: contract.SchemaTypeInteger}, struct{}{})
	if want := []pathRule{{Path: "$", Rule: "type"}}; !slices.Equal(pathRules(got), want) {
		t.Errorf("Validate(struct{}{}) = %v, want %v", pathRules(got), want)
	}
}
