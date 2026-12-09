# 002. specter against the Swagger Petstore 3

- Date: 2026-12-06
- Commit: d2528fe

## Question

Does specter work on a contract that was not written for it? The bug zoo was
written alongside specter, so its contract fits what specter supports by
construction. The Petstore 3 is the reference sample of OpenAPI 3, small and
written by someone else. This experiment checks, stage by stage, how far
specter gets on it:

1. Does `contract` load the document?
2. Does `plan` find the dependencies between operations, and are they right?
3. Does `run` reach every operation, with ids from the Pool, and what do the
   findings say about the Petstore and about specter?

It is a check of M3 outside the zoo ([milestones](../milestones.md)). There
are no planted bugs here, so "found" means nothing yet; every finding has to
be read by hand and classified as a fault of the target, of the contract, or
of specter.

## Hypothesis

Written from the Petstore's `openapi.yaml` before running anything.

**Contract.** The document loads. It is OpenAPI 3.0, has 19 operations and
uses no `oneOf`, `anyOf`, `allOf` or `discriminator`, which v0 rejects.

**Plan.** The path rule (a `{x}` takes its value from the `POST` on the
collection before it, read from `response.body.id`) gives:

| Operations | Producer | Expected |
|---|---|---|
| `/pet/{petId}`, `/pet/{petId}/uploadImage` | `POST /pet` | right: `Pet.id` is the pet id |
| `/store/order/{orderId}` | `POST /store/order` | right: `Order.id` is the order id |
| `/user/{username}` | `POST /user` | **wrong**: the rule reads `User.id`, an integer, but the path takes the `username`. The run will send `/user/10` and get `404` |

**Run.**
- Bodies: five operations accept JSON, XML and form; specter sends JSON, so
  they run. `uploadFile` only takes `application/octet-stream`; if its body
  is required it is skipped, otherwise it goes out with no body.
- Query parameters: specter sends none yet, not even required ones.
  `findPetsByStatus` (`status` required) and `findPetsByTags` (`tags`
  required) are expected to answer `4xx` and show up as findings that are
  specter's fault.
- Security: the contract declares OAuth2 and an API key on the pet and
  inventory operations, and specter sends no credentials. We expect the
  sample server not to enforce them; if it does, those operations answer
  `401`/`403` and the run says little about them.
- Boundary variants run on every object body that answers `2xx`.
- Destructive operations (`DELETE /pet/{petId}`, `/store/order/{orderId}`,
  `/user/{username}`) only run with `--include-destructive`.

## Setup

- Target: `swaggerapi/petstore3:1.0.27`, started with the compose file next
  to this report, on `127.0.0.1:8081`:

  ```sh
  docker compose -f docs/experiments/002-petstore3/docker-compose.yml up -d
  ```

- Contract: the one the server serves, saved so the run can be repeated:

  ```sh
  curl -s http://127.0.0.1:8081/api/v3/openapi.json \
    -o docs/experiments/002-petstore3/openapi.json
  ```

  Its `servers` entry points at the public host; specter ignores it and
  takes the target from `--base-url`, which has to include `/api/v3`.

- Plan and run:

  ```sh
  ./bin/specter plan --spec docs/experiments/002-petstore3/openapi.json \
    --out petstore.plan.json
  ./bin/specter run --plan petstore.plan.json \
    --spec docs/experiments/002-petstore3/openapi.json \
    --base-url http://127.0.0.1:8081/api/v3 --include-destructive --seed 1
  ```

  Once with the default (boundaries on), once with `--boundaries=false`.
  `--verbose` for the request log. The server was restarted before each run,
  so both start from its sample data. To see the bodies on the wire, the runs
  went through a small recording proxy on `127.0.0.1:18081` in front of the
  server (`--base-url http://127.0.0.1:18081/api/v3`).

## Results

### Contract and plan

The document loaded: 19 operations, no error. The plan has no
`seeds_needed` and no cycles. The dependencies found:

| Operations | Requirement | Producer | Right? |
|---|---|---|---|
| `GET`, `POST`, `DELETE /pet/{petId}`, `POST /pet/{petId}/uploadImage` | path `petId` | `POST /pet`, `response.body.id` | yes |
| `GET`, `DELETE /store/order/{orderId}` | path `orderId` | `POST /store/order`, `response.body.id` | yes |
| `POST /store/order` | body `petId` | `POST /pet`, `response.body.id` | yes (the `xxxId` body rule) |
| `GET`, `PUT`, `DELETE /user/{username}` | path `username` | `POST /user`, `response.body.id` | **no**, as predicted: an id where a username goes |

### Run

| | `--boundaries=false` | `--boundaries=true` (default) |
|---|---|---|
| Requests sent | 12 | 64: 12 base requests and 52 variants |
| Operations sent / skipped | 12 / 7 | 12 / 7 |
| Findings | 13 (8 status, 5 server error) | 114 |
| Exit code | 3 | 3 |

Every finding, read by hand:

