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
| M5 | Valid values | Not started |
| M6 | Authentication | Not started |
| M7 | Concurrency | Not started |
| M8 | Reports | Not started |
| | Later | Not started |

From M4 on, each milestone lists its tasks in order. The zoo is still the
ground truth; the third-party targets of the experiments (the Petstore,
PetClinic) measure coverage: how many operations a run reaches.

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
  and the zoo's answers show both bugs (experiment 001). Both answers break
  the response schema (`age` below its minimum, `stock` above its maximum),
  so a schema check on the response is enough to report them.

**Tasks.**
1. A schema validator for decoded JSON: type, `required`, `properties`,
   `items`, `enum`, minimum and maximum, length; each violation with the path
   of the value (`$.pets[0].age`).
2. A fuzz test of the validator: no input makes it panic.
3. A response-schema oracle: the body of a response must fit the schema
   documented for its status.
4. The oracle on by default in `specter run`; the zoo test expects BUG-002
   and BUG-007.
5. `format` in the boundaries: an `int32` property gets edges up to
   `2^31-1`, not `2^63-1` (experiments 002 and 003).
6. An experiment: the zoo, the Petstore and PetClinic with the new oracle.

**Evidence.** `internal/generator` (2c802e1, 0e7adf8, fffbdf0),
`internal/executor` (3dbc0cc, 365ed25).

## M5. Valid values

**Goal.** The base request uses what the contract says a valid value looks
like, not only its type and length. On both third-party contracts a single
`POST` refused for such a value hid most of the API (experiments 002 and
003).

**Done when.** On the Petstore and on PetClinic, no operation is skipped
because its producer was refused a value that the contract describes
(`example`, `default`, `format`, `pattern`, `readOnly`).

**Tasks.**
1. The contract model keeps `example`, `default` and `readOnly`.
2. `readOnly` properties stay out of request bodies, even when `required`.
3. The value of each input comes from the first source that has one: the
   Pool, `example`, `default`, `enum`, a known `format`, `pattern`, then the
   minimal value of today.
4. Known formats: `date`, `date-time`, `email`, `uuid`, `uri`.
5. Strings built from a `pattern`, with a property test: every generated
   string matches its pattern.
6. Benchmarks of the generators.
7. A base array with one item instead of `[]`, and a non-empty string where
   the empty one is refused (`findByTags`).
8. Rerun experiments 002 and 003.

## M6. Authentication

**Goal.** Run against APIs that need credentials, which is most of them
(Gitea, OWASP crAPI, VAmPI, RealWorld), without the secrets ever reaching
the plan, the output or the logs.

**Done when.** PetClinic with its security turned on reaches the same
operations as without it, and no credential appears in the plan, the
output or the logs of the run.

**Tasks.**
1. Done, ahead of M4 because it opens most targets. Static credentials:
   `--header "Name: value"`, repeatable, sent on every request, its value
   never written to the output or the logs. It covers a bearer token, basic
   auth and an API key in a header, obtained outside specter.
2. Credentials from the environment or a file, never from the plan, applied
   only where the contract's `securitySchemes` and `security` say they go;
   an API key in the query.
3. Secrets redacted everywhere, by a type that cannot be printed by
   accident.
4. A login step: a request whose response gives the token (`POST /login`,
   `response.body.token`), taken like any other value of the Pool, and
   refreshed when it expires.
5. Experiments: PetClinic with security on (003, done with a static
   header) and VAmPI with a token obtained by hand (004, done); then a
   target that needs the login step (crAPI).

## M7. Concurrency

**Goal.** Send requests in parallel at every level, by a pool of workers,
and use it to find the races of the zoo.

**Done when.** specter reports BUG-001 and BUG-008, a run with N workers
gives the same report as with one on everything that is not a race, and the
suite passes under the race detector.

**Tasks.**
1. An ADR: one dispatcher owns the plan's graph, the Pool, the budget and
   the report; workers only send requests and judge them.
2. The run as a dispatcher with one worker, giving the same results as the
   serial run of today.
3. The variants of a base sent by N workers, findings in a deterministic
   order. Their budget is already decided before any is sent.
4. Independent operations in parallel, each one as soon as its producers
   are done; the consumers of a failed producer skipped.
5. Destructive operations after every other one.
6. `--concurrency`, and Ctrl+C ending the run with a partial report.
7. Deterministic tests of the concurrent code.
8. Concurrent replay of the same request: BUG-001 and BUG-008.
9. A benchmark and a profile of a run, serial against N workers.
10. The zoo tests of BUG-001 and BUG-008 fail now and then; make them
    deterministic.

## M8. Reports

**Goal.** A report a person can read and a machine can use.

**Done when.** The Petstore run shows its findings grouped (one line per
operation and cause instead of 113), the same run writes a JSON report, and
a finding can be replayed from it.

**Tasks.**
1. A JSON report (`--report out.json`).
2. Repeated findings grouped by operation and cause.
3. Operations tested only in part: when the budget cuts the variants, the
   summary says how many were sent
   (`partial: POST /animals: 1 of 2 variants sent`).
4. Deterministic replay of a finding.

## Later

Not ordered yet. Each line names the zoo bugs it is meant to reach.

- **Query, header and path variants.** Body variants only today.
- **Contracts as real generators write them.** A document with extra fields
  (`info.license.extensions` from springdoc) is refused by the loader
  (experiment 003).
- **Swagger 2.0 contracts**, converted to OpenAPI 3 on load. Many older APIs
  publish only a 2.0 document (Gitea, for instance). After M5, so the
  converted contracts meet the generators that use `example` and `default`.
- **Path parameters bound by name.** The plan reads every path value from
  `response.body.id`, so `{username}` gets a numeric id (experiment 002). It
  should match the parameter to a property of the producer's response, and
  fall back to `seeds_needed`. Producers outside the parent collection too
  (`POST /api/owners/{ownerId}/pets` for `/api/pets/{petId}`, experiment
  003).
- **Seeds supplied to the run**, for values no contract can give (a species
  the zoo feeds, so the feedings stop answering `422`). Unblocks BUG-008 on
  the base.
- **Long strings and invalid values.** Strings past the length a schema
  allows, values of the wrong type or outside an enum, repeated query
  parameters. BUG-005, BUG-006.
- **Combinations of inputs.** The base sends only the required inputs and
  each variant changes one input, so faults that need two inputs at once are
  out of reach. A first step is one extra request per operation with every
  optional input at its minimal value. BUG-003 needs more: two chosen values
  together (`start > 0` and `end` at the total).
- **Differential and sequence oracles.** Compare a paginated list with the
  full one, read after write across endpoints (it would have reported the
  PetClinic create that overwrites a record, experiment 003), and sequences
  of calls. BUG-003, BUG-004, BUG-009.
- **Stateless baseline.** `--no-deps`, which ignores the plan's dependencies,
  to measure what the plan is worth.
- **Adaptive scheduling and the optional AI layer**, compared against the
  baselines above.
