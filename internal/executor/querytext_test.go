package executor

import (
	"errors"
	"math"
	"slices"
	"testing"
)

// paramQueryText turns a value that the generator built (Minimal or
// Boundaries) into the texts of a query parameter: one text for a scalar, one
// per item for an array, because an array in a query is the parameter
// repeated (style form, explode true, the OpenAPI default). The values are
// int64, float64, string, bool or []any of those, never the float64 of a JSON
// response: that is paramPathString's job.
//
// Unlike a path segment, an empty string is a valid query value (start=).
// Escaping belongs to url.Values.Encode, so the text is not escaped.
func TestParamQueryText(t *testing.T) {
	tests := []struct {
		name  string
		value any
		want  []string
	}{
		{name: "int64", value: int64(0), want: []string{"0"}},
		{name: "negative int64", value: int64(-129), want: []string{"-129"}},
		{name: "max int64", value: int64(math.MaxInt64), want: []string{"9223372036854775807"}},
		{name: "float64 with a fraction", value: 1.5, want: []string{"1.5"}},
		// 'f' and not fmt.Sprint, which writes 1e+06
		{name: "large float64 has no exponent", value: 1e6, want: []string{"1000000"}},
		{name: "string", value: "lion", want: []string{"lion"}},
		{name: "empty string is a value", value: "", want: []string{""}},
		// escaping is url.Values' job, not this function's
		{name: "string is not escaped", value: "a&b=c", want: []string{"a&b=c"}},
		{name: "true", value: true, want: []string{"true"}},
		{name: "false", value: false, want: []string{"false"}},
		{name: "array repeats the parameter", value: []any{"a", "b"}, want: []string{"a", "b"}},
		{name: "array of integers", value: []any{int64(1), int64(2)}, want: []string{"1", "2"}},
		// an empty array sends no value at all
		{name: "empty array", value: []any{}, want: []string{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := paramQueryText(tt.value)
			if err != nil {
				t.Fatalf("paramQueryText(%#v) error = %v", tt.value, err)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("paramQueryText(%#v) = %q, want %q", tt.value, got, tt.want)
			}
		})
	}
}

// A value that has no text in a query is an error, not a guess: the caller
// does not send the request, because it would only prove a fault of specter.
func TestParamQueryTextRejects(t *testing.T) {
	tests := []struct {
		name  string
		value any
	}{
		{name: "nil", value: nil},
		{name: "object", value: map[string]any{"a": int64(1)}},
		{name: "array inside an array", value: []any{[]any{int64(1)}}},
		{name: "object inside an array", value: []any{map[string]any{}}},
		{name: "NaN", value: math.NaN()},
		{name: "infinity", value: math.Inf(1)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := paramQueryText(tt.value)
			if !errors.Is(err, ErrUnconvertible) {
				t.Errorf("paramQueryText(%#v) error = %v, want ErrUnconvertible", tt.value, err)
			}
			if got != nil {
				t.Errorf("paramQueryText(%#v) = %q on error, want nil", tt.value, got)
			}
		})
	}
}
