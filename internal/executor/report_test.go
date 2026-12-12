package executor

import (
	"context"
	"net/http"
	"reflect"
	"testing"

	"github.com/otonielsilva/api-specter/internal/contract"
	"github.com/otonielsilva/api-specter/internal/oracle"
	"github.com/otonielsilva/api-specter/internal/plan"
)

// Run reports every operation of the plan, in the order of the plan, with
// what happened to it: passed (sent, no finding), failed (at least one
// finding, from the base or from a variant) or skipped, with the reason. The
// findings say what is wrong; the operations say how much of the API was
// actually tested, which the findings alone cannot.
//
// Only Status and Reason are compared: Detail is free text for the user (the
// error that caused the skip) and is not part of the contract of Run.
func TestRunReportsEveryOperation(t *testing.T) {
	ok := func(int, *http.Request) (int, string) { return http.StatusOK, "{}" }
	serverError := func(int, *http.Request) (int, string) { return http.StatusInternalServerError, "{}" }

	tests := []struct {
		name  string
		setup func() (*plan.Plan, *contract.Contract)
		cfg   Config
		reply func(n int, r *http.Request) (int, string)
		want  []OperationResult
	}{
		{
			name:  "passed: sent and no finding",
			setup: getAnimals,
			reply: ok,
			want:  []OperationResult{{ID: "GET /animals", Status: StatusPassed}},
		},
		{
			name:  "failed: the base has a finding",
			setup: getAnimals,
			reply: serverError,
			want:  []OperationResult{{ID: "GET /animals", Status: StatusFailed}},
		},
		{
			// The base answers 201, the variant (the second request) 500.
			name: "failed: only a variant has a finding",
			setup: func() (*plan.Plan, *contract.Contract) {
				return onePost(object([]string{"age"}, map[string]*contract.Schema{"age": zeroToOne()}))
			},
			cfg: Config{Boundaries: true},
			reply: func(n int, _ *http.Request) (int, string) {
				if n == 1 {
					return http.StatusCreated, "{}"
				}
				return http.StatusInternalServerError, "{}"
			},
			want: []OperationResult{{ID: "POST /animals", Status: StatusFailed}},
		},
		{
			name: "skipped: disabled in the plan",
			setup: func() (*plan.Plan, *contract.Contract) {
				p, c := getOps("/a", "/b")
				p.Operations["GET /b"] = plan.Operator{Enabled: false}
				return p, c
			},
			reply: ok,
			want: []OperationResult{
				{ID: "GET /a", Status: StatusPassed},
				{ID: "GET /b", Status: StatusSkipped, Reason: SkipDisabled},
			},
		},
		{
			name: "skipped: destructive without the flag",
			setup: func() (*plan.Plan, *contract.Contract) {
				p, c := getOps("/a")
				p.Operations["GET /a"] = plan.Operator{Enabled: true, Tags: []string{plan.TagDestructive}}
				return p, c
			},
			reply: ok,
			want:  []OperationResult{{ID: "GET /a", Status: StatusSkipped, Reason: SkipDestructive}},
		},
		{
			// The producer answers 400, so the Pool has no id for the path.
			name:  "skipped: no value for a path parameter",
			setup: postThenGet,
			reply: func(int, *http.Request) (int, string) { return http.StatusBadRequest, "{}" },
			want: []OperationResult{
				{ID: "POST /animals", Status: StatusFailed},
				{ID: "GET /animals/{id}", Status: StatusSkipped, Reason: SkipMissingValue},
			},
		},
		{
			name: "skipped: the request cannot be built",
			setup: func() (*plan.Plan, *contract.Contract) {
				return onePost(&contract.Schema{Type: "foo"}) // Minimal returns an error
			},
			reply: ok,
			want:  []OperationResult{{ID: "POST /animals", Status: StatusSkipped, Reason: SkipUnbuildable}},
		},
		{
			name:  "skipped: the budget is spent",
			setup: func() (*plan.Plan, *contract.Contract) { return getOps("/a", "/b", "/c") },
			cfg:   Config{Budget: 1},
			reply: ok,
			want: []OperationResult{
				{ID: "GET /a", Status: StatusPassed},
				{ID: "GET /b", Status: StatusSkipped, Reason: SkipBudget},
				{ID: "GET /c", Status: StatusSkipped, Reason: SkipBudget},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, _ := recordingServer(t, tt.reply)
			p, c := tt.setup()
			cfg := tt.cfg
			cfg.BaseURL = mustParse(t, srv.URL)
			cfg.Oracles = []oracle.Oracle{oracle.SimpleOracle{}}

			report, err := New(cfg).Run(context.Background(), p, c)
			if err != nil {
				t.Fatalf("Run() error = %v, want nil", err)
			}

			got := make([]OperationResult, len(report.Operations))
			for i, r := range report.Operations {
				got[i] = OperationResult{ID: r.ID, Status: r.Status, Reason: r.Reason}
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Run() operations = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// A skipped operation carries the error that caused it, so the user can see
// which value was missing without --verbose.
func TestRunReportsWhyItSkipped(t *testing.T) {
	srv, _ := recordingServer(t, func(int, *http.Request) (int, string) { return http.StatusBadRequest, "{}" })
	p, c := postThenGet()

	report, err := New(Config{BaseURL: mustParse(t, srv.URL)}).Run(context.Background(), p, c)
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}

	if len(report.Operations) != 2 {
		t.Fatalf("Run() reported %d operations, want 2", len(report.Operations))
	}
	if got := report.Operations[1]; got.Detail == "" {
		t.Errorf("skipped operation %+v has no Detail, want the error that caused the skip", got)
	}
}

// postThenGet is POST /animals, which produces the id, then
// GET /animals/{id}, which needs it.
func postThenGet() (*plan.Plan, *contract.Contract) {
	const (
		post = "POST /animals"
		get  = "GET /animals/{id}"
	)
	c := &contract.Contract{Operations: []contract.Operation{
		{Method: contract.POST, Path: "/animals"},
		{
			Method: contract.GET,
			Path:   "/animals/{id}",
			Params: []contract.Param{{In: contract.ParamInPath, Name: "id", Required: true, Schema: &contract.Schema{Type: contract.SchemaTypeInteger}}},
		},
	}}
	p := &plan.Plan{
		Order: []string{post, get},
		Operations: map[string]plan.Operator{
			post: {Enabled: true},
			get: {Enabled: true, Requires: []plan.Requirement{{
				Param:     "id",
				In:        plan.Path,
				Producers: []plan.Producer{{Op: post, From: "response.body.id", Match: plan.MatchID}},
			}}},
		},
	}
	return p, c
}

// When the budget runs out among the variants of an operation, that
// operation was sent (its base and some variants), so it is passed or failed
// by its findings like any other; only the operations after it are skipped
// for the budget. The variants that do not fit are not sent.
//
// POST /animals has a base and two variants (age 1, name "a"), so a budget
// of 2 sends the base and one variant.
func TestRunReportsBudgetSpentInTheVariants(t *testing.T) {
	tests := []struct {
		name  string
		reply func(n int, r *http.Request) (int, string)
		want  Status // of POST /animals
	}{
		{
			name:  "the variants sent have no finding",
			reply: func(int, *http.Request) (int, string) { return http.StatusCreated, "{}" },
			want:  StatusPassed,
		},
		{
			name: "a variant sent has a finding",
			reply: func(n int, _ *http.Request) (int, string) {
				if n == 1 {
					return http.StatusCreated, "{}"
				}
				return http.StatusInternalServerError, "{}"
			},
			want: StatusFailed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, received := recordingServer(t, tt.reply)
			p, c := onePost(object([]string{"age", "name"}, map[string]*contract.Schema{"age": zeroToOne(), "name": oneChar()}))
			const next = "GET /next"
			p.Order = append(p.Order, next)
			p.Operations[next] = plan.Operator{Enabled: true}
			c.Operations = append(c.Operations, contract.Operation{Method: contract.GET, Path: "/next"})

			report, err := New(Config{
				BaseURL:    mustParse(t, srv.URL),
				Budget:     2,
				Boundaries: true,
				Oracles:    []oracle.Oracle{oracle.SimpleOracle{}},
			}).Run(context.Background(), p, c)
			if err != nil {
				t.Fatalf("Run() error = %v, want nil", err)
			}

			if got := len(received()); got != 2 {
				t.Errorf("server received %d requests, want 2 (the base and one variant)", got)
			}
			got := make([]OperationResult, len(report.Operations))
			for i, r := range report.Operations {
				got[i] = OperationResult{ID: r.ID, Status: r.Status, Reason: r.Reason}
			}
			want := []OperationResult{
				{ID: "POST /animals", Status: tt.want},
				{ID: next, Status: StatusSkipped, Reason: SkipBudget},
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("Run() operations = %+v, want %+v", got, want)
			}
		})
	}
}
