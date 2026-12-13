package cli

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// A --header that is not "Name: value" is a usage error, found before any
// request is sent. The message names the flag but never repeats the value:
// a malformed header is still likely to hold a secret.
func TestRunCmdRejectsMalformedHeader(t *testing.T) {
	tests := []struct {
		name   string
		header string
		secret string // part of the flag that must not be printed
	}{
		{name: "no colon", header: "Authorization Bearer s3cr3t", secret: "s3cr3t"},
		{name: "no name", header: ": s3cr3t", secret: "s3cr3t"},
		{name: "space in the name", header: "X Api Key: s3cr3t", secret: "s3cr3t"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, received := headerServer(t)

			args := append(zooRunArgs(srv.URL), "--header", tt.header)
			var stdout, stderr bytes.Buffer
			err := runCmd(t.Context(), args, &stdout, &stderr)

			if !errors.Is(err, ErrUsage) {
				t.Fatalf("runCmd(--header %q) = %v, want ErrUsage", tt.header, err)
			}
			if got := len(received()); got != 0 {
				t.Errorf("server received %d requests, want 0", got)
			}
			if !strings.Contains(stderr.String(), "--header") {
				t.Errorf("stderr = %q, want it to name --header", stderr.String())
			}
			if out := stdout.String() + stderr.String() + err.Error(); strings.Contains(out, tt.secret) {
				t.Errorf("output repeats the value %q of a malformed header:\n%s", tt.secret, out)
			}
		})
	}
}

// The value of a --header never reaches the output or the logs, even with
// --verbose and with findings on every request. Only the requests carry it.
func TestRunCmdNeverPrintsHeaderValues(t *testing.T) {
	const secret = "s3cr3t-token-value"
	// The server fails everything, so every exchange becomes a finding and
	// every request is logged.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	args := append(zooRunArgs(srv.URL), "--verbose", "--header", "Authorization: Bearer "+secret)
	var stdout, stderr bytes.Buffer
	err := runCmd(t.Context(), args, &stdout, &stderr)

	if !errors.Is(err, ErrFindings) {
		t.Fatalf("runCmd = %v, want ErrFindings\nstderr: %s", err, stderr.String())
	}
	if !strings.Contains(stderr.String(), "calling endpoint") {
		t.Fatalf("stderr has no request log, so the test proves nothing:\n%s", stderr.String())
	}
	for name, out := range map[string]string{"stdout": stdout.String(), "stderr": stderr.String(), "error": err.Error()} {
		if strings.Contains(out, secret) {
			t.Errorf("%s contains the header value", name)
		}
	}
}

// zooRunArgs runs the zoo's reviewed plan against base.
func zooRunArgs(base string) []string {
	return []string{
		"--plan", filepath.Join("..", "plan", "testdata", "zoo.plan.json"),
		"--spec", filepath.Join("..", "zoo", "openapi.yaml"),
		"--base-url", base, "--seed", "1",
	}
}

// headerServer records the headers of every request and answers 200 with an
// empty object. runCmd sets the default logger; it is put back after the
// test.
func headerServer(t *testing.T) (*httptest.Server, func() []http.Header) {
	t.Helper()

	previous := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previous) })

	var (
		mu   sync.Mutex
		hits []http.Header
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits = append(hits, r.Header.Clone())
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{}"))
	}))
	t.Cleanup(srv.Close)

	return srv, func() []http.Header {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(hits)
	}
}
