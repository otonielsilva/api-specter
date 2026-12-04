package generator

import (
	"log/slog"
	"maps"
	"slices"

	"github.com/otonielsilva/api-specter/internal/contract"
)

// Variant is one input of a request set to one of its boundary values. It holds
// only what changed: the executor applies it on top of the base request, the
// valid one it builds with no boundary, so a finding points at a single input.
type Variant struct {
	// In is where the input goes: "path", "query", "header" or "body". It is a
	// string and not a contract.ParamIn because the body is not a parameter.
	In string
	// Name is the name of the parameter or of the property of the body.
	Name string
	// Value is one of the values Boundaries returns for the schema of the input.
	Value any
}

// Variants returns the boundary values of every input of an operation, one
// Variant per value: the parameters in the order of the contract, then the
// first-level properties of an object body, sorted by name. Only one input
// changes per Variant; the inputs are never combined.
//
// An input that cannot be varied is skipped and the others still vary: a cookie,
// a type Boundaries does not support, a pattern or a format, and a schema whose
// range is impossible. The last one is a broken contract, so it is logged as a
// warning. A body that is not an object has no variants.
func Variants(params []contract.Param, body *contract.Schema) ([]Variant, error) {
	var variants []Variant

	for _, param := range params {
		in, name := string(param.In), param.Name

		if param.In == contract.ParamInCookie {
			slog.Debug("Cookie parameter not supported yet")
			continue
		}

		v, err := variant(in, name, param.Schema)
		if err != nil {
			slog.Warn("skipping input", "name", name, "error", err)
			continue
		}

		variants = append(variants, v...)
	}

	// Only the first level of an object body varies. A body of another type has
	// no named input to change.
	if body != nil && body.Type == contract.SchemaTypeObject {
		// Sorted, because a map has no order and the list must be the same on
		// every run.
		for _, name := range slices.Sorted(maps.Keys(body.Properties)) {
			v, err := variant("body", name, body.Properties[name])
			if err != nil {
				slog.Warn("skipping input", "name", name, "error", err)
				continue
			}

			variants = append(variants, v...)
		}
	}

	return variants, nil
}

// variant returns one Variant for each boundary value of sch, all of the input
// named name in place in. It returns the error of Boundaries as it is, and the
// caller decides whether to skip the input.
func variant(in string, name string, sch *contract.Schema) ([]Variant, error) {
	var variant []Variant

	boundaries, err := Boundaries(sch)
	if err != nil {
		return variant, err
	}
	for _, b := range boundaries {
		variant = append(variant, Variant{In: in, Name: name, Value: b})
	}

	return variant, nil
}
