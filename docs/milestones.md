# Milestones

Where specter stands, and what each step has to prove. A milestone is done
when its exit criterion holds against the bug zoo
([`internal/zoo/BUGS.md`](../internal/zoo/BUGS.md)), not when its code is
written. The zoo has 9 planted bugs; "found" means specter reports the bug as
a finding, not that a request happened to trigger it.

| | Milestone | State |
|---|---|---|
| M1 | Contract | Done |
| M2 | Plan | Done |
| M3 | Smoke run | Done |
| M4 | Boundary values and response oracle | In progress |
| | After M4 | Not started |

## M1. Contract

**Goal.** Read an OpenAPI 3.0 document, in JSON or YAML with every `$ref`
resolved, into a model of specter's own, so no other package depends on the
OpenAPI library.

**Done when.** The zoo's 15 operations load with their parameters, request
bodies, responses and schemas, in a deterministic order, and recursive
schemas do not loop.

**Evidence.** `internal/contract` (3191776, 9c979a5, 36a6a09, 1232c37).

## M2. Plan

**Goal.** `specter plan` writes a plan file: which operation produces the
values another one needs, and an order to run them in. The plan is a
reviewable artifact that the API owner can edit (ADR 0005).

**Done when.** The zoo's plan is deterministic (two runs give the same bytes)
and equal to the reviewed golden plan: dependencies found by the heuristic,
order by Kahn's algorithm with `DELETE`s last, cycles broken and recorded,
tags carried over and `DELETE`s tagged destructive.

**Evidence.** `internal/plan` (168b02c, 1d6aa4f, 7f34734, 9567098, 381ffca).

## M3. Smoke run

**Goal.** `specter run` walks the plan against a live API, serially and end to
end: every id comes from an earlier response, every exchange is judged by the
contract oracles, and the exit code tells CI whether something was found.

**Done when.** Every operation of the zoo runs, none is skipped for a missing
value, and the only findings left are ones the zoo causes on purpose. M3 does
not have to find planted bugs: zoo 0 of 9 is the expected result.

**State.** Done. The base request of every operation is valid for the
contract: path and body values from the Pool, minimal valid bodies, and every
required query parameter and header with its minimal value. Every exchange is
judged by `SimpleOracle` and `ContractOracle`. `--budget`, `--timeout`,
destructive operations skipped by default, loopback targets only by default,
exit code 3 on findings. The one finding left,
`POST /animals/{id}/feedings` answering `422`, comes from a business rule the
contract does not describe; see
[experiment 001](experiments/001-m3-smoke-run-against-the-zoo.md). The
required query parameters came from the Petstore
([experiment 002](experiments/002-petstore3.md)): the zoo has none, so
experiment 001 could not show they were missing.

The criterion is a test: `TestRunCmdAgainstTheZoo` runs the CLI with the
reviewed plan against the real zoo and expects every operation sent and that
one finding only; `TestRunCmdUsesBothOracles` checks that both oracles judge
the run.

The run ends with a summary of the operations (passed, failed, skipped) and
the reason for each skipped one, so the user of the CLI sees the criterion
too, not only the test. An operation whose base was sent is passed or failed
even when the budget cuts its variants short: how many variants fit is
decided before any is sent, so only the operations after it are skipped for
the budget.

**Evidence.** `internal/executor`, `internal/oracle` (77c2987, 29f4abe,
96a9501, 054ebd0, 7446823, 816e709, 31a4f0f), required query parameters and
headers (87a15af, 85516e2, 418285b), the end-to-end tests (61dbd03), the run
summary (1859123, 28e773b).

## M4. Boundary values and response oracle

**Goal.** Send the boundary values of every input, one input at a time on top
of the valid request, and judge what comes back, not only its status.

**Done when.** specter reports BUG-002 (an `age` of 128 comes back wrapped
through an `int8`) and BUG-007 (restock pushes the stock past its cap)
against the zoo.

**State.**
- Boundary values for integers, numbers, strings, arrays and enums.
- Body variants are sent by default (`--boundaries=false` turns them off):
  after the valid request of an operation, one request per boundary value of
  each body property. They already send the inputs of BUG-002 and BUG-007,
  and the zoo's answers show both bugs (experiment 001).

**Left.**
- A response-body oracle: the response must fit its schema and echo what was
  sent. This is what turns the requests above into findings.
- Query, header and path variants.
- `format` in the boundaries: an `int32` property gets edges up to `2^31-1`,
  not `2^63-1` (experiment 002).

**Evidence.** `internal/generator` (2c802e1, 0e7adf8, fffbdf0),
`internal/executor` (3dbc0cc, 365ed25).

## After M4

Not ordered yet. Each line names the zoo bugs it is meant to reach.

- **Values the contract cannot give.** Seeds supplied to the run, or examples
  from the contract, for values that a schema alone cannot produce (a known
  species, so the feedings stop answering `422`). Unblocks BUG-008. On the
  Petstore, the contract's `example` values would have let `POST /pet`
  succeed, and six operations that depend on it (experiment 002). A base
  array with one item instead of `[]` belongs here too.
- **Path parameters bound by name.** The plan reads every path value from
  `response.body.id`, so `{username}` gets a numeric id (experiment 002). It
  should match the parameter to a property of the producer's response, and
  fall back to `seeds_needed`.
- **Long strings and invalid values.** Strings past the length a schema
  allows, values of the wrong type or outside an enum, repeated query
  parameters. BUG-005, BUG-006.
- **Combinations of inputs.** The base sends only the required inputs and
  each variant changes one input, so faults that need two inputs at once are
  out of reach. A first step is one extra request per operation with every
  optional input at its minimal value, which leaves the base and the other
  variants as they are. BUG-003 needs more than that: two chosen values
  together (`start > 0` and `end` at the total).
- **Concurrency.** Next after M3. The variants of a base sent in parallel
  (their budget is already decided before any is sent, so goroutines never
  race on it), with passed/failed decided once all of them are back and the
  findings kept in a deterministic order. Then concurrent replay of the same
  request, which is what finds BUG-001 and BUG-008.
- **Differential and sequence oracles.** Compare a paginated list with the
  full one, read after write across endpoints, and sequences of calls.
  BUG-003, BUG-004, BUG-009.
- **Stateless baseline.** `--no-deps`, which ignores the plan's dependencies,
  to measure what the plan is worth.
- **Reports.** Repeated findings grouped by operation and cause (the
  Petstore run gave 114 findings for mostly one fault), a machine-readable
  report, and deterministic replay of a finding. Operations tested only in
  part: when the budget cuts the variants, the summary should say how many
  were sent (`partial: POST /animals: 1 of 2 variants sent`), not only
  passed or failed.
- **Adaptive scheduling and the optional AI layer**, compared against the
  baselines above.
