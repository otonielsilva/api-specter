package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/otonielsilva/api-specter/internal/plan"
)

func TestRun(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantErr    error
		wantStdout bool // usage goes to stdout for help, to stderr for errors
	}{
		{"no args", []string{}, ErrUsage, false},
		{"unknown command", []string{"bogus"}, ErrUsage, false},
		{"unknown command with flag", []string{"bogus", "--bogus"}, ErrUsage, false},
		{"flag as command", []string{"--run"}, ErrUsage, false},
		{"help", []string{"help"}, nil, true},
		{"-h", []string{"-h"}, nil, true},
		{"--help", []string{"--help"}, nil, true},
		{"version", []string{"version"}, nil, true},
		{"--version", []string{"--version"}, nil, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			err := Run(t.Context(), tt.args, &stdout, &stderr)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Run(%v) = %v, want %v", tt.args, err, tt.wantErr)
			}
			if got := stdout.Len() > 0; got != tt.wantStdout {
				t.Errorf("Run(%v) wrote to stdout = %v, want %v", tt.args, got, tt.wantStdout)
			}
		})
	}
}

func TestVersionCmd(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := Run(t.Context(), []string{"version"}, &stdout, &stderr); err != nil {
		t.Fatalf("Run(version) = %v, want nil", err)
	}
	// go test does not pass -ldflags, so version keeps its default.
	if got, want := stdout.String(), "dev\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	if stderr.Len() > 0 {
		t.Errorf("stderr = %q, want empty", stderr.String())
	}
}

func TestPlanCmd(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantErr    error
		wantStderr string // substring expected on stderr; "" skips the check
	}{
		{"help", []string{"-h"}, nil, "Usage of plan:"},
		{"missing --spec", []string{}, ErrUsage, "plan: --spec is required"},
		{"unknown flag", []string{"--unknow"}, ErrUsage, "flag provided but not defined: -unknow"},
		{"--spec without value", []string{"--spec"}, ErrUsage, "flag needs an argument: -spec"},
		{"missing spec file", []string{"--spec", filepath.Join(t.TempDir(), "nope.yaml")}, fs.ErrNotExist, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			err := planCmd(t.Context(), tt.args, &stdout, &stderr)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("planCmd(%v) = %v, wanted %v", tt.args, err, tt.wantErr)
			}
			if !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("planCmd(%v) stderr = %q, want it to contain %q", tt.args, stderr.String(), tt.wantStderr)
			}
		})
	}
}

func TestPlanCmdWritesPlan(t *testing.T) {
	specPath := filepath.Join(t.TempDir(), "spec.yaml")
	const doc = `openapi: 3.0.3
info: {title: t, version: "1"}
paths:
  /pets:
    get:
      responses: {"200": {description: ok}}
`
	if err := os.WriteFile(specPath, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Run("stdout", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if err := planCmd(t.Context(), []string{"--spec", specPath}, &stdout, &stderr); err != nil {
			t.Fatalf("planCmd = %v", err)
		}
		var got plan.Plan
		if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
			t.Fatalf("stdout is not a plan: %v\n%s", err, stdout.String())
		}
		if want := []string{"GET /pets"}; !reflect.DeepEqual(got.Order, want) {
			t.Errorf("Order = %v, want %v", got.Order, want)
		}
	})

	t.Run("--out writes the file and leaves stdout empty", func(t *testing.T) {
		outPath := filepath.Join(t.TempDir(), "plan.json")
		var stdout, stderr bytes.Buffer
		if err := planCmd(t.Context(), []string{"--spec", specPath, "--out", outPath}, &stdout, &stderr); err != nil {
			t.Fatalf("planCmd = %v", err)
		}
		if stdout.Len() != 0 {
			t.Errorf("stdout = %q, want empty", stdout.String())
		}
		f, err := os.Open(outPath) //nolint:gosec // outPath is a temp file made by this test
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := plan.Load(f); err != nil {
			t.Errorf("plan.Load(out) = %v", err)
		}
	})
}

