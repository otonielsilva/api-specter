package generator

import (
	"math"
	"reflect"
	"testing"

	"github.com/otonielsilva/api-specter/internal/contract"
)

// ints builds the []any that Boundaries returns. Every element is an int64:
// any(1) and any(int64(1)) are different values to reflect.DeepEqual.
func ints(v ...int64) []any {
	out := make([]any, len(v))
	for i, n := range v {
		out[i] = n
	}
	return out
}

// nums builds the []any that Boundaries returns for a number: every element is
// a float64, which reflect.DeepEqual tells apart from an int64.
func nums(v ...float64) []any {
	out := make([]any, len(v))
	for i, n := range v {
		out[i] = n
	}
	return out
}

func TestBoundaries(t *testing.T) {
	integer := func(minimum, maximum *float64) *contract.Schema {
		return &contract.Schema{Type: contract.SchemaTypeInteger, Min: minimum, Max: maximum}
	}

	tests := []struct {
		name    string
		schema  *contract.Schema
		want    []any
		wantErr bool
	}{
		// the zoo: age is {type: integer, minimum: 1} with no maximum
		{
			name:   "minimum only keeps the magic values above it (zoo age)",
			schema: integer(ptr(1.0), nil),
			want:   ints(1, 2, 127, 128, 255, 256, 32767, 32768, 65535, 65536, math.MaxInt32, math.MaxInt32+1, math.MaxInt64),
		},
		{
			name:   "maximum only",
			schema: integer(nil, ptr(100.0)),
			want:   ints(math.MinInt32-1, math.MinInt32, math.MinInt16-1, math.MinInt16, math.MinInt8-1, math.MinInt8, -1, 0, 1, 99, 100),
		},
		{
			name:   "no bounds returns every magic value",
			schema: integer(nil, nil),
			want: ints(
				math.MinInt32-1, math.MinInt32, math.MinInt16-1, math.MinInt16, math.MinInt8-1, math.MinInt8,
				-1, 0, 1, 127, 128, 255, 256, 32767, 32768, 65535, 65536, math.MaxInt32, math.MaxInt32+1, math.MaxInt64,
			),
		},
		{
			name:   "min and max edges, no duplicates",
			schema: integer(ptr(1.0), ptr(3.0)),
			want:   ints(1, 2, 3),
		},
		{
			name:   "min equals max gives one value",
			schema: integer(ptr(5.0), ptr(5.0)),
			want:   ints(5),
		},
		{
			name:   "magic values inside the range are kept",
			schema: integer(ptr(0.0), ptr(127.0)),
			want:   ints(0, 1, 126, 127),
		},
		{
			name:   "fractional bounds round inwards",
			schema: integer(ptr(2.5), ptr(4.5)),
			want:   ints(3, 4),
		},
		{
			name:   "negative range",
			schema: integer(ptr(-10.0), ptr(-5.0)),
			want:   ints(-10, -9, -6, -5),
		},
		{name: "maximum beyond int64 adds no candidate", schema: integer(nil, ptr(1e19)), want: ints(
			math.MinInt32-1, math.MinInt32, math.MinInt16-1, math.MinInt16, math.MinInt8-1, math.MinInt8,
			-1, 0, 1, 127, 128, 255, 256, 32767, 32768, 65535, 65536, math.MaxInt32, math.MaxInt32+1, math.MaxInt64,
		)},
		// float64(math.MaxInt64) is 2^63, which is already out of range for int64.
		{name: "maximum written as MaxInt64 adds no candidate", schema: integer(nil, ptr(float64(math.MaxInt64))), want: ints(
			math.MinInt32-1, math.MinInt32, math.MinInt16-1, math.MinInt16, math.MinInt8-1, math.MinInt8,
			-1, 0, 1, 127, 128, 255, 256, 32767, 32768, 65535, 65536, math.MaxInt32, math.MaxInt32+1, math.MaxInt64,
		)},
		{name: "minimum below int64 adds no candidate", schema: integer(ptr(-1e19), nil), want: ints(
			math.MinInt32-1, math.MinInt32, math.MinInt16-1, math.MinInt16, math.MinInt8-1, math.MinInt8,
			-1, 0, 1, 127, 128, 255, 256, 32767, 32768, 65535, 65536, math.MaxInt32, math.MaxInt32+1, math.MaxInt64,
		)},
		// No int64 is at least 1e19 or at most -1e19, so there is nothing to return.
		{name: "minimum above int64 is an error", schema: integer(ptr(1e19), nil), wantErr: true},
		{name: "maximum below int64 is an error", schema: integer(nil, ptr(-1e19)), wantErr: true},

		// errors, same rules as minimalInteger
		{name: "nil schema is an error", schema: nil, wantErr: true},
		{name: "minimum above maximum is an error", schema: integer(ptr(5.0), ptr(1.0)), wantErr: true},
		{name: "no integer between the bounds is an error", schema: integer(ptr(1.2), ptr(1.8)), wantErr: true},

		// types not handled yet
		{name: "string is not handled yet", schema: &contract.Schema{Type: contract.SchemaTypeString}, want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Boundaries(tt.schema)
			if (err != nil) != tt.wantErr {
				t.Fatalf("Boundaries() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Boundaries() = %v, want %v", got, tt.want)
			}
		})
	}
}

