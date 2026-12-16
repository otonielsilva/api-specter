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

func TestValidateObject(t *testing.T) {
	integer := &contract.Schema{Type: contract.SchemaTypeInteger}
	str := &contract.Schema{Type: contract.SchemaTypeString}
	pet := &contract.Schema{
		Type: contract.SchemaTypeObject,
		Properties: map[string]*contract.Schema{
			"name": str,
			"age":  integer,
			"tag":  str,
		},
		Required: []string{"name", "age"},
	}
	owner := &contract.Schema{
		Type: contract.SchemaTypeObject,
		Properties: map[string]*contract.Schema{
			"name": str,
			"pet":  pet,
		},
		Required: []string{"pet"},
	}

	tests := []struct {
		name   string
		schema *contract.Schema
		doc    string
		want   []pathRule // nil means valid
	}{
		{"all present", pet, `{"name":"Rex","age":3,"tag":"dog"}`, nil},
		{"optional missing", pet, `{"name":"Rex","age":3}`, nil},
		{"extra property is ignored", pet, `{"name":"Rex","age":3,"color":"brown"}`, nil},

		// A missing property is reported at its own path, not at the object.
		{"required missing", pet, `{"name":"Rex"}`, []pathRule{{"$.age", "required"}}},
		{"empty object", pet, `{}`, []pathRule{{"$.name", "required"}, {"$.age", "required"}}},

		// A present property is checked against its own schema.
		{"property of the wrong type", pet, `{"name":"Rex","age":"3"}`, []pathRule{{"$.age", "type"}}},
		{"optional of the wrong type", pet, `{"name":"Rex","age":3,"tag":7}`, []pathRule{{"$.tag", "type"}}},

		// null is present: it is checked as a value, not reported as missing.
		{"required null", pet, `{"name":"Rex","age":null}`, []pathRule{{"$.age", "type"}}},

		// Nested objects build the path one name at a time.
		{"nested valid", owner, `{"pet":{"name":"Rex","age":3}}`, nil},
		{"nested wrong type", owner, `{"pet":{"name":"Rex","age":3.5}}`, []pathRule{{"$.pet.age", "type"}}},
		{"nested required missing", owner, `{"pet":{"age":3}}`, []pathRule{{"$.pet.name", "required"}}},
		{"nested object of the wrong type", owner, `{"pet":"Rex"}`, []pathRule{{"$.pet", "type"}}},

		// A value of the wrong type is not looked into: one violation, not one
		// per required property.
		{"array for an object", pet, `[]`, []pathRule{{"$", "type"}}},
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

// The order of the violations must not depend on map iteration, which Go
// randomises: the same input gives the same report on every run. Missing
// properties come first, in the order of Required; then the violations of the
// present properties, by property name.
func TestValidateObjectOrder(t *testing.T) {
	str := &contract.Schema{Type: contract.SchemaTypeString}
	schema := &contract.Schema{
		Type: contract.SchemaTypeObject,
		Properties: map[string]*contract.Schema{
			"a": str, "b": str, "c": str, "d": str, "e": str, "z": str, "y": str,
		},
		Required: []string{"z", "y"},
	}
	doc := `{"e":1,"a":1,"d":1,"c":1,"b":1}`
	want := []pathRule{
		{"$.z", "required"},
		{"$.y", "required"},
		{"$.a", "type"},
		{"$.b", "type"},
		{"$.c", "type"},
		{"$.d", "type"},
		{"$.e", "type"},
	}
	for range 20 {
		got := pathRules(Validate(schema, decode(t, doc)))
		if !slices.Equal(got, want) {
			t.Fatalf("Validate(%s) = %v, want %v", doc, got, want)
		}
	}
}

func TestValidateArray(t *testing.T) {
	integer := &contract.Schema{Type: contract.SchemaTypeInteger}
	arrayOf := func(items *contract.Schema) *contract.Schema {
		return &contract.Schema{Type: contract.SchemaTypeArray, Items: items}
	}
	pet := &contract.Schema{
		Type: contract.SchemaTypeObject,
		Properties: map[string]*contract.Schema{
			"name": {Type: contract.SchemaTypeString},
			"age":  integer,
		},
		Required: []string{"name", "age"},
	}
	owner := &contract.Schema{
		Type:       contract.SchemaTypeObject,
		Properties: map[string]*contract.Schema{"pets": arrayOf(pet)},
	}

	tests := []struct {
		name   string
		schema *contract.Schema
		doc    string
		want   []pathRule // nil means valid
	}{
		{"valid items", arrayOf(integer), `[1,2,3]`, nil},
		{"empty array", arrayOf(integer), `[]`, nil},

		// Each item is checked against Items, at a path with its index.
		{"one wrong item", arrayOf(integer), `[1,"2",3]`, []pathRule{{"$[1]", "type"}}},
		{"wrong items in index order", arrayOf(integer), `["a",2,"c"]`, []pathRule{{"$[0]", "type"}, {"$[2]", "type"}}},

		// An array without Items accepts any item.
		{"no items schema", arrayOf(nil), `[1,"a",null,{}]`, nil},

		// null is an item like any other.
		{"null item", arrayOf(integer), `[null]`, []pathRule{{"$[0]", "type"}}},
		{"null item, nullable", arrayOf(&contract.Schema{Type: contract.SchemaTypeInteger, Nullable: true}), `[null]`, nil},

		// Items that are objects, and arrays of arrays.
		{"object item missing a property", arrayOf(pet), `[{"name":"Rex","age":3},{"name":"Bo"}]`, []pathRule{{"$[1].age", "required"}}},
		{"array of arrays", arrayOf(arrayOf(integer)), `[[1],[2,"x"]]`, []pathRule{{"$[1][1]", "type"}}},

		// An array inside an object: the example in the Violation doc comment.
		{"array in an object", owner, `{"pets":[{"name":"Rex","age":"old"}]}`, []pathRule{{"$.pets[0].age", "type"}}},

		// A value of the wrong type is not looked into.
		{"object for an array", arrayOf(integer), `{"0":"a"}`, []pathRule{{"$", "type"}}},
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

func ptr[T any](v T) *T { return &v }

func TestValidateBounds(t *testing.T) {
	age := &contract.Schema{Type: contract.SchemaTypeInteger, Min: ptr(0.0), Max: ptr(127.0)}
	price := &contract.Schema{Type: contract.SchemaTypeNumber, Min: ptr(0.5)}
	name := &contract.Schema{Type: contract.SchemaTypeString, MinLength: ptr[uint64](2), MaxLength: ptr[uint64](4)}
	tags := &contract.Schema{
		Type:     contract.SchemaTypeArray,
		Items:    &contract.Schema{Type: contract.SchemaTypeInteger},
		MinItems: ptr[uint64](1),
		MaxItems: ptr[uint64](2),
	}
	at := func(rule string) []pathRule { return []pathRule{{"$", rule}} }

	tests := []struct {
		name   string
		schema *contract.Schema
		doc    string
		want   []pathRule // nil means valid
	}{
		// Minimum and maximum are inclusive.
		{"at the minimum", age, `0`, nil},
		{"at the maximum", age, `127`, nil},
		{"below the minimum", age, `-1`, at("minimum")},
		{"above the maximum", age, `128`, at("maximum")},
		{"number below a fractional minimum", price, `0.49`, at("minimum")},
		{"no bounds", &contract.Schema{Type: contract.SchemaTypeInteger}, `-9007199254740991`, nil},

		// A length counts characters, not bytes: "ação" is 4 runes, 6 bytes.
		{"at the min length", name, `"ab"`, nil},
		{"at the max length, multibyte", name, `"ação"`, nil},
		{"below the min length", name, `"a"`, at("minLength")},
		{"above the max length", name, `"abcde"`, at("maxLength")},
		{"empty string", name, `""`, at("minLength")},

		// The array's own rules come before the rules of its items.
		{"at the min items", tags, `[1]`, nil},
		{"below the min items", tags, `[]`, at("minItems")},
		{"above the max items", tags, `[1,2,3]`, at("maxItems")},
		{"above the max items, wrong item", tags, `[1,"x",3]`, []pathRule{{"$", "maxItems"}, {"$[1]", "type"}}},

		// A value of the wrong type gets only the type violation.
		{"string for a bounded integer", age, `"200"`, at("type")},

		// null in a nullable schema has no length or bounds.
		{"null, nullable bounded", &contract.Schema{Type: contract.SchemaTypeString, Nullable: true, MinLength: ptr[uint64](2)}, `null`, nil},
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

func TestValidateEnum(t *testing.T) {
	status := &contract.Schema{Type: contract.SchemaTypeString, Enum: []any{"available", "pending", "sold"}}
	level := &contract.Schema{Type: contract.SchemaTypeInteger, Enum: []any{1.0, 2.0, 3.0}}
	at := func(rule string) []pathRule { return []pathRule{{"$", rule}} }

	tests := []struct {
		name   string
		schema *contract.Schema
		doc    string
		want   []pathRule // nil means valid
	}{
		{"string in the enum", status, `"sold"`, nil},
		{"string not in the enum", status, `"lost"`, at("enum")},
		{"case matters", status, `"Sold"`, at("enum")},
		{"number in the enum", level, `2`, nil},
		{"number not in the enum", level, `4`, at("enum")},
		{"wrong type gets only the type violation", status, `7`, at("type")},

		// The length is checked before the enum.
		{
			"too short and not in the enum",
			&contract.Schema{Type: contract.SchemaTypeString, MinLength: ptr[uint64](3), Enum: []any{"abcd"}},
			`"ab"`,
			[]pathRule{{"$", "minLength"}, {"$", "enum"}},
		},

		// null is accepted by a nullable schema even when the enum does not
		// list it.
		{"null, nullable enum", &contract.Schema{Type: contract.SchemaTypeString, Nullable: true, Enum: []any{"a"}}, `null`, nil},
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

// Comparing two interfaces with == panics when both hold the same type and
// that type is not comparable, as maps and slices are. An enum of objects
// must not make the validator panic.
func TestValidateEnumOfObjects(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Validate panicked: %v", r)
		}
	}()
	schema := &contract.Schema{
		Type: contract.SchemaTypeObject,
		Enum: []any{map[string]any{"a": 1.0}, map[string]any{"a": 2.0}},
	}
	if got := pathRules(Validate(schema, decode(t, `{"a":2}`))); len(got) != 0 {
		t.Errorf(`Validate({"a":2}) = %v, want valid`, got)
	}
	if got, want := pathRules(Validate(schema, decode(t, `{"a":3}`))), []pathRule{{"$", "enum"}}; !slices.Equal(got, want) {
		t.Errorf(`Validate({"a":3}) = %v, want %v`, got, want)
	}
}
