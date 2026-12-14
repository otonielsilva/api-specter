package cli

import (
	"net/http"
	"slices"
)

// headerTransport adds the --header values to every request a run sends: the
// base requests and their variants alike, so the executor does not need to
// know about them.
//
// It sets them on a copy of each request, never on the request it is given.
// That request still belongs to the executor, which keeps it for the oracles,
// the findings and the report, so it must never hold a credential.
type headerTransport struct {
	headers http.Header       // the --header values, already validated
	next    http.RoundTripper // sends the request; http.DefaultTransport in a run
}

// The compiler checks that headerTransport can be used as an http.Client's
// Transport.
var _ http.RoundTripper = (*headerTransport)(nil)

// RoundTrip sends a copy of req with the --header values set, replacing any
// value the request already had for the same name.
func (t *headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())

	for name, values := range t.headers {
		clone.Header[name] = slices.Clone(values)
	}
	return t.next.RoundTrip(clone)
}
