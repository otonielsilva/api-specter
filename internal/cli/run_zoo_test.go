package cli

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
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
// The run ends with a summary of the operations, so the user sees the
// criterion too: how many passed, failed and were skipped, and why each
// skipped one was. Without --include-destructive the two DELETEs are skipped,
// and the summary has to say so.
//
// The request counts are the ones of experiment 001. With boundaries the
// count also depends on the generator: when it changes on purpose, update the
// number here and in the experiment.
func TestRunCmdAgainstTheZoo(t *testing.T) {
	zooPlan := filepath.Join("..", "plan", "testdata", "zoo.plan.json")
	zooSpec := filepath.Join("..", "zoo", "openapi.yaml")
	const finding = "simple: POST /animals/{id}/feedings: expected a 2xx response, got 422"

	tests := []struct {
		name         string
		args         []string
		wantLines    []string // stdout after the first line, the plan summary
		wantRequests int64
	}{
		{
			name: "base requests only",
			args: []string{"--include-destructive", "--boundaries=false"},
			wantLines: []string{
				finding,
				"15 operations: 14 passed, 1 failed, 0 skipped",
			},
			wantRequests: 15,
		},
		{
			name: "with boundary variants",
			args: []string{"--include-destructive", "--boundaries=true"},
			wantLines: []string{
				finding,
				"15 operations: 14 passed, 1 failed, 0 skipped",
			},
			wantRequests: 98,
		},
		{
			name: "destructive operations left out",
			args: []string{"--boundaries=false"},
			wantLines: []string{
				finding,
				"15 operations: 12 passed, 1 failed, 2 skipped",
				"skipped: DELETE /animals/{id}: destructive",
				"skipped: DELETE /feeds/{id}: destructive",
			},
			wantRequests: 13,
		},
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

			args := append([]string{"--plan", zooPlan, "--spec", zooSpec, "--base-url", srv.URL, "--seed", "1"}, tt.args...)
			var stdout, stderr bytes.Buffer
			err := runCmd(t.Context(), args, &stdout, &stderr)

			if !errors.Is(err, ErrFindings) {
				t.Fatalf("runCmd(%v) = %v, want ErrFindings\nstderr: %s", args, err, stderr.String())
			}
			lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
			if got := lines[1:]; !slices.Equal(got, tt.wantLines) {
				t.Errorf("stdout after the plan line =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.wantLines, "\n"))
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
	// No other oracle is on: every finding is one of the two. The lines
	// after the findings are the summary of the operations.
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	for _, line := range lines[1:] {
		if strings.Contains(line, " operations: ") {
			break
		}
		if !strings.HasPrefix(line, "simple: ") && !strings.HasPrefix(line, "contract: ") {
			t.Errorf("finding %q is not from simple or contract", line)
		}
	}
}
