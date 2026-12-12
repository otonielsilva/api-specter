package executor

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/otonielsilva/api-specter/internal/contract"
	"github.com/otonielsilva/api-specter/internal/oracle"
	"github.com/otonielsilva/api-specter/internal/plan"
)

// getOps returns a plan and a contract with one enabled GET per path, in the
// order given.
func getOps(paths ...string) (*plan.Plan, *contract.Contract) {
	p := &plan.Plan{Operations: map[string]plan.Operator{}}
	c := &contract.Contract{}

	for _, path := range paths {
		id := "GET " + path
		p.Order = append(p.Order, id)
		p.Operations[id] = plan.Operator{Enabled: true}
		c.Operations = append(c.Operations, contract.Operation{Method: contract.GET, Path: path})
	}

	return p, c
}

// Config.Budget is the most requests a run sends. Reaching it ends the run
// without an error, and 0 means no limit.
func TestRunBudget(t *testing.T) {
	tests := []struct {
		name   string
		budget int
		want   []string // what the server received, in order
	}{
		{name: "no limit", budget: 0, want: []string{"GET /a", "GET /b", "GET /c"}},
		{name: "stops after two", budget: 2, want: []string{"GET /a", "GET /b"}},
		{name: "stops after one", budget: 1, want: []string{"GET /a"}},
		{name: "equal to the number of operations", budget: 3, want: []string{"GET /a", "GET /b", "GET /c"}},
		{name: "above the number of operations", budget: 100, want: []string{"GET /a", "GET /b", "GET /c"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var (
				mu       sync.Mutex
				received []string
			)
			srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				mu.Lock()
				received = append(received, r.Method+" "+r.URL.Path)
				mu.Unlock()
			}))
			t.Cleanup(srv.Close)

			p, c := getOps("/a", "/b", "/c")

			_, err := New(Config{BaseURL: mustParse(t, srv.URL), Budget: tt.budget}).Run(context.Background(), p, c)
			if err != nil {
				t.Fatalf("Run() error = %v, want nil: the budget ends a run, it does not fail it", err)
			}

			mu.Lock()
			defer mu.Unlock()

			if !slices.Equal(received, tt.want) {
				t.Errorf("server received %q, want %q", received, tt.want)
			}
		})
	}
}

// The findings of the requests that were sent are returned when the budget
// runs out.
func TestRunBudgetKeepsTheFindings(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	p, c := getOps("/a", "/b", "/c")

	report, err := New(Config{
		BaseURL: mustParse(t, srv.URL),
		Budget:  2,
		Oracles: []oracle.Oracle{oracle.SimpleOracle{}},
	}).Run(context.Background(), p, c)
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}

	if len(report.Findings) != 2 {
		t.Errorf("Run() returned %d findings, want 2 (one per request sent): %+v", len(report.Findings), report.Findings)
	}
}

// Only a request that went out costs budget. An operation that is skipped (a
// path parameter without a value, a destructive operation, a disabled one)
// does not, so the budget is spent on requests that can find something.
func TestRunBudgetIsNotSpentBySkippedOperations(t *testing.T) {
	var (
		mu       sync.Mutex
		received []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		mu.Lock()
		received = append(received, r.Method+" "+r.URL.Path)
		mu.Unlock()
	}))
	t.Cleanup(srv.Close)

	c := &contract.Contract{Operations: []contract.Operation{
		{Method: contract.GET, Path: "/animals/{id}", Params: []contract.Param{{In: contract.ParamInPath, Name: "id", Required: true, Schema: &contract.Schema{Type: contract.SchemaTypeInteger}}}},
		{Method: contract.DELETE, Path: "/a"},
		{Method: contract.GET, Path: "/off"},
		{Method: contract.GET, Path: "/b"},
		{Method: contract.GET, Path: "/c"},
	}}
	p := &plan.Plan{
		Order: []string{"GET /animals/{id}", "DELETE /a", "GET /off", "GET /b", "GET /c"},
		Operations: map[string]plan.Operator{
			"GET /animals/{id}": {Enabled: true},                                      // no producer: skipped
			"DELETE /a":         {Enabled: true, Tags: []string{plan.TagDestructive}}, // skipped
			"GET /off":          {Enabled: false},                                     // skipped
			"GET /b":            {Enabled: true},
			"GET /c":            {Enabled: true},
		},
	}

	if _, err := New(Config{BaseURL: mustParse(t, srv.URL), Budget: 1}).Run(context.Background(), p, c); err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}

	mu.Lock()
	defer mu.Unlock()

	if want := []string{"GET /b"}; !slices.Equal(received, want) {
		t.Errorf("server received %q, want %q: three operations were skipped and the budget of 1 was still there for GET /b", received, want)
	}
}

// A request that was sent and failed in the transport still costs budget: the
// target was asked, and a budget exists to bound that.
func TestRunBudgetCountsFailedRequests(t *testing.T) {
	var calls int
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls++
		return nil, errors.New("connection refused")
	})}

	p, c := getOps("/a", "/b", "/c")

	_, err := New(Config{BaseURL: mustParse(t, "http://target.invalid"), Client: client, Budget: 2}).Run(context.Background(), p, c)
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}

	if calls != 2 {
		t.Errorf("the client was called %d times, want 2", calls)
	}
}

// roundTripFunc is an http.RoundTripper made of a function.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