// above and below are the neighbours of x that a float64 can represent. A
// number needs them where an integer needs x+1: the value right above 0.5 is
// not 1.5.
func above(x float64) float64 { return math.Nextafter(x, math.Inf(1)) }
func below(x float64) float64 { return math.Nextafter(x, math.Inf(-1)) }

func TestBoundariesNumber(t *testing.T) {
	number := func(minimum, maximum *float64) *contract.Schema {
		return &contract.Schema{Type: contract.SchemaTypeNumber, Min: minimum, Max: maximum}
	}

	tests := []struct {
		name    string
		schema  *contract.Schema
		want    []any
		wantErr bool
	}{
		{
			name:   "no bounds returns only the magic values",
			schema: number(nil, nil),
			want:   nums(-1, 0, 1),
		},
		{
			name:   "minimum only: the minimum, its neighbour and the magic values above it",
			schema: number(ptr(0.5), nil),
			want:   nums(0.5, above(0.5), 1),
		},
		{
			name:   "maximum only",
			schema: number(nil, ptr(100.0)),
			want:   nums(-1, 0, 1, below(100), 100),
		},
		{
			name:   "min and max edges",
			schema: number(ptr(1.0), ptr(3.0)),
			want:   nums(1, above(1), below(3), 3),
		},
		{
			name:   "bounds are not rounded to integers",
			schema: number(ptr(2.5), ptr(4.5)),
			want:   nums(2.5, above(2.5), below(4.5), 4.5),
		},
		{
			name:   "min equals max gives one value",
			schema: number(ptr(0.5), ptr(0.5)),
			want:   nums(0.5),
		},
		{
			name:   "adjacent floats give two values, without duplicates",
			schema: number(ptr(1.0), ptr(above(1))),
			want:   nums(1, above(1)),
		},
		{
			name:   "negative range",
			schema: number(ptr(-2.5), ptr(-0.5)),
			want:   nums(-2.5, above(-2.5), -1, below(-0.5), -0.5),
		},
		{
			name:   "magic values inside the range are kept",
			schema: number(ptr(0.0), ptr(1.0)),
			want:   nums(0, above(0), below(1), 1),
		},
		{
			name:   "a minimum beyond int64 is still a valid number",
			schema: number(ptr(1e19), nil),
			want:   nums(1e19, above(1e19)),
		},
		{
			name:   "a maximum below int64 is still a valid number",
			schema: number(nil, ptr(-1e19)),
			want:   nums(below(-1e19), -1e19),
		},

		{name: "nil schema is an error", schema: nil, wantErr: true},
		{name: "minimum above maximum is an error", schema: number(ptr(5.0), ptr(1.0)), wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Boundaries(tt.schema)
			if (err != nil) != tt.wantErr {
				t.Fatalf("Boundaries() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Boundaries() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestBoundariesIsDeterministic(t *testing.T) {
	s := &contract.Schema{Type: contract.SchemaTypeInteger, Min: ptr(1.0)}

	first, err := Boundaries(s)
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		again, _ := Boundaries(s)
		if !reflect.DeepEqual(first, again) {
			t.Fatalf("Boundaries() changed between calls: %v then %v", first, again)
		}
	}
}