// "specter plan" on the zoo spec is the M2 acceptance test: two runs give the
// same bytes, and the plan matches the golden zoo plan in everything Build
// derives (Spec and Generator are hand-written there) and passes Validate.
func TestPlanCmdZooMatchesGolden(t *testing.T) {
	const specPath = "../zoo/openapi.yaml"
	runPlan := func() []byte {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if err := planCmd(t.Context(), []string{"--spec", specPath}, &stdout, &stderr); err != nil {
			t.Fatalf("planCmd = %v\n%s", err, stderr.String())
		}
		return stdout.Bytes()
	}

	first := runPlan()
	if second := runPlan(); !bytes.Equal(first, second) {
		t.Fatalf("two runs wrote different plans:\n%s\n---\n%s", first, second)
	}

	got, err := plan.Load(bytes.NewReader(first))
	if err != nil {
		t.Fatalf("plan.Load(output) = %v", err)
	}
	f, err := os.Open("../plan/testdata/zoo.plan.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	want, err := plan.Load(f)
	if err != nil {
		t.Fatalf("plan.Load(golden) = %v", err)
	}

	if !reflect.DeepEqual(got.Order, want.Order) {
		t.Errorf("Order:\n got: %q\nwant: %q", got.Order, want.Order)
	}
	if !reflect.DeepEqual(got.Operations, want.Operations) {
		t.Errorf("Operations differ from the golden:\n got: %+v\nwant: %+v", got.Operations, want.Operations)
	}
	if !reflect.DeepEqual(got.SeedsNeeded, want.SeedsNeeded) {
		t.Errorf("SeedsNeeded = %+v, want %+v", got.SeedsNeeded, want.SeedsNeeded)
	}
	if !reflect.DeepEqual(got.Cycles, want.Cycles) {
		t.Errorf("Cycles = %+v, want %+v", got.Cycles, want.Cycles)
	}
	if err := plan.Validate(got); err != nil {
		t.Errorf("plan.Validate(output) = %v", err)
	}
}

// testBaseURL is a valid --base-url for the tests that fail before any
// request is sent. The tests that do send requests use an httptest server.
const testBaseURL = "http://127.0.0.1:8080"

func TestRunInvalidOrderOfPlan(t *testing.T) {
	var stdout, stderr bytes.Buffer

	args := []string{"--plan", "../plan/testdata/zoo_wrongorder.plan.json", "--base-url", testBaseURL}
	got := runCmd(t.Context(), args, &stdout, &stderr)
	if !errors.Is(got, plan.ErrInvalid) {
		t.Errorf("runCmd(wrong order) = %v, want %v", got, plan.ErrInvalid)
	}
}

func TestRunCmd(t *testing.T) {
	badPlan := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(badPlan, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	zooPlan := filepath.Join("..", "plan", "testdata", "zoo.plan.json")
	missing := filepath.Join(t.TempDir(), "nope")

	// The cases that get past the flag checks reach the executor and send
	// requests, so they go to a local server and never to a real API.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	target := srv.URL

	// This server answers with the status the contract documents for each
	// method, so the run ends without a finding.
	documented := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/healthz":
			w.WriteHeader(http.StatusNoContent)
			return
		case r.Method == http.MethodPost && !strings.HasSuffix(r.URL.Path, "/restock"):
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":1}`))
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(documented.Close)

	tests := []struct {
		name       string
		args       []string
		wantErr    error
		wantAnyErr bool   // an error that is not ErrUsage; wantErr is ignored
		wantStdout string // substring expected on stdout; "" skips the check
		wantStderr string // substring expected on stderr; "" skips the check
	}{
		{name: "help", args: []string{"-h"}, wantStderr: "Usage of run:"},
		{name: "missing --plan", args: []string{}, wantErr: ErrUsage, wantStderr: "run: --plan is required"},
		{name: "unknown flag", args: []string{"--unknow"}, wantErr: ErrUsage, wantStderr: "flag provided but not defined: -unknow"},
		{name: "--plan without value", args: []string{"--plan"}, wantErr: ErrUsage, wantStderr: "flag needs an argument: -plan"},
		{name: "--spec without value", args: []string{"--plan", zooPlan, "--spec"}, wantErr: ErrUsage, wantStderr: "flag needs an argument: -spec"},
		{name: "--base-url without value", args: []string{"--plan", zooPlan, "--base-url"}, wantErr: ErrUsage, wantStderr: "flag needs an argument: -base-url"},
		{name: "--budget without value", args: []string{"--plan", zooPlan, "--base-url", testBaseURL, "--budget"}, wantErr: ErrUsage, wantStderr: "flag needs an argument: -budget"},
		{name: "--seed without value", args: []string{"--plan", zooPlan, "--base-url", testBaseURL, "--seed"}, wantErr: ErrUsage, wantStderr: "flag needs an argument: -seed"},
		{name: "missing --base-url", args: []string{"--plan", zooPlan}, wantErr: ErrUsage, wantStderr: "run: --base-url is required"},
		{name: "--base-url without scheme", args: []string{"--plan", zooPlan, "--base-url", "localhost:8080"}, wantErr: ErrUsage, wantStderr: "run: --base-url:"},
		{name: "--base-url with ftp scheme", args: []string{"--plan", zooPlan, "--base-url", "ftp://example.com"}, wantErr: ErrUsage, wantStderr: "run: --base-url:"},
		{name: "--base-url without host", args: []string{"--plan", zooPlan, "--base-url", "http://"}, wantErr: ErrUsage, wantStderr: "run: --base-url:"},
		{name: "negative --budget", args: []string{"--plan", zooPlan, "--base-url", testBaseURL, "--budget", "-1"}, wantErr: ErrUsage, wantStderr: "run: --budget must not be negative"},
		{name: "missing plan file", args: []string{"--plan", missing + ".json", "--base-url", testBaseURL}, wantErr: fs.ErrNotExist},
		{name: "plan is not json", args: []string{"--plan", badPlan, "--base-url", testBaseURL}, wantAnyErr: true},
		{name: "missing spec file", args: []string{"--plan", zooPlan, "--base-url", testBaseURL, "--spec", missing + ".yaml"}, wantErr: fs.ErrNotExist},
		{name: "zoo plan", args: []string{"--plan", zooPlan, "--base-url", target}, wantErr: ErrFindings, wantStdout: "operations"},
		{name: "random seed is printed", args: []string{"--plan", zooPlan, "--base-url", target}, wantErr: ErrFindings, wantStdout: "seed "},
		{name: "--seed is printed back", args: []string{"--plan", zooPlan, "--base-url", target, "--seed", "42"}, wantErr: ErrFindings, wantStdout: "seed 42"},
		{name: "--budget is printed back", args: []string{"--plan", zooPlan, "--base-url", target, "--budget", "50"}, wantErr: ErrFindings, wantStdout: "budget 50"},
		{name: "no finding", args: []string{"--plan", zooPlan, "--base-url", documented.URL}, wantStdout: "operations"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			err := runCmd(t.Context(), tt.args, &stdout, &stderr)

			if tt.wantAnyErr {
				if err == nil || errors.Is(err, ErrUsage) {
					t.Fatalf("runCmd(%v) = %v, want a non-usage error", tt.args, err)
				}
			} else if !errors.Is(err, tt.wantErr) {
				t.Fatalf("runCmd(%v) = %v, want %v", tt.args, err, tt.wantErr)
			}
			if !strings.Contains(stdout.String(), tt.wantStdout) {
				t.Errorf("runCmd(%v) stdout = %q, want it to contain %q", tt.args, stdout.String(), tt.wantStdout)
			}
			if !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("runCmd(%v) stderr = %q, want it to contain %q", tt.args, stderr.String(), tt.wantStderr)
			}
		})
	}
}

