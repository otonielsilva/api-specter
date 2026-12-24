package executor

import "github.com/otonielsilva/api-specter/internal/oracle"

// Status is what happened to an operation in a run.
type Status string

// The status of an operation: sent with no finding, sent with at least one
// finding (from the base or a variant), or not sent.
const (
	StatusPassed  Status = "passed"
	StatusFailed  Status = "failed"
	StatusSkipped Status = "skipped"
)

// SkipReason says why an operation was not sent.
type SkipReason string

// The reasons an operation is skipped.
const (
	SkipDisabled     SkipReason = "disabled"      // enabled: false in the plan
	SkipDestructive  SkipReason = "destructive"   // tagged destructive, and no --include-destructive
	SkipMissingValue SkipReason = "missing value" // a path or body value has no usable value in the Pool
	SkipUnbuildable  SkipReason = "unbuildable"   // the body, query or a header cannot be built
	SkipBudget       SkipReason = "budget"        // the budget was spent before it
	SkipCancelled    SkipReason = "cancelled"     // the run was cancelled before it got a response
)

// OperationResult is what happened to one operation of the plan.
type OperationResult struct {
	ID     string
	Status Status
	Reason SkipReason // empty unless Skipped
	Detail string     // the error that caused the skip; empty for disabled and destructive
}

// Report is the result of a run: the findings, and what happened to each
// operation of the plan, which says how much of the API was actually tested.
type Report struct {
	Findings   []oracle.Finding
	Operations []OperationResult // one per operation of the plan, in plan order
}
