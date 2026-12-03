package generator

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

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

var magicNumber = []float64{
	-1, 0, 1,
}

const (
	minInt64Float = -(1 << 63) // minimum value in float that fits in int64
	maxInt64Float = 1 << 63    // the first float64 that no longer fits in an int64
)

// Boundaries returns the values at the edges of what s accepts. Only valid
// values are returned, in ascending order (or length) and without duplicates.
//
//   - integer and number: the bounds, their neighbours and the edges of common
//     types that fall inside the range.
//   - string and array: the lengths minimum, minimum+1, maximum-1 and maximum.
//   - an enum: its values, whatever the type, as Minimal does.
//
// A string with a pattern or a format returns nil, because a string of a given
// length cannot be built to match it. So does an array without items.
func Boundaries(s *contract.Schema) ([]any, error) {
	if s == nil {
		return nil, errors.New("generator: nil schema")
	}
	// An enum lists the only values allowed, whatever the type.
	if len(s.Enum) > 0 {
		return slices.Clone(s.Enum), nil
	}

	switch s.Type {
	case contract.SchemaTypeInteger:
		return boundaryInteger(s)
	case contract.SchemaTypeNumber:
		return boundaryNumber(s)
	case contract.SchemaTypeString:
		return boundaryString(s)
	case contract.SchemaTypeArray:
		return boundaryArray(s)
	default:
		return nil, errors.New("generator: unsupported type")
	}
}

// boundaryNumber is boundaryInteger for a number: the bounds are not rounded and
// the neighbour of a bound is the next float64, not bound+1.
func boundaryNumber(s *contract.Schema) ([]any, error) {
	// The range of numbers the schema accepts. A missing bound is infinite.
	lo, hi := math.Inf(-1), math.Inf(1)
	if s.Min != nil {
		lo = *s.Min
	}
	if s.Max != nil {
		hi = *s.Max
	}
	if lo > hi {
		return nil, fmt.Errorf("generator: no number between %v and %v", lo, hi)
	}

	candidates := slices.Clone(magicNumber)
	// A missing bound adds no candidate: Nextafter(+-Inf) is +-Inf, and JSON
	// cannot carry it.
	if !math.IsInf(lo, 0) {
		candidates = append(candidates, lo, math.Nextafter(lo, math.Inf(1)))
	}
	if !math.IsInf(hi, 0) {
		candidates = append(candidates, math.Nextafter(hi, math.Inf(-1)), hi)
	}

	var edges []float64
	for _, v := range candidates {
		if v >= lo && v <= hi {
			edges = append(edges, v)
		}
	}
	slices.Sort(edges)
	edges = slices.Compact(edges)
	out := make([]any, len(edges))
	for i, v := range edges {
		out[i] = v
	}
	return out, nil
}

// boundaryInteger returns the edges of an integer schema: the bounds, their
// neighbours and the edges of the common integer types inside the range.
func boundaryInteger(s *contract.Schema) ([]any, error) {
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
	// A bound that is missing or beyond int64 adds no candidate. fitsInt64 is
	// false for +-Inf too, so the int64 conversion below never sees them.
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
	out := make([]any, len(edges))
	for i, v := range edges {
		out[i] = v
	}
	return out, nil
}

// fitsInt64 reports whether x can be converted to an int64.
func fitsInt64(x float64) bool { return x >= minInt64Float && x < maxInt64Float }

// maxGeneratedItems caps the length of a generated array, as maxGeneratedLength
// does for a string.
const maxGeneratedItems = 1 << 10

// boundaryString returns strings of the edge lengths of s, made of "a" as
// minimalString is.
func boundaryString(s *contract.Schema) ([]any, error) {
	// A string of a given length cannot be built to match a pattern or format.
	if s.Pattern != "" || s.Format != "" {
		return nil, nil
	}

	lengths, err := boundaryLengths("string", s.MinLength, s.MaxLength, maxGeneratedLength)
	if err != nil {
		return nil, err
	}

	out := make([]any, len(lengths))
	for i, n := range lengths {
		out[i] = strings.Repeat("a", int(n)) //nolint:gosec // n is at most maxGeneratedLength
	}
	return out, nil
}

// boundaryArray returns arrays of the edge lengths of s, each element the
// minimum value of the items schema.
func boundaryArray(s *contract.Schema) ([]any, error) {
	if s.Items == nil {
		return nil, nil
	}

	element, err := Minimal(s.Items)
	if err != nil {
		return nil, err
	}

	lengths, err := boundaryLengths("array", s.MinItems, s.MaxItems, maxGeneratedItems)
	if err != nil {
		return nil, err
	}

	out := make([]any, len(lengths))
	for i, n := range lengths {
		items := make([]any, n)
		for j := range items {
			items[j] = element
		}
		out[i] = items
	}
	return out, nil
}

// boundaryLengths returns the lengths minimum, minimum+1, maximum-1 and
// maximum that fit the bounds and the limit, in ascending order and without
// duplicates. A missing minimum is 0 and a missing maximum adds no candidate.
func boundaryLengths(kind string, minimum, maximum *uint64, limit uint64) ([]uint64, error) {
	var lo uint64
	if minimum != nil {
		lo = *minimum
	}
	if maximum != nil && lo > *maximum {
		return nil, fmt.Errorf("generator: %s minimum %d is above maximum %d", kind, lo, *maximum)
	}
	if lo > limit {
		return nil, fmt.Errorf("generator: %s minimum %d is above the limit of %d", kind, lo, limit)
	}

	candidates := []uint64{lo, lo + 1}
	if maximum != nil {
		// A maximum of 0 has no maximum-1: it would wrap around.
		if *maximum > 0 {
			candidates = append(candidates, *maximum-1)
		}
		candidates = append(candidates, *maximum)
	}

	var lengths []uint64
	for _, n := range candidates {
		if n >= lo && n <= limit && (maximum == nil || n <= *maximum) {
			lengths = append(lengths, n)
		}
	}
	slices.Sort(lengths)
	return slices.Compact(lengths), nil
}
