package executor

import (
	"slices"
	"testing"

	"github.com/otonielsilva/api-specter/internal/contract"
)

// The base request sends every required header with its minimal value, built
// from its schema like the query, and leaves every optional one out. A fixed
// text would make the base invalid for any header that is not a free string.
func TestRunSendsRequiredHeader(t *testing.T) {
	header := func(name string, required bool, schema *contract.Schema) contract.Param {
		return contract.Param{In: contract.ParamInHeader, Name: name, Required: required, Schema: schema}
	}

	tests := []struct {
		name   string
		params []contract.Param
		want   map[string][]string // header -> values the server received; nil is absent
	}{
		{
			name:   "integer",
			params: []contract.Param{header("X-Version", true, &contract.Schema{Type: contract.SchemaTypeInteger, Min: ptr(1.0)})},
			want:   map[string][]string{"X-Version": {"1"}},
		},
		{
			name: "enum takes its first value",
			params: []contract.Param{header("X-Region", true,
				&contract.Schema{Type: contract.SchemaTypeString, Enum: []any{"eu", "us"}})},
			want: map[string][]string{"X-Region": {"eu"}},
		},
		{
			name:   "string with a minimum length",
			params: []contract.Param{header("X-Tenant", true, &contract.Schema{Type: contract.SchemaTypeString, MinLength: ptr(uint64(2))})},
			want:   map[string][]string{"X-Tenant": {"aa"}},
		},
		{
			name:   "boolean",
			params: []contract.Param{header("X-Dry-Run", true, &contract.Schema{Type: contract.SchemaTypeBoolean})},
			want:   map[string][]string{"X-Dry-Run": {"false"}},
		},
		{
			name: "optional header is left out",
			params: []contract.Param{
				header("X-Version", true, &contract.Schema{Type: contract.SchemaTypeInteger, Min: ptr(1.0)}),
				header("X-Trace", false, &contract.Schema{Type: contract.SchemaTypeString, MinLength: ptr(uint64(1))}),
			},
			want: map[string][]string{"X-Version": {"1"}, "X-Trace": nil},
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
			for name, want := range tt.want {
				if got := hits[0].Header.Values(name); !slices.Equal(got, want) {
					t.Errorf("header %s = %q, want %q", name, got, want)
				}
			}
		})
	}
}

// A required header whose minimal value has no text (an object, or an array:
// specter does not write the comma-separated form yet) makes the base
// impossible to build: nothing is sent, as with the query and the body.
func TestRunSkipsUnbuildableHeader(t *testing.T) {
	tests := []struct {
		name   string
		schema *contract.Schema
	}{
		{name: "object", schema: object([]string{"a"}, map[string]*contract.Schema{"a": zeroToOne()})},
		{name: "array", schema: &contract.Schema{Type: contract.SchemaTypeArray, Items: oneChar()}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, received := recordingServer(t, nil)
			p, c := oneGet(contract.Param{In: contract.ParamInHeader, Name: "X-Filter", Required: true, Schema: tt.schema})

			runOne(t, srv, Config{}, p, c)

			if got := len(received()); got != 0 {
				t.Errorf("server received %d requests, want 0", got)
			}
		})
	}
}
