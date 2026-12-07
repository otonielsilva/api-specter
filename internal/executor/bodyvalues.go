package executor

import (
	"fmt"
	"maps"
	"math"
	"strconv"

	"github.com/otonielsilva/api-specter/internal/contract"
	"github.com/otonielsilva/api-specter/internal/generator"
	"github.com/otonielsilva/api-specter/internal/plan"
)

// baseBody returns the body of the base request: the minimal value of schema
// with the values from the Pool set on it. A body that is not an object is
// returned as it is, unless there are values to set.
func baseBody(schema *contract.Schema, producer map[string]any) (any, error) {
	// The value comes first and the JSON after it, so a variant can change
	// one property of the value before it is encoded.
	base, err := generator.Minimal(schema)
	if err != nil {
		return nil, fmt.Errorf("build body: %w", err)
	}
	object, ok := base.(map[string]any)
	if !ok {
		if len(producer) > 0 {
			return nil, fmt.Errorf("build body: %d values from the Pool but the body is not an object", len(producer))
		}
		return base, nil // an array or a scalar is sent as it is
	}
	maps.Copy(object, producer)
	return object, nil
}

// bodyValues returns, for each body property the plan requires, the value to
// put in the body, keyed by the name of the property. It is nil when op has
// no JSON body.
//
// Producers are tried in the order of the plan and the first one whose value
// fits the schema of the property wins (bodyValue). When a property ends with
// no usable value, bodyValues returns an error that wraps ErrMissingParam and
// names it, so the caller skips the operation. A property the contract does
// not have means the plan is stale, and is an error too.
func bodyValues(op contract.Operation, operator plan.Operator, pool *Pool) (map[string]any, error) {
	bodyReplacements := make(map[string]any)

	if _, jsonBody := op.Bodies[jsonMedia]; !jsonBody {
		return nil, nil
	}

	for _, req := range operator.Requires {
		// Only a requirement in the body counts: the same name may also be asked
		// for in the path.
		if req.In != plan.Body {
			continue
		}

		sch, ok := op.Bodies[jsonMedia].Properties[req.Param]
		if !ok {
			return nil, fmt.Errorf("plan asks for body property %q that the contract does not have", req.Param)
		}

		for _, producer := range req.Producers {
			if value, found := pool.Get(Key{Op: producer.Op, From: producer.From}); found {
				val, bound := bodyValue(value, sch)

				if bound {
					bodyReplacements[req.Param] = val
					break
				}

			}
		}

		if _, ok := bodyReplacements[req.Param]; !ok {
			return nil, fmt.Errorf("%w: %q", ErrMissingParam, req.Param)
		}
	}

	return bodyReplacements, nil
}

// bodyValue returns value as the type the schema of the property asks for,
// and false when it does not fit: a fraction or a string for an integer.
//
// value comes from json.Unmarshal into an any, so a JSON number is a float64.
// The rules are the ones of paramPathString, but the result is a value for the
// body and not a text for the URL: an integer schema takes a whole float64 up
// to maxExact and gives an int64, the type Minimal and Boundaries use, so the
// base and its variants compare equal; a number schema takes a finite float64;
// a string schema takes a string, or a whole float64 written as text (many
// APIs declare a numeric id as a string); a boolean schema takes a bool.
// Anything else, including nil, objects, arrays and a nil schema, does not fit.
func bodyValue(value any, schema *contract.Schema) (any, bool) {
	if schema == nil {
		return nil, false
	}

	switch v := value.(type) {
	case float64:
		switch schema.Type {
		case contract.SchemaTypeInteger:
			if isExactInteger(v) {
				return int64(v), true
			}
		case contract.SchemaTypeNumber:
			if !math.IsNaN(v) && !math.IsInf(v, 0) {
				return v, true
			}
		case contract.SchemaTypeString:
			if isExactInteger(v) {
				return strconv.FormatInt(int64(v), 10), true
			}
		}
	case string:
		if schema.Type == contract.SchemaTypeString {
			return v, true
		}
	case bool:
		if schema.Type == contract.SchemaTypeBoolean {
			return v, true
		}
	}

	return nil, false
}
