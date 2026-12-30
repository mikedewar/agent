// Package canary runs the weekly real-CLI L3 drift check. It records
// each committed scenario against the installed `claude` binary,
// diffs the result against the fixture, and files one `regression`
// issue if anything drifts.
//
// Per plan/testing-strategy.md, L3 is budgeted (default 20 live
// invocations per run) and never retries in a loop.
package canary

import (
	"context"
	"errors"
	"fmt"
)

// ErrBudgetExceeded is returned by Budget.Spend when the budget would
// be overdrawn. It's wrapped with %w so callers can compare with
// errors.Is.
var ErrBudgetExceeded = errors.New("canary: invocation budget exceeded")

// Budget caps the number of real-CLI invocations a canary run can
// make. Values spent on calls that fail (ctx cancelled, over limit)
// are NOT charged.
type Budget struct {
	limit int
	used  int
}

// NewBudget returns a Budget with the given per-run limit. A
// non-positive limit means "spend nothing", which is a safety fence
// against an accidentally mis-configured canary.
func NewBudget(limit int) *Budget { return &Budget{limit: limit} }

// Spend charges n invocations against the budget, failing with
// ErrBudgetExceeded if it would go over. If ctx is already done, it
// returns ctx.Err() without charging.
func (b *Budget) Spend(ctx context.Context, n int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if b.used+n > b.limit {
		return fmt.Errorf("spend %d over limit %d (used %d): %w", n, b.limit, b.used, ErrBudgetExceeded)
	}
	b.used += n
	return nil
}

// Used returns the number of invocations spent so far.
func (b *Budget) Used() int { return b.used }

// Remaining returns the number of invocations still available.
func (b *Budget) Remaining() int { return b.limit - b.used }

// Limit returns the per-run limit.
func (b *Budget) Limit() int { return b.limit }
