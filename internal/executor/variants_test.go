package executor

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/otonielsilva/api-specter/internal/contract"
	"github.com/otonielsilva/api-specter/internal/oracle"
	"github.com/otonielsilva/api-specter/internal/plan"
)

// These tests are for Config.Boundaries: after the base request of an operation
// (the valid one Run already sends), Run sends one variant per boundary value of
// each input, changing one input at a time. Two schemas keep the lists short:
// zeroToOne has the edges 0 and 1, and oneChar has the edges "" and "a".

func zeroToOne() *contract.Schema {
	return &contract.Schema{Type: contract.SchemaTypeInteger, Min: ptr(0.0), Max: ptr(1.0)}
}

func oneChar() *contract.Schema {
	return &contract.Schema{Type: contract.SchemaTypeString, MaxLength: ptr(uint64(1))}
}

// hit is one request as the server saw it.
type hit struct {
	Method string
	Path   string // as on the wire, escaped
	Query  string // raw
	Header http.Header
	Body   []byte
}

// recordingServer records every request, in order, and answers each one with
// what reply returns for the request number n (the first is 1). A nil reply
// answers 201 with an empty object.
func recordingServer(t *testing.T, reply func(n int, r *http.Request) (status int, body string)) (*httptest.Server, func() []hit) {
	t.Helper()

	var (
		mu   sync.Mutex
		hits []hit
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)

		mu.Lock()
		hits = append(hits, hit{Method: r.Method, Path: r.URL.EscapedPath(), Query: r.URL.RawQuery, Header: r.Header.Clone(), Body: body})
		n := len(hits)
		mu.Unlock()

		status, answer := http.StatusCreated, "{}"
		if reply != nil {
			status, answer = reply(n, r)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(srv.Close)

	return srv, func() []hit {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(hits)
	}
}

// bodies decodes the body of every hit.
func bodies(t *testing.T, hits []hit) []map[string]any {
	t.Helper()

	out := make([]map[string]any, len(hits))
	for i, h := range hits {
		if err := json.Unmarshal(h.Body, &out[i]); err != nil {
			t.Fatalf("body %q of request %d is not a JSON object: %v", h.Body, i+1, err)
		}
	}
	return out
}

// lines is "METHOD path" of every hit.
func lines(hits []hit) []string {
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.Method + " " + h.Path
	}
	return out
}

// countOracle counts the exchanges it judges and reports none.
type countOracle struct{ n *atomic.Int32 }

func (countOracle) Name() string { return "count" }

func (o countOracle) Check(*oracle.Exchange) []oracle.Finding {
	o.n.Add(1)
	return nil
}

// runOne runs a plan against srv and fails the test on an error of the run.
func runOne(t *testing.T, srv *httptest.Server, cfg Config, p *plan.Plan, c *contract.Contract) {
	t.Helper()

	cfg.BaseURL = mustParse(t, srv.URL)
	if _, err := New(cfg).Run(context.Background(), p, c); err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
}

// onePost returns a plan and a contract with the single operation
// POST /animals, whose JSON body has the given schema.
func onePost(body *contract.Schema) (*plan.Plan, *contract.Contract) {
	const id = "POST /animals"

	p := &plan.Plan{
		Order:      []string{id},
		Operations: map[string]plan.Operator{id: {Enabled: true}},
	}
	c := &contract.Contract{Operations: []contract.Operation{{
		Method: contract.POST,
		Path:   "/animals",
		Bodies: map[string]*contract.Schema{"application/json": body},
	}}}

	return p, c
}

// oneGet returns a plan and a contract with the single operation GET /animals
// and the given parameters.
func oneGet(params ...contract.Param) (*plan.Plan, *contract.Contract) {
	p, c := getAnimals()
	c.Operations[0].Params = params
	return p, c
}

func object(required []string, props map[string]*contract.Schema) *contract.Schema {
	return &contract.Schema{Type: contract.SchemaTypeObject, Required: required, Properties: props}
}

