package executor

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/otonielsilva/api-specter/internal/contract"
	"github.com/otonielsilva/api-specter/internal/oracle"
	"github.com/otonielsilva/api-specter/internal/plan"
)

// A run cancelled among the variants keeps the status of the operation, whose
// base got a response, does not judge the variant that was cut short, and
// still returns the error when there is no operation left.
func TestRunCancelledAmongVariants(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			w.WriteHeader(http.StatusOK)
			return
		}
		// The server only notices that the client left once the body was read.
		_, _ = io.Copy(io.Discard, r.Body)
		cancel()
		<-r.Context().Done()
	}))
	defer srv.Close()

	op := contract.Operation{
		Method: contract.POST,
		Path:   "/things",
		Bodies: map[string]*contract.Schema{jsonMedia: {
			Type:     contract.SchemaTypeObject,
			Required: []string{"size"},
			Properties: map[string]*contract.Schema{
				"size": zeroToOne(),
			},
		}},
	}
	id := op.BuildID()
	p := &plan.Plan{Order: []string{id}, Operations: map[string]plan.Operator{id: {Enabled: true}}}
	c := &contract.Contract{Operations: []contract.Operation{op}}

	e := New(Config{BaseURL: mustParse(t, srv.URL), Boundaries: true, Oracles: []oracle.Oracle{oracle.SimpleOracle{}}})
	report, err := e.Run(ctx, p, c)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run() error = %v, want context.Canceled", err)
	}
	if got := hits.Load(); got != 2 {
		t.Errorf("server received %d requests, want the base and one variant", got)
	}
	if len(report.Findings) != 0 {
		t.Errorf("Findings = %+v, want none", report.Findings)
	}
	if len(report.Operations) != 1 || report.Operations[0].Status != StatusPassed {
		t.Errorf("Operations = %+v, want one passed", report.Operations)
	}
}
