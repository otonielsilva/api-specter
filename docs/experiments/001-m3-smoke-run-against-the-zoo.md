# 001. M3 smoke run and boundary variants against the bug zoo

- Date: 2026-12-06
- Commit: 365ed25

## Question

Two questions about where `specter run` stands at milestone M3:

1. Does the run walk the whole zoo plan end to end, with every id taken from
   an earlier response, so that the only non-2xx left is one the zoo answers
   on purpose?
2. What do the boundary variants, now on by default, actually send, which
   inputs do they reach, and which planted bugs do they get close to?

M3 is a serial smoke run, end to end, ids from the Pool, contract oracles.
It is not expected to find planted bugs; that is M4 and later.

## Hypothesis

1. With the plan's body requirements filled from the Pool (`feedId` in
   `POST /animals/{id}/feedings`), every operation reaches its target and the
   run ends with no finding.
2. The variants reach every first-level property of every object body, one
   at a time, and send the values that trigger BUG-002 (`age` 128 on
   `PATCH`) and BUG-007 (restock past the stock cap). They find nothing,
   because no oracle reads the response body yet.

## Setup

- Target: the bug zoo (`bin/zoo`) on `127.0.0.1:8080`, all planted bugs in,
  fresh state.
- Plan: built from `internal/zoo/openapi.yaml` by `specter plan`.
- Run:

  ```sh
  ./bin/specter run --plan zoo.plan.json --spec internal/zoo/openapi.yaml \
    --base-url http://127.0.0.1:8080 --include-destructive --seed 1
  ```

  Boundaries are on by default; the same run with `--boundaries=false` is the
  baseline. No `--budget`.
- To see what went on the wire, the run went through a small recording proxy
  in front of the zoo, which logged every request body and response.

## Results

### The run

| | `--boundaries=false` | `--boundaries=true` (default) |
|---|---|---|
| Requests sent | 15, one per operation | 98: 15 base requests and 83 variants |
| Operations that ran | 15 of 15 | 15 of 15 |
| Non-2xx responses | 1 | 1 |
| Findings | 1: `POST /animals/{id}/feedings` 422 | the same 1 |
| Exit code | 3 | 3 |

Every operation ran, in plan order: create, read, update, the nested
feedings, restock and, last, the deletes. Each path id came from the Pool,
and none was skipped for a missing id. The feedings request carried the
`feedId` that `POST /feeds` returned, and got past the zoo's feed check.

### What the variants reached

One input changes per variant; the rest of the request is the base. A
variant equal to the base is not sent.

| Operation | Input varied | Values sent |
|---|---|---|
| `POST /animals`, `PUT /animals/{id}` | body `age` (min 1, no max) | 2, 127, 128, 255, 256, 32767, 32768, 65535, 65536, 2^31-1, 2^31, 2^63-1 |
| | body `name`, `species` (minLength 1, no max) | `"aa"` |
| `PATCH /animals/{id}` (base `{"age": 1}`) | body `age` | as above |
| | body `name`, `species` (optional, added by the variant) | `"a"`, `"aa"` |
| `POST /feeds`, `PUT /feeds/{id}` | body `diet` (enum) | `carnivore`, `omnivore` |
| | body `name` | `"aa"` |
| | body `stock` (0 to 1,000,000) | 1, 127, 128, ..., 65536, 999999, 1000000 |
| `POST /feeds/{id}/restock` | body `quantity` (1 to 1,000,000) | 2, 127, 128, ..., 65536, 999999, 1000000 |
| `POST /animals/{id}/feedings` | none | base not 2xx, so no variants |

Inputs not varied yet:

| Input | Where | Why |
|---|---|---|
| path `id` | 9 operations | path variants are not built yet |
| query `start`, `end`, `species`, `minAge`, `maxAge` | `GET /animals` | query variants are not built yet |
| query `start`, `end`, `diet` | `GET /feeds` | the same |
| query `inStock` | `GET /feeds` | boolean has no boundaries (logged as a skipped input) |

### What the zoo answered

- `PATCH /animals/{id}` with `age` 128 answered `200` with `"age": -128`;
  255 gave -1, 256 gave 0, 2^31 gave 0. This is BUG-002 on the wire: the
  response carries a value the schema forbids (`minimum: 1`). `POST` and
  `PUT` returned the value they were sent.
- `POST /feeds/{id}/restock` raised the stock with every variant, from 1 to
  2,197,374, past the cap of 1,000,000 that `POST` and `PUT` enforce. This is
  BUG-007 on the wire.
- Every variant answered 2xx, so the status oracles had nothing to report.
- `POST /animals/{id}/feedings` answered `422`. The zoo log gives
  `"reason":"unknown species"`: the animal was created with the minimal
  `species` (`"a"`), and the zoo only feeds the species in a fixed table
  (lion, tiger, wolf, zebra, giraffe, elephant, bear, monkey). The contract
  does not say this: `species` is free text.

## Conclusion

On the first question, the plan runs end to end and the Pool feeds every id,
in the path and in the body. The remaining `422` is not a missing value: it
is a business rule that the contract does not describe, so no value built
from the schema alone reaches the `201`. Past it, the feed would also need a
diet that suits the species. It is a limit of contract-only generation, not a
fault of specter and not a planted bug.

On the second question, the hypothesis held. The variants reach every
first-level property of every object body, and they send the values that
trigger BUG-002 and BUG-007; the zoo's answers show both bugs. specter does
not report them: its oracles only judge the status code. **Zoo bugs found: 0
of 9**, as M3 expects, but two of them now need only an oracle, not new
inputs.

What this says about the next steps:

- **A response-body oracle** (the response must fit the response schema, and
  echo what was sent) turns BUG-002 and BUG-007 into findings with the
  requests specter already sends.
- **Values the contract cannot give.** The feedings `422` blocks that
  operation and its variants, and with them BUG-008 (concurrent feedings past
  the stock). A seed for `species` (the plan already has `SeedsNeeded`) or a
  valid example in the contract would get past it. Turning the zoo's
  `species` into an `enum` would change the benchmark, so it needs a decision
  of its own.
- **Query and path variants.** About half the inputs of the zoo are query and
  path parameters, which do not vary yet. BUG-003 and BUG-006 are on the
  query of the list endpoints.
- **Long strings.** A string with no `maxLength` only varies to `"aa"`. BUG-005
  (a name cut at 64 bytes) needs a long string, which the boundaries do not
  produce without a maximum.
- **Shared state.** The variants of `PUT` and `PATCH` change the resource the
  later operations use. In this run the feedings base found the animal with
  `species: "aa"`, the value a `PATCH` variant left. The operations after a
  variant see the state the last variant left, not the base. Nothing broke
  here, but it can hide or create results, and it matters before variants run
  concurrently.