// The base request goes first, then one request per boundary value of each
// property of the body, in the order of Variants. A variant that has the same
// value as the base is not sent: it would repeat the base.
func TestRunBoundariesBody(t *testing.T) {
	tests := []struct {
		name string
		body *contract.Schema
		want []map[string]any
	}{
		{
			// The base is {age: 0, name: ""}: the age 0 and the name "" are it.
			name: "one property changes at a time and the base is not repeated",
			body: object([]string{"age", "name"}, map[string]*contract.Schema{"age": zeroToOne(), "name": oneChar()}),
			want: []map[string]any{
				{"age": 0.0, "name": ""},
				{"age": 1.0, "name": ""},
				{"age": 0.0, "name": "a"},
			},
		},
		{
			// An optional property is not in the base, so even its first value
			// is a new request, and the variant adds the property.
			name: "optional property is added by its variants",
			body: object([]string{"age"}, map[string]*contract.Schema{"age": zeroToOne(), "species": oneChar()}),
			want: []map[string]any{
				{"age": 0.0},
				{"age": 1.0},
				{"age": 0.0, "species": ""},
				{"age": 0.0, "species": "a"},
			},
		},
		{
			name: "property without boundaries is left as it is",
			body: object([]string{"active", "age"}, map[string]*contract.Schema{
				"active": {Type: contract.SchemaTypeBoolean},
				"age":    zeroToOne(),
			}),
			want: []map[string]any{
				{"active": false, "age": 0.0},
				{"active": false, "age": 1.0},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, received := recordingServer(t, nil)
			p, c := onePost(tt.body)

			runOne(t, srv, Config{Boundaries: true}, p, c)

			if got := bodies(t, received()); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("server received bodies %v, want %v", got, tt.want)
			}
		})
	}
}

// A Config that does not set Boundaries is what the executor was before: one
// request per operation. The CLI is what turns it on, by default (--boundaries).
func TestRunWithoutBoundariesSendsOnlyTheBase(t *testing.T) {
	srv, received := recordingServer(t, nil)
	p, c := onePost(object([]string{"age"}, map[string]*contract.Schema{"age": zeroToOne()}))

	runOne(t, srv, Config{}, p, c)

	want := []map[string]any{{"age": 0.0}}
	if got := bodies(t, received()); !reflect.DeepEqual(got, want) {
		t.Errorf("server received bodies %v, want %v", got, want)
	}
}

// Every variant costs one request of the budget, and the run stops in the
// middle of an operation without an error.
func TestRunBoundariesBudget(t *testing.T) {
	tests := []struct {
		name   string
		budget int
		want   int // requests the server received
	}{
		{name: "no limit", budget: 0, want: 3},
		{name: "only the base", budget: 1, want: 1},
		{name: "the base and one variant", budget: 2, want: 2},
		{name: "exactly all", budget: 3, want: 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, received := recordingServer(t, nil)
			p, c := onePost(object([]string{"age", "name"}, map[string]*contract.Schema{"age": zeroToOne(), "name": oneChar()}))

			runOne(t, srv, Config{Boundaries: true, Budget: tt.budget}, p, c)

			if got := len(received()); got != tt.want {
				t.Errorf("server received %d requests, want %d", got, tt.want)
			}
		})
	}
}

// The variants only make sense after a valid base: when the base is not a 2xx,
// they would all answer the same error, so they are not sent.
func TestRunBoundariesSkippedWhenTheBaseFails(t *testing.T) {
	srv, received := recordingServer(t, func(int, *http.Request) (int, string) { return 400, "{}" })
	p, c := onePost(object([]string{"age"}, map[string]*contract.Schema{"age": zeroToOne()}))

	runOne(t, srv, Config{Boundaries: true}, p, c)

	if got := len(received()); got != 1 {
		t.Errorf("server received %d requests, want 1 (only the base)", got)
	}
}

// Every request, the base and the variants, is an exchange for the oracles.
func TestRunBoundariesAreJudged(t *testing.T) {
	srv, _ := recordingServer(t, nil)
	p, c := onePost(object([]string{"age", "name"}, map[string]*contract.Schema{"age": zeroToOne(), "name": oneChar()}))
	var judged atomic.Int32

	runOne(t, srv, Config{Boundaries: true, Oracles: []oracle.Oracle{countOracle{n: &judged}}}, p, c)

	if got := judged.Load(); got != 3 {
		t.Errorf("oracle judged %d exchanges, want 3", got)
	}
}
