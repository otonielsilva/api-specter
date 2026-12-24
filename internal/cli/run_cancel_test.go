package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// Ctrl+C cancels the context of the run. What was found until then is still
// printed, and the request that was in flight is not a finding: specter gave
// up on it, the API did not fail.
func TestRunCmdPrintsPartialReportWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	// The first request gets a 500, which is a finding. The second one cancels
	// the run and never gets a response.
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		// The server only notices that the client left once the body was read.
		_, _ = io.Copy(io.Discard, r.Body)
		cancel()
		<-r.Context().Done()
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	err := runCmd(ctx, zooRunArgs(srv.URL), &stdout, &stderr)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("runCmd() = %v, want context.Canceled\nstderr: %s", err, stderr.String())
	}
	if got := hits.Load(); got != 2 {
		t.Errorf("server received %d requests, want 2", got)
	}
	out := stdout.String()
	for _, want := range []string{"server error: status 500", "1 failed", ": cancelled"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "no response") {
		t.Errorf("the cancelled request was reported as a finding:\n%s", out)
	}
}
