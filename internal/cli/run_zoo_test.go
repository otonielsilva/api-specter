package cli

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/otonielsilva/api-specter/internal/zoo"
)

// The exit criterion of M3 (docs/milestones.md), as a test: specter run walks
// the zoo's reviewed plan against the real zoo, every operation runs (none is
// skipped for a missing value) and the only finding is the one the zoo causes
// on purpose: the feedings answer 422 because the animal's species, built
// from a free-text schema, is not one the zoo feeds (experiment 001).
//
// The request counts are the ones of experiment 001. Without boundaries it is
// one request per operation of the plan, so a lower count means an operation
// was skipped. With boundaries the count also depends on the generator: when
// it changes on purpose, update the number here and in the experiment.
func TestRunCmdAgainstTheZoo(t *testing.T) {
	zooPlan := filepath.Join("..", "plan", "testdata", "zoo.plan.json")
	zooSpec := filepath.Join("..", "zoo", "openapi.yaml")
	const finding = "simple: POST /animals/{id}/feedings: expected a 2xx response, got 422"

	tests := []struct {
		name         string
		boundaries   string
		wantRequests int64
	}{
		{name: "base requests only", boundaries: "false", wantRequests: 15},
		{name: "with boundary variants", boundaries: "true", wantRequests: 98},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// A new handler is a new zoo, with its own empty stores.
			var requests atomic.Int64
			api := zoo.Handler()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				api.ServeHTTP(w, r)
			}))
			t.Cleanup(srv.Close)

			args := []string{
				"--plan", zooPlan, "--spec", zooSpec, "--base-url", srv.URL,
				"--include-destructive", "--seed", "1", "--boundaries=" + tt.boundaries,
			}
			var stdout, stderr bytes.Buffer
			err := runCmd(t.Context(), args, &stdout, &stderr)

			if !errors.Is(err, ErrFindings) {
				t.Fatalf("runCmd(%v) = %v, want ErrFindings\nstderr: %s", args, err, stderr.String())
			}
			// The first line is the summary of the run, the rest are findings.
			lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
			if got := lines[1:]; len(got) != 1 || got[0] != finding {
				t.Errorf("findings = %q, want only %q", got, finding)
			}
			if got := requests.Load(); got != tt.wantRequests {
				t.Errorf("zoo received %d requests, want %d", got, tt.wantRequests)
			}
		})
	}
}

// specter run judges every exchange with two oracles: SimpleOracle, the
// baseline that ignores the contract, and ContractOracle, which reads it.
//
// The target here is not the zoo but a fake server that answers 500 to every
// request; only the plan and the contract are the zoo's. The real zoo cannot
// prove that both oracles are on: its one finding is a 422, which
// SimpleOracle reports (not a 2xx) and ContractOracle does not (a 4xx can be
// a valid answer), so the test above stays green without ContractOracle. A
// 500 is a finding for both, and each signs its own line.
func TestRunCmdUsesBothOracles(t *testing.T) {
	zooPlan := filepath.Join("..", "plan", "testdata", "zoo.plan.json")
	zooSpec := filepath.Join("..", "zoo", "openapi.yaml")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	args := []string{"--plan", zooPlan, "--spec", zooSpec, "--base-url", srv.URL, "--seed", "1", "--boundaries=false"}
	var stdout, stderr bytes.Buffer
	err := runCmd(t.Context(), args, &stdout, &stderr)

	if !errors.Is(err, ErrFindings) {
		t.Fatalf("runCmd(%v) = %v, want ErrFindings\nstderr: %s", args, err, stderr.String())
	}
	// GET /animals is the first operation of the plan and needs no value.
	for _, want := range []string{
		"simple: GET /animals: expected a 2xx response, got 500",
		"contract: GET /animals: server error: status 500",
	} {
		if !strings.Contains(stdout.String(), want+"\n") {
			t.Errorf("stdout has no line %q\nstdout: %s", want, stdout.String())
		}
	}
	// No other oracle is on: every finding is one of the two.
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	for _, line := range lines[1:] {
		if !strings.HasPrefix(line, "simple: ") && !strings.HasPrefix(line, "contract: ") {
			t.Errorf("finding %q is not from simple or contract", line)
		}
	}
}