| Operation | Answer | Cause | Fault of |
|---|---|---|---|
| `GET /pet/findByStatus`, `GET /pet/findByTags` | `400` "missing required query parameter" | specter sends no query parameter, not even a required one | specter |
| `POST /pet`, `PUT /pet` | `500` | the body `{"name": "", "photoUrls": []}` has no `id`. The contract makes `id` optional, but the server fails without it: the same body with `"id": 10` answers `200` | target (or its contract) |
| `POST /user/createWithList` | `400` "No User provided" | the minimal value of an array is `[]` | specter: the base is valid for the schema but empty |
| `GET`, `PUT`, `DELETE /user/0` | `500` | two things at once, see below | specter (wrong value) and target |
| `POST /user`, 49 of 52 variants | `500` | see below | target |
| `POST /user`, 3 variants | `400` "unable to convert input" | `userStatus` past `int32` (`2^31`, `-2^31-1`, `2^63-1`): the schema says `format: int32` and specter does not read `format` yet | specter |

The `/user` finding. The first `POST /user` sends the minimal body `{}`,
which the schema allows (no property is required), and the server stores a
user with no `username`. From then on, every lookup that does not match an
earlier user fails with `500`, and so does every new `POST /user`. Checked by
hand on a fresh server: `GET /user/nobody` answers `404`; after one
`POST /user` with `{}` it answers `500`, while `GET /user/user1`, a user that
comes before it, still answers `200`. One valid request leaves the store
broken for every later user operation. This is a real fault of the target,
found by the base request alone, and the 49 variant findings are the same
fault seen again.

Skipped operations (7): `POST /pet` failed, so no pet id reached the Pool;
`GET`, `POST`, `DELETE /pet/{petId}` and `uploadImage` had no path value,
`POST /store/order` had no `petId` for its body, and the two order operations
had no order id. The variants only ran on `POST /user` (8 properties, 52
values), the one operation with an object body whose base answered `2xx`.
The query parameters of `GET /user/login` were skipped (query variants are
not built yet). Security was not enforced: no operation answered `401` or
`403`.

## Conclusion

specter runs on a contract it was not written for: it loads, the plan is
right where the heuristic applies, and the run goes end to end. It also found
something the zoo could not have taught: a valid request (an empty user) that
breaks the target for every request after it. That is the kind of fault
contract-driven fuzzing is for, and specter got it with the minimal body.

It also shows what is missing, in order of how much it cost here:

- **Grouping repeated findings.** 114 findings for one fault and a few
  specter gaps. The report needs to group by operation and cause, or the
  signal drowns.
- **Values from examples.** `POST /pet` without an `id` failed and took six
  operations with it. The contract has an `example` for almost every
  property (`id: 10`, `name: doggie`); using them for the base would have got
  past it.
- **Required query parameters** in the base request (two findings that are
  only specter's).
- **`format: int32` / `int64`** in the boundaries, so values past the format
  are invalid-input tests, not boundary ones.
- **The path heuristic** binds `{username}` to `response.body.id`. It should
  match the parameter name to a property of the producer's response
  (`username`), and fall back to `seeds_needed` when nothing matches.
- **An empty array** is a valid base for the schema but useless as a request;
  a base with one item is more useful.

Next for this target: rerun once examples and required query parameters are
in, and check that the `/user` fault is reported once, not 50 times.

## Rerun: required query parameters (2026-12-08, 85516e2)

The base request now sends every required query parameter with its minimal
value; a required array gets one item. Same setup, fresh server,
`--boundaries=false`:

| Operation | Before | Now |
|---|---|---|
| `GET /pet/findByStatus` | `400` "missing required query parameter" | `?status=available`, `200` |
| `GET /pet/findByTags` | `400` "missing required query parameter" | `?tags=`, `400` |

Findings went from 13 to 12; the other ten are the ones above.
`findByTags` takes an array of strings with no `minLength`, so the minimal
item is the empty string. The contract allows it, the server does not:
`?tags=a` answers `200`. It is the same case as `createWithList` getting
`[]`, a value that is valid for the schema but useless as a request, and it
goes with "values the contract cannot give" below, not with the query
parameters.

## Where the gaps go

How each gap maps to the [milestones](../milestones.md). M3 is judged
against the zoo, and none of these shows up there, so none blocks M3 by its
criterion. One is a fault of the smoke run itself and joins M3 anyway.

| Gap | Milestone | Why |
|---|---|---|
| Required query parameters in the base | M3 | the base must be a valid request; without them the findings are specter's |
| `format` (`int32`, `int64`) in the boundaries | M4 | part of the boundary values |
| `example` values in the base, one item in an array base, a non-empty string where the empty one is refused (`findByTags`) | After M4: values the contract cannot give | a generation strategy, not a fault of the run |
| Path parameters bound by name | After M4 | a change of the plan's heuristic (`response.body.id` today), a design decision |
| Grouping repeated findings | After M4: reports | without variants there were 13 findings; the noise comes from M4 |

