package cli

import (
	"flag"
	"strings"

	"golang.org/x/net/http/httpguts"
)

// headerFlag collects the values of a repeatable --header flag, one
// "Name: value" string each time the flag is given, in order. The strings are
// kept as given; parseHeader checks them after the flags are parsed, so that
// an error message never repeats a value.
type headerFlag []string

// The compiler checks that headerFlag can be passed to flag.FlagSet.Var.
var _ flag.Value = (*headerFlag)(nil)

// String never shows the values: a header given on the command line usually
// holds a credential, and the flag package prints String in its messages.
func (h *headerFlag) String() string {
	return "<masked>"
}

// Set adds one value of --header. It accepts any string; parseHeader rejects
// the malformed ones.
func (h *headerFlag) Set(value string) error {
	*h = append(*h, value)
	return nil
}

// parseHeader splits a --header value "Name: value" at its first colon, so the
// value may hold colons of its own, and trims the spaces around both parts. It
// reports false when there is no colon, or when the name or the value would be
// refused by net/http when the request is sent. An empty value is accepted,
// as HTTP allows it.
func parseHeader(raw string) (name, value string, ok bool) {
	name, value, found := strings.Cut(raw, ":")
	if !found {
		return "", "", false
	}
	name = strings.TrimSpace(name)
	value = strings.TrimSpace(value)
	if !httpguts.ValidHeaderFieldName(name) || !httpguts.ValidHeaderFieldValue(value) {
		return "", "", false
	}
	return name, value, true
}
