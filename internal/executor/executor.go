package executor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"time"

	"github.com/otonielsilva/api-specter/internal/contract"
	"github.com/otonielsilva/api-specter/internal/generator"
	"github.com/otonielsilva/api-specter/internal/oracle"
	"github.com/otonielsilva/api-specter/internal/plan"
)

// ErrNotImplemented is returned while the executor is only a skeleton.
var ErrNotImplemented = errors.New("executor: not implemented")

// ErrUnknownOperation is returned when the plan lists an operation that the
// contract does not have, which means the plan is stale.
var ErrUnknownOperation = errors.New("operation not in the contract")

// defaultRequestTimeout is the deadline of a request when
// Config.RequestTimeout is not set.
const defaultRequestTimeout = 10 * time.Second

// ErrNoBaseURL is returned when Config.BaseURL is nil.
var ErrNoBaseURL = errors.New("executor: no base URL")

// Config holds what a run needs besides the plan and the contract.
type Config struct {
	// BaseURL is the API under test.
	BaseURL *url.URL
	// Seed makes the random choices of a run reproducible.
	Seed int64
	// Budget is the maximum number of requests; 0 means no limit.
	Budget int
	// Client sends the requests. A nil Client means a default one with a
	// timeout, never http.DefaultClient.
	Client *http.Client
	// RequestTimeout is the deadline of each request. Zero or negative means
	// defaultRequestTimeout.
	RequestTimeout time.Duration
	// Oracles judge every exchange.
	Oracles []oracle.Oracle
	// IncludeDestructive sends the operations tagged plan.TagDestructive,
	// such as every DELETE. Without it they are skipped.
	IncludeDestructive bool
	// Boundaries makes Run send, after the base request
	// of each operation, one variant per boundary value of each input
	Boundaries bool
}

// Executor runs a plan against a target API.
type Executor struct {
	cfg Config
}

// New returns an Executor for cfg.
func New(cfg Config) *Executor {
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 30 * time.Second}
	}
	if cfg.RequestTimeout <= 0 {
		cfg.RequestTimeout = defaultRequestTimeout
	}
	return &Executor{cfg: cfg}
}

