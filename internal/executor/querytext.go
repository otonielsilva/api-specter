package executor

import (
	"fmt"
	"math"
	"strconv"
)

// paramQueryText returns the texts of a query parameter for a value that the
// generator built (Minimal or Boundaries): one text for a scalar, and one per
// item for an array, because an array in a query is the parameter repeated
// (style form, explode true, the OpenAPI default). An empty array gives no
// text, so the parameter is left out.
//
// The value is an int64, float64, string or bool, or an []any of those. It is
// not the float64 of a JSON response: a value from the Pool goes through
// paramPathString. Anything else, including nil, an object and an array inside
// an array, returns an error that wraps ErrUnconvertible, so the caller does
// not send a request that would only prove a fault of specter.
//
// The texts are not escaped: url.Values.Encode does it when the query is built.
func paramQueryText(value any) ([]string, error) {
	items, isArray := value.([]any)
	if !isArray {
		text, err := formatScalarText(value)
		if err != nil {
			return nil, err
		}
		return []string{text}, nil
	}

	texts := make([]string, 0, len(items))
	for _, item := range items {
		text, err := formatScalarText(item)
		if err != nil {
			return nil, err
		}
		texts = append(texts, text)
	}
	return texts, nil
}

// formatScalarText returns the text of one scalar value of a query parameter
// or a header.
// An int64 is written in base 10, a float64 in the shortest form that reads
// back as the same value and never in scientific notation (1e6 is "1000000"),
// a bool as "true" or "false", and a string as it is, the empty one included:
// unlike a path segment, start= is a valid query. NaN, the infinities and
// every other type return an error that wraps ErrUnconvertible.
func formatScalarText(value any) (string, error) {
	switch v := value.(type) {
	case string:
		return v, nil
	case int64:
		return strconv.FormatInt(v, 10), nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return "", fmt.Errorf("%w: %v", ErrUnconvertible, v)
		}
		return strconv.FormatFloat(v, 'f', -1, 64), nil
	case bool:
		return strconv.FormatBool(v), nil
	default:
		return "", fmt.Errorf("%w: %T", ErrUnconvertible, value)
	}
}
