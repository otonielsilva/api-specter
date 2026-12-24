package cli

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/otonielsilva/api-specter/internal/contract"
	"github.com/otonielsilva/api-specter/internal/executor"
	"github.com/otonielsilva/api-specter/internal/oracle"
	"github.com/otonielsilva/api-specter/internal/plan"
)

// runCmd implements "specter run".
func runCmd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var headerFlags headerFlag

	planFile := fs.String("plan", "", "path to the plan file")
	spec := fs.String("spec", "", "path to the OpenAPI document (overrides spec.path in the plan)")
	baseURL := fs.String("base-url", "", "base URL of the API under test (absolute http or https URL)")
	seed := fs.Int64("seed", 0, "seed for random choices (0 picks one from the clock and prints it)")
	budget := fs.Int("budget", 0, "maximum number of requests (0 means no limit)")
	verbose := fs.Bool("verbose", false, "log debug messages, such as each request, to stderr")
	timeout := fs.Duration("timeout", 0, "deadline of each request, such as 5s or 500ms (0 uses the default of 10s)")
	includeDestructive := fs.Bool("include-destructive", false, "also send the operations tagged destructive, such as DELETE")
	allowRemote := fs.Bool("allow-remote", false, "send requests to a target that is not on this machine (by default only loopback targets are allowed)")
	boundaries := fs.Bool("boundaries", true, "also send the boundary values of each input; false sends only the base request")

	fs.Var(&headerFlags, "header", "header sent on every request, as \"Name: value\"; repeat it for more headers (its value is never printed)")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return fmt.Errorf("run: %w: %w", ErrUsage, err)
	}

	if *planFile == "" {
		fmt.Fprintln(stderr, "run: --plan is required")
		fs.Usage()
		return fmt.Errorf("run: --plan is required: %w", ErrUsage)
	}

	if *baseURL == "" {
		fmt.Fprintln(stderr, "run: --base-url is required")
		fs.Usage()
		return fmt.Errorf("run: --base-url is required: %w", ErrUsage)
	}

	base, err := parseBaseURL(*baseURL)
	if err != nil {
		fmt.Fprintf(stderr, "run: --base-url: %v\n", err)
		fs.Usage()
		return fmt.Errorf("run: --base-url: %w: %w", ErrUsage, err)
	}

	if !*allowRemote && !isLoopBack(base) {
		fmt.Fprintf(stderr, "run: --base-url host %q is not local; pass --allow-remote to send requests to it\n", base.Hostname())
		fs.Usage()
		return fmt.Errorf("run: --allow-remote is required for the remote host %q: %w", base.Hostname(), ErrUsage)
	}

	if *budget < 0 {
		fmt.Fprintln(stderr, "run: --budget must not be negative")
		fs.Usage()
		return fmt.Errorf("run: --budget must not be negative: %w", ErrUsage)
	}

	if *timeout < 0 {
		fmt.Fprintln(stderr, "run: --timeout must not be negative")
		fs.Usage()
		return fmt.Errorf("run: --timeout must not be negative: %w", ErrUsage)
	}

	// The messages name the position of the --header, never its value: a
	// malformed header is still likely to hold a secret.
	headers := make(http.Header)
	for i, h := range headerFlags {
		name, value, ok := parseHeader(h)
		if !ok {
			fmt.Fprintf(stderr, "run: --header #%d must be \"Name: value\" with a valid name and value\n", i+1)
			fs.Usage()
			return fmt.Errorf("run: --header #%d is not \"Name: value\": %w", i+1, ErrUsage)
		}
		headers.Add(name, value)
	}

	setupLogger(stderr, *verbose)

	p, err := loadPlan(*planFile)
	if err != nil {
		return fmt.Errorf("run: %w", err)
	}

	err = plan.Validate(p) // Validate order of the plan file
	if err != nil {
		return fmt.Errorf("run: %w", err)
	}

	specPath := specLocation(*planFile, p.Spec.Path, *spec)

	doc, err := contract.ParseOpenAPI(ctx, specPath)
	if err != nil {
		return fmt.Errorf("run: %w", err)
	}

	// 0 means "pick one". The seed is printed so a failing run can be
	// replayed with --seed.
	runSeed := cmp.Or(*seed, time.Now().UnixNano())

	fmt.Fprintf(stdout, "plan %s: %d operations; spec %s: %d paths; target %s; seed %d; budget %d\n",
		*planFile, len(p.Order), specPath, len(doc.Operations), base, runSeed, *budget)

	client := &http.Client{
		Timeout: 30 * time.Second,
		Transport: &headerTransport{
			headers: headers,
			next:    http.DefaultTransport,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	config := executor.Config{
		BaseURL:        base,
		Seed:           runSeed,
		Budget:         *budget,
		Client:         client,
		RequestTimeout: *timeout,
		// Both judge every exchange: SimpleOracle is the baseline that ignores
		// the contract, ContractOracle is the one that reads it. A finding says
		// which oracle reported it.
		Oracles:            []oracle.Oracle{oracle.SimpleOracle{}, oracle.ContractOracle{}},
		IncludeDestructive: *includeDestructive,
		Boundaries:         *boundaries,
	}

	e := executor.New(config)

	report, err := e.Run(ctx, p, doc)
	// A run that stopped early, by Ctrl+C for example, still returns what it
	// found until then, so the report comes before the error.
	if err == nil || len(report.Operations) > 0 {
		printReport(stdout, report)
	}
	if err != nil {
		return fmt.Errorf("run: %w", err)
	}

	if len(report.Findings) > 0 {
		return fmt.Errorf("run: %d findings: %w", len(report.Findings), ErrFindings)
	}

	return nil
}

// printReport writes the findings, the count of operations by status and why
// each skipped operation was not sent.
func printReport(w io.Writer, report executor.Report) {
	for _, f := range report.Findings {
		fmt.Fprintf(w, "%s: %s: %s\n", f.Oracle, f.Operation, f.Message)
	}

	passed := 0
	failed := 0
	skipped := 0
	for _, op := range report.Operations {
		switch op.Status {
		case executor.StatusPassed:
			passed++
		case executor.StatusFailed:
			failed++
		case executor.StatusSkipped:
			skipped++
		}
	}
	fmt.Fprintf(w, "%d operations: %d passed, %d failed, %d skipped\n", len(report.Operations),
		passed, failed, skipped)
	// Every skipped operation says why, so the user sees what was not tested
	// without --verbose.
	for _, op := range report.Operations {
		if op.Status != executor.StatusSkipped {
			continue
		}
		line := fmt.Sprintf("skipped: %s: %s", op.ID, op.Reason)
		if op.Detail != "" {
			line += ": " + op.Detail
		}
		fmt.Fprintln(w, line)
	}
}

// isLoopBack reports whether u points to this machine: localhost, any
// *.localhost name (RFC 6761) or a loopback IP such as 127.0.0.1 or ::1.
// It judges the literal host and never resolves DNS, because a name can point
// to a loopback address today and elsewhere tomorrow (DNS rebinding), so any
// other name is treated as remote.
func isLoopBack(u *url.URL) bool {
	host := strings.ToLower(u.Hostname())

	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}

	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// setupLogger makes the default slog logger write to w, at debug level when
// verbose is set and at info level otherwise. The log goes to stderr so it
// never mixes with the report on stdout.
func setupLogger(w io.Writer, verbose bool) {
	level := slog.LevelInfo
	if verbose {
		level = slog.LevelDebug
	}

	slog.SetDefault(slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: level})))
}

// parseBaseURL checks that raw is an absolute http or https URL with a host.
// url.Parse alone is not enough: it accepts "localhost:8080" and reads
// "localhost" as the scheme, so the scheme and the host are checked here.
func parseBaseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("parse %q: %w", raw, err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%q is not an absolute http or https URL", raw)
	}
	return u, nil
}

// loadPlan opens the plan file and decodes it.
func loadPlan(path string) (*plan.Plan, error) {
	f, err := os.Open(path) //nolint:gosec // the path comes from --plan on purpose
	if err != nil {
		return nil, fmt.Errorf("open plan: %w", err)
	}
	defer f.Close()

	p, err := plan.Load(f)
	if err != nil {
		return nil, fmt.Errorf("load plan %s: %w", path, err)
	}

	return p, nil
}

// specLocation decides which spec file to read: the --spec flag wins; else
// the path stored in the plan, resolved from the plan's directory unless it
// is absolute.
func specLocation(planFile, inPlan, override string) string {
	switch {
	case override != "":
		return override
	case filepath.IsAbs(inPlan):
		return inPlan
	default:
		return filepath.Join(filepath.Dir(planFile), inPlan)
	}
}
