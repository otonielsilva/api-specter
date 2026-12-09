package executor

import (
	"testing"

	"github.com/otonielsilva/api-specter/internal/contract"
)

// The base request sends every required query parameter with its minimal
// value, and leaves every optional one out. Without them the base is not a
// valid request for the contract, and the target answers 400 for a fault of
// specter (experiment 002: findByStatus and findByTags on the Petstore).
//
// The query is compared as raw text, so the escaping is checked too.
// url.Values.Encode sorts by name, which keeps the order stable.
func TestRunSendsRequiredQuery(t *testing.T) {
	query := func(name string, required bool, schema *contract.Schema) contract.Param {
		return contract.Param{In: contract.ParamInQuery, Name: name, Required: required, Schema: schema}
	}
	enum := func(values ...any) *contract.Schema {
		return &contract.Schema{Type: contract.SchemaTypeString, Enum: values}
	}

	tests := []struct {
		name   string
		params []contract.Param
		want   string // RawQuery the server received
	}{
		{
			name:   "integer",
			params: []contract.Param{query("n", true, &contract.Schema{Type: contract.SchemaTypeInteger, Min: ptr(0.0)})},
			want:   "n=0",
		},
		{
			name:   "enum takes its first value",
			params: []contract.Param{query("status", true, enum("available", "pending", "sold"))},
			want:   "status=available",
		},
		{
			name:   "string with a minimum length",
			params: []contract.Param{query("name", true, &contract.Schema{Type: contract.SchemaTypeString, MinLength: ptr(uint64(2))})},
			want:   "name=aa",
		},
		{
			name:   "boolean",
			params: []contract.Param{query("active", true, &contract.Schema{Type: contract.SchemaTypeBoolean})},
			want:   "active=false",
		},
		{
			// The minimal array is [], which would send nothing and leave a
			// required parameter out; in a query the base takes one item.
			name: "required array has one item",
			params: []contract.Param{query("tags", true,
				&contract.Schema{Type: contract.SchemaTypeArray, Items: enum("a", "b")})},
			want: "tags=a",
		},
		{
			name:   "optional parameter is left out",
			params: []contract.Param{query("start", false, &contract.Schema{Type: contract.SchemaTypeInteger})},
			want:   "",
		},
		{
			name: "only the required one of two",
			params: []contract.Param{
				query("start", false, &contract.Schema{Type: contract.SchemaTypeInteger}),
				query("status", true, enum("available")),
			},
			want: "status=available",
		},
		{
			name: "two required, sorted by name",
			params: []contract.Param{
				query("z", true, enum("1")),
				query("a", true, enum("2")),
			},
			want: "a=2&z=1",
		},
		{
			// & and = in a value are escaped, so they stay one value
			name:   "value is escaped",
			params: []contract.Param{query("q", true, enum("a&b=c"))},
			want:   "q=a%26b%3Dc",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, received := recordingServer(t, nil)
			p, c := oneGet(tt.params...)

			runOne(t, srv, Config{}, p, c)

			hits := received()
			if len(hits) != 1 {
				t.Fatalf("server received %d requests, want 1", len(hits))
			}
			if got := hits[0].Query; got != tt.want {
				t.Errorf("query = %q, want %q", got, tt.want)
			}
		})
	}
}

// A required query parameter whose value has no text (an object) makes the
// base impossible to build: nothing is sent, like a body that cannot be built,
// and the run goes on.
func TestRunSkipsUnbuildableQuery(t *testing.T) {
	srv, received := recordingServer(t, nil)
	p, c := oneGet(contract.Param{
		In: contract.ParamInQuery, Name: "filter", Required: true,
		Schema: object([]string{"a"}, map[string]*contract.Schema{"a": zeroToOne()}),
	})

	runOne(t, srv, Config{}, p, c)

	if got := len(received()); got != 0 {
		t.Errorf("server received %d requests, want 0", got)
	}
}