// Run walks the operations of the plan in its Order and returns what the
// oracles found.
//
// For each operation id in the order, Run will:
//
//  1. skip it when its Operator is not Enabled;
//  2. look up the operation in the contract, which has the parameters and
//     schemas;
//  3. fill each parameter: from a binding captured by an earlier response
//     when the plan has a Requirement for it, from a seed when it is in
//     SeedsNeeded, else from a generated value;
//  4. build the request against Config.BaseURL and send it with Config.Client
//     under a per-request deadline derived from ctx;
//  5. capture the values the plan expects from the response, so the
//     operations that depend on this one can use them;
//  6. hand the exchange (request and response) to every oracle and collect
//     the findings;
//  7. stop when Config.Budget requests were sent or ctx is cancelled. Only a
//     request that went out costs budget: a skipped operation does not.
//
// A failed request is not a failed run: transport errors and non-2xx
// responses are exchanges for the oracles to judge. Run returns an error
// only when it cannot continue.
//
// The Report is valid even when the error is not nil: it holds what was found
// until then. When ctx is cancelled, the operations that got no response are
// in it as SkipCancelled, and the request that was cut short is not judged:
// specter gave up on it, so it says nothing about the API.
func (e *Executor) Run(ctx context.Context, p *plan.Plan, c *contract.Contract) (Report, error) {
	report := Report{
		Findings:   []oracle.Finding{},
		Operations: []OperationResult{},
	}

	// Check the config before using it: a nil BaseURL would panic in do.
	if e.cfg.BaseURL == nil {
		return report, ErrNoBaseURL
	}

	// Not an error: the requests are still sent, but nothing judges them.
	if len(e.cfg.Oracles) == 0 {
		slog.Warn("no oracles configured, responses will not be judged")
	}

	// Index the contract once so each operation is a map lookup, not a scan
	// of the slice.
	byID := make(map[string]contract.Operation, len(c.Operations))
	for _, op := range c.Operations {
		byID[op.BuildID()] = op
	}

	producers := extract(p)
	pool := NewPool()

	// sent counts the requests that went out, for Config.Budget.
	sent := 0

	// skip records that operation id was not sent, and why. detail is the
	// error that caused it, or nil when the reason says it all.
	skip := func(id string, reason SkipReason, detail error) {
		result := OperationResult{ID: id, Status: StatusSkipped, Reason: reason}
		if detail != nil {
			result.Detail = detail.Error()
		}
		report.Operations = append(report.Operations, result)
	}

	// cancelled ends a cancelled run: it records the operations from index
	// from on as not sent and returns the partial report with the cause.
	cancelled := func(from int) (Report, error) {
		for _, rest := range p.Order[from:] {
			skip(rest, SkipCancelled, nil)
		}
		return report, fmt.Errorf("executor: %w", ctx.Err())
	}

	for i, id := range p.Order {
		// Stop when the run is cancelled; otherwise every remaining request
		// would fail and be reported as a finding.
		if ctx.Err() != nil {
			return cancelled(i)
		}

		// The budget is spent: stop and return what was found so far. Reaching
		// it is how a bounded run ends, not an error.
		if e.cfg.Budget > 0 && sent >= e.cfg.Budget {
			slog.Debug("budget spent, stopping", "budget", e.cfg.Budget)
			for _, rest := range p.Order[i:] {
				skip(rest, SkipBudget, nil)
			}
			break
		}

		operator := p.Operations[id]
		if !operator.Enabled {
			skip(id, SkipDisabled, nil)
			continue
		}

		if !e.cfg.IncludeDestructive && slices.Contains(operator.Tags, plan.TagDestructive) {
			slog.Debug("skipping destructive operation, use --include-destructive", "operation", id)
			skip(id, SkipDestructive, nil)
			continue
		}

		// A missing operation means the plan is stale against the spec.
		op, ok := byID[id]
		if !ok {
			return report, fmt.Errorf("executor: %w: %q", ErrUnknownOperation, id)
		}

		// An operation whose path parameters have no usable value is skipped:
		// the producer has not run, or failed, or its value does not fit. That
		// is the normal case of a run, so it is a debug line and not a warning.
		values, err := pathValues(op, operator, pool)
		if err != nil {
			slog.Debug("skipping operation", "operation", id, "error", err)
			skip(id, SkipMissingValue, err)
			continue
		}
		path, err := resolvePath(op.Path, values)
		if err != nil {
			slog.Debug("skipping operation", "operation", id, "error", err)
			skip(id, SkipMissingValue, err)
			continue
		}

		bodyValuesFromProducer, err := bodyValues(op, operator, pool)
		if err != nil {
			slog.Debug("skipping error in body values from producer", "operation", id, "error", err)
			skip(id, SkipMissingValue, err)
			continue
		}

		exchange := e.exchange(ctx, op, path, bodyValuesFromProducer, nil) //  Submits base request

		// A base request that cannot be built (body, query or header) is not
		// sent and costs no budget: the fault is specter's, not the API's.
		if exchange.Request == nil {
			slog.Debug("skipping operation", "operation", id, "error", exchange.Err)
			skip(id, SkipUnbuildable, exchange.Err)
			continue
		}
		// The run was cancelled while the request was in flight. A timeout of
		// the request itself does not get here: it only ends the context of do.
		if ctx.Err() != nil && exchange.Response == nil {
			return cancelled(i)
		}
		// A request handed to the client costs budget, even when the transport
		// then failed.
		sent++

		// The operation failed when it adds a finding, from the base or from
		// a variant.
		before := len(report.Findings)
		// interrupted is set when the run is cancelled among the variants.
		interrupted := false
		if exchange.Err != nil {
			// Not fatal: a transport error or a timeout is an exchange, and
			// the oracles judge it like any other.
			slog.Debug("request failed", "method", op.Method, "path", op.Path, "error", exchange.Err)
		}
		// Only a successful response has values worth capturing: the id in a
		// 4xx body does not exist. Response is nil on a transport error.
		successBase := exchange.Response != nil && exchange.Response.StatusCode/100 == 2
		if successBase {
			// An operation nobody depends on has no entry: producers[id] is a
			// nil slice and the loop does not run.
			for _, from := range producers[id] {
				valueResponse, foundResponse := lookup(exchange.Body, from)
				if foundResponse {
					pool.Put(Key{Op: op.BuildID(), From: from}, valueResponse)
				}
			}
		}
		report.Findings = append(report.Findings, e.judge(exchange)...)

		if e.cfg.Boundaries && successBase {
			variants, err := generator.Variants(op.Params, op.Bodies[jsonMedia])
			if err != nil {
				slog.Warn("failed to generate variants", "error", err)
			}

			toBeSent := []generator.Variant{}
			for _, v := range variants {
				// query, header and path variants are not built yet (b2, b3)
				if v.In != "body" {
					slog.Debug("variant not supported yet", "in", v.In, "name", v.Name)
					continue
				}
				// The base was already sent: this variant would repeat it.
				if sameAsBase(op, bodyValuesFromProducer, v) {
					continue
				}
				toBeSent = append(toBeSent, v)
			}

			if e.cfg.Budget > 0 && sent+len(toBeSent) > e.cfg.Budget {
				// What is left of the budget after the base. Never negative: the
				// top of the loop stops a run whose budget is already spent.
				fit := e.cfg.Budget - sent
				toBeSent = toBeSent[:fit]
			}
			for _, v := range toBeSent {
				ex := e.exchange(ctx, op, path, bodyValuesFromProducer, &v)
				if ctx.Err() != nil && ex.Response == nil {
					interrupted = true
					break
				}
				if ex.Request != nil {
					sent++
				}
				report.Findings = append(report.Findings, e.judge(ex)...)
			}
		}

		status := StatusPassed
		if len(report.Findings) > before {
			status = StatusFailed
		}
		report.Operations = append(report.Operations, OperationResult{ID: id, Status: status})

		// The base got a response, so this operation keeps its status and only
		// the ones after it were not sent.
		if interrupted {
			return cancelled(i + 1)
		}
	}

	return report, nil
}

