package validate

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/otonielsilva/api-specter/internal/contract"
)

// fuzzSchema uses every rule the validator checks, and refers to itself
// through "children", so a nested document is validated at every depth.
func fuzzSchema() *contract.Schema {
	s := &contract.Schema{
		Type:     contract.SchemaTypeObject,
		Required: []string{"id", "name"},
		Properties: map[string]*contract.Schema{
			"id":     {Type: contract.SchemaTypeInteger, Min: ptr(1.0), Max: ptr(100.0)},
			"name":   {Type: contract.SchemaTypeString, MinLength: ptr(uint64(1)), MaxLength: ptr(uint64(5))},
			"weight": {Type: contract.SchemaTypeNumber, Nullable: true},
			"alive":  {Type: contract.SchemaTypeBoolean},
			"none":   {Type: contract.SchemaTypeNull},
			"any":    {},
			"enum":   {Type: contract.SchemaTypeObject, Enum: []any{map[string]any{"a": []any{1.0}}}},
		},
	}
	s.Properties["children"] = &contract.Schema{
		Type:     contract.SchemaTypeArray,
		MinItems: ptr(uint64(1)),
		MaxItems: ptr(uint64(3)),
		Items:    s,
	}
	return s
}

// FuzzValidate checks that no JSON document makes Validate panic, and that
// every violation says where it is and which rule was broken.
func FuzzValidate(f *testing.F) {
	for _, doc := range []string{
		`null`,
		`[]`,
		`{}`,
		`{"id": 1, "name": "Rex"}`,
		`{"id": 1.5, "name": "", "weight": null, "alive": 0, "none": 1, "any": [{}]}`,
		`{"id": 1e300, "name": "ação ação"}`,
		`{"id": 1, "name": "Rex", "enum": {"a": [1]}}`,
		`{"id": 1, "name": "Rex", "enum": {"a": [2]}}`,
		`{"id": 1, "name": "Rex", "children": []}`,
		`{"id": 1, "name": "Rex", "children": [null, 1, {"id": 0, "children": [{}]}, {}]}`,
	} {
		f.Add([]byte(doc))
	}

	schema := fuzzSchema()
	f.Fuzz(func(t *testing.T, doc []byte) {
		var v any
		if err := json.Unmarshal(doc, &v); err != nil {
			t.Skip("not JSON")
		}
		for _, got := range Validate(schema, v) {
			if !strings.HasPrefix(got.Path, "$") {
				t.Errorf("Path = %q, want it to start at the root, $", got.Path)
			}
			if got.Rule == "" || got.Message == "" {
				t.Errorf("violation without a rule or a message: %+v", got)
			}
		}
	})
}
