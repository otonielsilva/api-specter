package generator

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/otonielsilva/api-specter/internal/contract"
)

// magicIntegers are the edges of the integer types an API commonly stores a
// number in: the last value that fits and the first one that does not. The
// schema does not declare them, so only a test can find an overflow there.
var magicIntegers = []int64{
	math.MinInt8 - 1, math.MinInt8,
	math.MinInt16 - 1, math.MinInt16,
	math.MinInt32 - 1, math.MinInt32,
	math.MaxInt64,
	-1, 0, 1,
	math.MaxInt8, math.MaxInt8 + 1,
	math.MaxUint8, math.MaxUint8 + 1,
	math.MaxInt16, math.MaxInt16 + 1,
	math.MaxUint16, math.MaxUint16 + 1,
	math.MaxInt32, math.MaxInt32 + 1,
}

const (
	minInt64Float = -(1 << 63) // minimum value in float that fits in int64
	maxInt64Float = 1 << 63    // the first float64 that no longer fits in an int64
)

// Boundaries returns the integers at the edges of what s accepts, in
// ascending order and without duplicates. Only valid values are returned: the
// edges of the schema (minimum, minimum+1, maximum-1, maximum) and the edges of
// common integer types that fall inside the schema's range. It returns nil for
// a schema that is not an integer.
func Boundaries(s *contract.Schema) ([]any, error) {
	if s == nil {
		return nil, errors.New("generator: nil schema")
	}
	// For now only integers are handled.
	if s.Type != contract.SchemaTypeInteger {
		return nil, nil
	}

	// The range of integers the schema accepts. A missing bound is infinite.
	lo, hi := math.Inf(-1), math.Inf(1)
	if s.Min != nil {
		lo = math.Ceil(*s.Min)
	}
	if s.Max != nil {
		hi = math.Floor(*s.Max)
	}
	if lo > hi || lo >= maxInt64Float || hi < minInt64Float {
		return nil, fmt.Errorf("generator: no integer between %v and %v", lo, hi)
	}

	candidates := slices.Clone(magicIntegers)
	// A missing bound adds no candidate. The conversion to int64 only happens
	if fitsInt64(lo) {
		candidates = append(candidates, int64(lo), int64(lo)+1)
	}
	if fitsInt64(hi) {
		candidates = append(candidates, int64(hi)-1, int64(hi))
	}

	var edges []int64
	for _, v := range candidates {
		if float64(v) >= lo && float64(v) <= hi {
			edges = append(edges, v)
		}
	}
	slices.Sort(edges)
	edges = slices.Compact(edges)

	// []int64 does not convert to []any, so copy element by element.
	out := make([]any, len(edges))
	for i, v := range edges {
		out[i] = v
	}
	return out, nil
}

// fitsInt64 reports whether x can be converted to an int64.
func fitsInt64(x float64) bool { return x >= minInt64Float && x < maxInt64Float }