// sameAsBase reports whether v sets an input to the value the base request
// already has, so sending it would only repeat the base.
func sameAsBase(op contract.Operation, producer map[string]any, v generator.Variant) bool {
	// Only the body is compared for now: query, header and path come later.
	if v.In != "body" {
		return false
	}
	base, err := baseBody(op.Bodies[jsonMedia], producer)
	if err != nil {
		return false
	}

	object, ok := base.(map[string]any)
	if !ok {
		return false
	}

	// An optional property is not in the base: present is false, so a variant
	// that adds it is never a repeat.
	got, present := object[v.Name]

	return present && reflect.DeepEqual(got, v.Value)
}

func (e *Executor) judge(exchange *oracle.Exchange) []oracle.Finding {
	found := []oracle.Finding{}
	for _, orc := range e.cfg.Oracles {
		found = append(found, orc.Check(exchange)...)
	}
	return found
}

func (e *Executor) exchange(ctx context.Context, op contract.Operation, path string, producer map[string]any, variant *generator.Variant) *oracle.Exchange {
	var exchange *oracle.Exchange

	// A request that cannot be built is not a failed run: the exchange has
	// no Request, so it costs no budget and the oracles ignore it.
	r, err := e.buildRequest(op, path, producer, variant)
	if err != nil {
		exchange = oracle.NewExchange(&op, nil, nil, err)
	} else {
		exchange = e.do(ctx, op, r)
	}
	return exchange
}

func (e *Executor) do(ctx context.Context, op contract.Operation, r *http.Request) *oracle.Exchange {
	// One deadline per request, so a slow endpoint cannot stall the run.
	ctx, cancel := context.WithTimeout(ctx, e.cfg.RequestTimeout)
	defer cancel()

	r = r.WithContext(ctx)
	slog.Debug("calling endpoint", "method", op.Method, "url", r.URL.String())

	start := time.Now()
	resp, err := e.cfg.Client.Do(r)
	if err != nil {
		return oracle.NewExchange(&op, r, nil, err)
	}
	defer resp.Body.Close()

	exchange := oracle.NewExchange(&op, r, resp, nil)

	slog.Debug("response received",
		"method", op.Method, "url", r.URL.String(),
		"status", resp.StatusCode, "duration", time.Since(start))

	return exchange
}

func (e *Executor) buildRequest(op contract.Operation, path string, producer map[string]any, variant *generator.Variant) (*http.Request, error) {
	u := (*url.URL).JoinPath(e.cfg.BaseURL, path)

	// Every required query parameter goes in the base with its minimal value.
	// When one cannot be built, nothing is sent, as with the body.
	q, err := baseQuery(op)
	if err != nil {
		return nil, fmt.Errorf("build query: %w", err)
	}
	u.RawQuery = q.Encode()

	// The contract says whether the operation takes a body. When the minimal
	// value cannot be built, nothing is sent: the exchange has no Request, so
	// the oracles ignore it, because the fault is specter's and not the API's.
	var body io.Reader
	schema, hasBody := op.Bodies[jsonMedia]
	if hasBody {
		base, err := baseBody(schema, producer)
		if err != nil {
			return nil, err
		}

		if variant != nil && variant.In == "body" {
			object, ok := base.(map[string]any)
			if !ok {
				return nil, errors.New("failed to generate variant")
			}
			object[variant.Name] = variant.Value
		}

		raw, err := json.Marshal(base)
		if err != nil {
			return nil, fmt.Errorf("build body: %w", err)
		}
		body = bytes.NewReader(raw)
	} else if op.BodyRequired {
		// The body is required but not in a media type we can build (v0 only
		// does JSON). Sending nothing would only get a 4xx, so skip it.
		return nil, fmt.Errorf("build body: %w", ErrUnsupportedMedia)
	}

	r, err := http.NewRequest(string(op.Method), u.String(), body) //nolint:noctx // do gives the request its context and deadline
	if err != nil {
		return nil, err
	}
	if hasBody {
		r.Header.Set("Content-Type", jsonMedia)
	}

	for _, param := range op.Params {
		// Only sending required parameters
		if !param.Required {
			continue
		}
		if param.In == contract.ParamInHeader {
			m, err := generator.Minimal(param.Schema)
			if err != nil {
				return nil, fmt.Errorf("build header %q: %w", param.Name, err)
			}
			h, err := formatScalarText(m)
			if err != nil {
				return nil, fmt.Errorf("build header %q: %w", param.Name, err)
			}
			r.Header.Set(param.Name, h)
		}
	}

	return r, nil
}

// jsonMedia is the only request media type the executor knows how to build.
const jsonMedia = "application/json"

// ErrUnsupportedMedia means an operation requires a request body in a media
// type other than JSON, which the executor cannot build yet.
var ErrUnsupportedMedia = errors.New("required request body is not application/json")
