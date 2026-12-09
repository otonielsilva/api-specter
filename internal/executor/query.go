package executor

import (
	"fmt"
	"net/url"

	"github.com/otonielsilva/api-specter/internal/contract"
	"github.com/otonielsilva/api-specter/internal/generator"
)

// baseQuery returns the query of the base request: every required query
// parameter with its minimal value, and no optional one.
func baseQuery(op contract.Operation) (url.Values, error) {
	q := url.Values{}
	for _, param := range op.Params {
		if param.In != contract.ParamInQuery || !param.Required {
			continue
		}

		value, err := generator.Minimal(param.Schema)
		if err != nil {
			return nil, fmt.Errorf("query %q: %w", param.Name, err)
		}
		// an empty array sends nothing: one item keeps the parameter
		if items, ok := value.([]any); ok && len(items) == 0 && param.Schema.Items != nil {
			item, err := generator.Minimal(param.Schema.Items)
			if err != nil {
				return nil, fmt.Errorf("query %q item: %w", param.Name, err)
			}
			value = []any{item}
		}
		texts, err := paramQueryText(value)
		if err != nil {
			return nil, fmt.Errorf("query %q: %w", param.Name, err)
		}
		q[param.Name] = texts
	}
	return q, nil
}
