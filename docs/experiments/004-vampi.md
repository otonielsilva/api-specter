# 004. specter against VAmPI, with a bearer token

- Date: 2026-12-13
- Commit: a3b230d

## Question

Before `--header` (a3b230d), targets behind a login were out of reach. VAmPI
is a small API built to be scanned: 14 operations, a JWT bearer scheme in
its contract, and a login that returns the token. With a token obtained by
hand and passed with `--header`:

1. Does `contract` load the document, and does `plan` find the dependencies?
2. Do the operations behind the token pass authentication?
3. What stops the rest?

## Hypothesis

The operations marked `bearerAuth` answer `401` without the header and get
past it with it. The rest is limited by the same gaps as 002 and 003: the
minimal body, and path values that no producer returns.

## Setup

- Target: `erev0s/vampi`, pinned by digest, started with the compose file
  next to this report, on `127.0.0.1:5000`, a fresh container for each run.
- Contract: the one the server serves at `/openapi.json`, saved as
  `004-vampi/openapi.json`.
- **specter does not load it as it is.** `specter plan` stops with
  `invalid servers: value of url must be a non-empty string`: the document
  has `"servers": [{"url": ""}]`. The run uses `openapi.no-servers.json`, the
  same document without `servers`. Same class of gap as 003.
- Run: `--include-destructive --seed 1`, boundaries on, three times:
  1. fresh server, no `--header`;
  2. `GET /createdb` called by hand first (the database starts empty), no
     `--header`;
  3. `GET /createdb` and a login as `admin` by hand, then
     `--header "Authorization: Bearer <token>"`. The token lives 60 seconds;
     the run takes under one.

## Results

### Contract and plan

14 operations, no cycles. `GET /books/v1/{book_title}` gets `POST /books/v1`
as producer (`response.body.id`, unresolved). The four `/users/v1/{username}`
operations are in `seeds_needed`: `POST /users/v1/register` returns a
message, not the user.

### Run

| | 1. fresh | 2. database filled | 3. database and token |
|---|---|---|---|
| Operations | 4 passed, 5 failed, 5 skipped | 5 passed, 4 failed, 5 skipped | 6 passed, 3 failed, 5 skipped |
| `401` answers | 2 | 2 | 0 |
| Requests | 9 | 9 | 9 |

With the token, `GET /me` passes and `POST /books/v1` gets past
authentication. A `--verbose` run logged every request and the token did not
appear in stdout or stderr.

What stops the rest:

- **The bodies.** `POST /users/v1/register`, `POST /users/v1/login` and
  `POST /books/v1` answer `400`. Their schemas have no `required`, so the
  minimal body is `{}`, and the server rejects a missing field. With the
  contract's `example` values (`name1`/`pass1`, `book99`) all three succeed,
  checked by hand. The `example` gap of 002 and 003, a third time.
- **No variants.** No property has a minimum, maximum, length or enum, so
  the boundaries give nothing to send: 9 requests, all base.
- **Order.** The database starts empty and `GET /createdb` comes third in
  the plan, after `GET /books/v1`, which answers `500` on a fresh server
  (run 1). The plan has no notion of a setup call.
- **Path values.** The five skipped operations need a `username` or a
  `book_title` that no response returns.

VAmPI's planted vulnerabilities (user data and passwords in
`GET /users/v1/_debug`, one user reading another's books, mass assignment on
register) are not reported: specter has no oracle for them yet.

## Conclusion

`--header` does what it is for: the operations behind the bearer scheme get
past authentication, and the token stays out of the output. On VAmPI it moves
one operation from failed to passed and one from `401` to `400`; the rest is
blocked by the minimal body. A static token is enough here because the run
is shorter than the token's 60 seconds; a longer run needs the login step of
M6.

## Where the gaps go

| Gap | Milestone |
|---|---|
| `example` values in the base | M5 |
| Accept documents with an empty `servers` url | Later: contracts as real generators write them |
| A setup call before the rest (`GET /createdb`) | Later, with seeds supplied to the run |
| Path values from a request field (`username` of register) | Later: path parameters bound by name |
| Login step and token refresh | M6 |
| Oracles for data exposure and broken object authorization | not planned yet |