func TestSpecLocation(t *testing.T) {
	tests := []struct {
		name     string
		planFile string
		inPlan   string
		override string
		want     string
	}{
		{"--spec wins", "plans/a.json", "spec.yaml", "other.yaml", "other.yaml"},
		{"--spec wins over absolute", "plans/a.json", "/abs/spec.yaml", "other.yaml", "other.yaml"},
		{"absolute path is kept", "plans/a.json", "/abs/spec.yaml", "", "/abs/spec.yaml"},
		{"relative to plan directory", "plans/a.json", "../spec.yaml", "", "spec.yaml"},
		{"plan in current directory", "a.json", "spec.yaml", "", "spec.yaml"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := specLocation(tt.planFile, tt.inPlan, tt.override)
			if got != tt.want {
				t.Errorf("specLocation(%q, %q, %q) = %q, want %q", tt.planFile, tt.inPlan, tt.override, got, tt.want)
			}
		})
	}
}

func TestParseBaseURL(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		wantErr bool
	}{
		{"http with port", "http://127.0.0.1:8080", false},
		{"https with path", "https://api.example.com/v1", false},
		{"host without scheme", "localhost:8080", true},
		{"ip without scheme", "127.0.0.1:8080", true},
		{"unsupported scheme", "ftp://example.com", true},
		{"no host", "http://", true},
		{"empty", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseBaseURL(tt.raw)
			if (err != nil) != tt.wantErr {
				t.Errorf("parseBaseURL(%q) error = %v, wantErr %v", tt.raw, err, tt.wantErr)
			}
		})
	}
}
