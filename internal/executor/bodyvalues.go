package executor

import (
	"errors"
	"math"
	"strconv"

	"github.com/otonielsilva/api-specter/internal/contract"
	"github.com/otonielsilva/api-specter/internal/plan"
)

func bodyValues(op contract.Operation, operator plan.Operator, pool *Pool) (map[string]any, error) {
	bodyReplacements := make(map[string]any)

	if _, jsonBody := op.Bodies[jsonMedia]; !jsonBody {
		return nil, nil
	}

	for _, req := range operator.Requires {
		if req.In == plan.Body {

			producerFound := false
			for _, producer := range req.Producers {
				sch, ok := op.Bodies[jsonMedia].Properties[req.Param]
				if !ok {
					return nil, errors.New("malformed plan. Body field does not exits.	")
				}

				if value, found := pool.Get(Key{producer.Op, producer.From}); found {
					val, bound := bodyValue(value, sch)

					if bound {
						producerFound = true
						bodyReplacements[req.Param] = val
						break
					}

				}
			}

			if !producerFound {
				return nil, ErrMissingParam
			}
		}
	}

	return bodyReplacements, nil
}

// bodyValue returns value as the type the schema of the property asks for,
// and false when it does not fit: a fraction or a string for an integer.
//
// value comes from json.Unmarshal into an any, so a JSON number is a float64.
// The rules are the ones of paramString, but the result is a value for the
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
