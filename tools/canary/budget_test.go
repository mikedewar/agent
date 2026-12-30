// Tests for the real-CLI invocation budget.
//
// Issue #57: the L3 runner MUST stop after N real-CLI invocations and
// must never retry in a loop. This guards against a runaway canary
// burning the shared Claude.ai plan quota that the Pi coding-agent
// also uses — see the "No positive feedback openers" / token-cost
// memory entries.

package canary

import (
	"context"
	"errors"
	"testing"
)

func TestBudget_StopsAtLimit(t *testing.T) {
	b := NewBudget(3)

	for i := 0; i < 3; i++ {
		if err := b.Spend(context.Background(), 1); err != nil {
			t.Fatalf("Spend %d/3 failed early: %v", i+1, err)
		}
	}

	err := b.Spend(context.Background(), 1)
	if err == nil {
		t.Fatalf("Spend over limit must fail, got nil")
	}
	if !errors.Is(err, ErrBudgetExceeded) {
		t.Errorf("Spend err = %v, want ErrBudgetExceeded", err)
	}

	if used := b.Used(); used != 3 {
		t.Errorf("Used() after over-limit = %d, want 3 (over-limit spends must not increment)", used)
	}
	if remaining := b.Remaining(); remaining != 0 {
		t.Errorf("Remaining() = %d, want 0", remaining)
	}
}

// A zero or negative limit must never allow a spend. A fresh Budget
// without a configured limit is a safety hazard, so the recorder's
// CLI MUST reject limit<=0 via this path.
func TestBudget_ZeroLimitRejectsImmediately(t *testing.T) {
	b := NewBudget(0)
	if err := b.Spend(context.Background(), 1); !errors.Is(err, ErrBudgetExceeded) {
		t.Errorf("Spend on zero-limit budget err = %v, want ErrBudgetExceeded", err)
	}
	if used := b.Used(); used != 0 {
		t.Errorf("Used() = %d, want 0", used)
	}
}

// A context cancelled before Spend must fail fast with ctx.Err(),
// so a cancelled canary never spends another invocation.
func TestBudget_ContextCancellation(t *testing.T) {
	b := NewBudget(10)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := b.Spend(ctx, 1); !errors.Is(err, context.Canceled) {
		t.Errorf("Spend on cancelled ctx err = %v, want context.Canceled", err)
	}
	if used := b.Used(); used != 0 {
		t.Errorf("Used() after cancelled Spend = %d, want 0", used)
	}
}

// Limit is exposed for the canary CLI to print on completion; a
// trivial getter but worth a test so the wiring doesn't silently
// swap it for Remaining() under a refactor.
func TestBudget_Limit(t *testing.T) {
	b := NewBudget(7)
	if got := b.Limit(); got != 7 {
		t.Errorf("Limit() = %d, want 7", got)
	}
}

// Budget is safe under sequential use (the L3 suite runs sequentially
// per testing-strategy.md, so we don't require concurrency); but a
// simple "spend N at once" API lets the canary pre-reserve a batch.
func TestBudget_BatchSpend(t *testing.T) {
	b := NewBudget(5)

	if err := b.Spend(context.Background(), 3); err != nil {
		t.Fatalf("batch spend of 3 within 5 failed: %v", err)
	}
	if b.Used() != 3 || b.Remaining() != 2 {
		t.Errorf("after Spend(3): used=%d remaining=%d, want 3/2", b.Used(), b.Remaining())
	}
	if err := b.Spend(context.Background(), 3); !errors.Is(err, ErrBudgetExceeded) {
		t.Errorf("batch spend of 3 over remaining=2 err = %v, want ErrBudgetExceeded", err)
	}
	if b.Used() != 3 {
		t.Errorf("Used() after rejected batch = %d, want 3 (rejected spends must not increment)", b.Used())
	}
}
