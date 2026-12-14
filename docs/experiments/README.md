# Experiment reports

One report per experiment, named `NNN-short-title.md`. A report is written
whether the result is positive, negative or inconclusive. Negative results
are results.

## Template

```markdown
# NNN. Title

- Date: YYYY-MM-DD
- Commit: <sha>

## Question
What are we trying to find out?

## Hypothesis
What we expect, and why, written before running anything.

## Setup
Target (zoo bugs enabled), specter config, seeds, request budget, machine.
Enough detail to rerun it.

## Results
Numbers and graphs. Raw data or the command that produces it.

## Conclusion
What the data supports, what it doesn't, and what to try next.
```

## Reports

| # | Title | Result |
|---|---|---|
| [001](001-m3-smoke-run-against-the-zoo.md) | M3 smoke run and boundary variants against the bug zoo | Every operation runs end to end; variants send the inputs of BUG-002 and BUG-007, but no oracle reads the response; 0 of 9 found |
| [002](002-petstore3.md) | specter against the Swagger Petstore 3 | Contract and plan load; the run found a real fault (an empty user breaks later user requests) and six specter gaps |
| [003](003-petclinic.md) | specter against Spring PetClinic REST | Loads only after removing one field; 16 of 36 operations reached; real `500`s and a create that overwrites a record; `example` values and `readOnly` are the main gaps; with security on, `--header` gives the same run as without security |
| [004](004-vampi.md) | specter against VAmPI, with a bearer token | `--header` gets the protected operations past authentication without leaking the token; the minimal body (`{}`) still blocks most of the API |
