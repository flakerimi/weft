package warp

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

type ctxValKey struct{}

func TestAfterCommitRunsOnlyOnCommit(t *testing.T) {
	logs := captureLog(t)

	// Without a transaction, AfterCommit and AfterCommitFor run at once with the given ctx.
	var immediate []string
	baseCtx := context.WithValue(context.Background(), ctxValKey{}, "req-1")
	AfterCommit(baseCtx, func(c context.Context) {
		val, _ := c.Value(ctxValKey{}).(string)
		immediate = append(immediate, "now:"+val)
	})
	AfterCommitFor(baseCtx, "db1", func(c context.Context) {
		val, _ := c.Value(ctxValKey{}).(string)
		immediate = append(immediate, "for:"+val)
	})
	if !reflect.DeepEqual(immediate, []string{"now:req-1", "for:req-1"}) {
		t.Fatalf("without WithCommitHooks: %v, want [now:req-1 for:req-1]", immediate)
	}

	// Inside a transaction that commits, three hooks run in order; a panic in
	// one is recovered and logged, and the rest still run. Each hook receives
	// the context the outermost transaction was begun with, not cancelled if a
	// child context derived inside the transaction ends.
	ctx, finish := WithCommitHooks(baseCtx, "db1")
	childCtx, cancelChild := context.WithCancel(ctx)
	var order []string
	AfterCommit(childCtx, func(c context.Context) {
		if c.Err() != nil {
			t.Errorf("hook ctx cancelled when childCtx cancelled: %v", c.Err())
		}
		if got, _ := c.Value(ctxValKey{}).(string); got != "req-1" {
			t.Errorf("hook ctx value = %q, want req-1", got)
		}
		order = append(order, "first")
	})
	AfterCommitFor(ctx, "db1", func(c context.Context) {
		order = append(order, "second")
		panic("hook boom")
	})
	AfterCommit(ctx, func(c context.Context) { order = append(order, "third") })
	cancelChild()
	if len(order) != 0 {
		t.Fatalf("hooks ran before finish: %v", order)
	}
	finish(true)
	if want := []string{"first", "second", "third"}; !reflect.DeepEqual(order, want) {
		t.Fatalf("after commit: %v, want %v", order, want)
	}
	if !strings.Contains(logs.String(), "hook boom") {
		t.Fatalf("panic was not logged: %s", logs)
	}
	// A second finish call does not re-run them.
	finish(true)
	if len(order) != 3 {
		t.Fatalf("finish(true) twice ran hooks again: %v", order)
	}

	// Inside a transaction that rolls back, no hook runs.
	ctx2, finish2 := WithCommitHooks(context.Background(), "db1")
	var rolledBack []string
	AfterCommit(ctx2, func(context.Context) { rolledBack = append(rolledBack, "nope") })
	finish2(false)
	if len(rolledBack) != 0 {
		t.Fatalf("after rollback: %v, want none", rolledBack)
	}
	// Even if finish2(true) is called afterwards, the hooks were cleared.
	finish2(true)
	if len(rolledBack) != 0 {
		t.Fatalf("after rollback then finish(true): %v, want none", rolledBack)
	}

	// Minor 1: AfterCommit (or AfterCommitFor) on a finished, rolled-back
	// transaction's context drops the hook, and logs once.
	logs.Reset()
	AfterCommit(ctx2, func(context.Context) { rolledBack = append(rolledBack, "stale-1") })
	AfterCommit(ctx2, func(context.Context) { rolledBack = append(rolledBack, "stale-2") })
	AfterCommitFor(ctx2, "db1", func(context.Context) { rolledBack = append(rolledBack, "stale-3") })
	if len(rolledBack) != 0 {
		t.Fatalf("AfterCommit on rolled-back context ran hooks: %v", rolledBack)
	}
	if count := strings.Count(logs.String(), "rolled back"); count != 1 {
		t.Fatalf("rolled-back context log count = %d, want 1; logs:\n%s", count, logs.String())
	}

	// Nested WithCommitHooks on the SAME owner shares the outer hooks and runs
	// only when the outer transaction commits.
	outerCtx, outerFinish := WithCommitHooks(context.Background(), "db1")
	var nested []string
	AfterCommit(outerCtx, func(context.Context) { nested = append(nested, "outer-1") })
	innerCtx, innerFinish := WithCommitHooks(outerCtx, "db1")
	AfterCommit(innerCtx, func(context.Context) { nested = append(nested, "inner") })
	innerFinish(true)
	if len(nested) != 0 {
		t.Fatalf("inner finish ran hooks before outer commit: %v", nested)
	}
	AfterCommit(outerCtx, func(context.Context) { nested = append(nested, "outer-2") })
	outerFinish(true)
	if want := []string{"outer-1", "inner", "outer-2"}; !reflect.DeepEqual(nested, want) {
		t.Fatalf("nested hooks after outer commit: %v, want %v", nested, want)
	}

	// I3: Across two different owners (e.g. db1 and db2):
	// Case A: db1 outer, db2 inner commits, db1 rolls back -> db2's hook ran when db2 committed; db1's hook never runs.
	var crossA []string
	c1, f1 := WithCommitHooks(context.Background(), "db1")
	AfterCommitFor(c1, "db1", func(context.Context) { crossA = append(crossA, "db1") })
	c2, f2 := WithCommitHooks(c1, "db2")
	// Plain AfterCommit attaches to the innermost active transaction (db2).
	AfterCommit(c2, func(context.Context) { crossA = append(crossA, "db2-plain") })
	AfterCommitFor(c2, "db2", func(context.Context) { crossA = append(crossA, "db2-for") })
	// AfterCommitFor(c2, "db3") has no transaction for db3, so it runs at once.
	AfterCommitFor(c2, "db3", func(context.Context) { crossA = append(crossA, "db3-now") })
	if !reflect.DeepEqual(crossA, []string{"db3-now"}) {
		t.Fatalf("before db2 commit: %v, want [db3-now]", crossA)
	}
	f2(true)
	if !reflect.DeepEqual(crossA, []string{"db3-now", "db2-plain", "db2-for"}) {
		t.Fatalf("after db2 commit: %v, want [db3-now db2-plain db2-for]", crossA)
	}
	f1(false)
	if !reflect.DeepEqual(crossA, []string{"db3-now", "db2-plain", "db2-for"}) {
		t.Fatalf("after db1 rollback: %v, want [db3-now db2-plain db2-for]", crossA)
	}

	// Case B: db1 outer, db2 inner rolls back, db1 commits -> db2's hook never runs; db1's hook runs.
	var crossB []string
	c1b, f1b := WithCommitHooks(context.Background(), "db1")
	AfterCommitFor(c1b, "db1", func(context.Context) { crossB = append(crossB, "db1") })
	c2b, f2b := WithCommitHooks(c1b, "db2")
	AfterCommit(c2b, func(context.Context) { crossB = append(crossB, "db2-plain") })
	AfterCommitFor(c2b, "db2", func(context.Context) { crossB = append(crossB, "db2-for") })
	f2b(false)
	// After db2 finishes, the innermost active transaction on c2b is db1, or on c1b is db1.
	f1b(true)
	if !reflect.DeepEqual(crossB, []string{"db1"}) {
		t.Fatalf("after db2 rollback and db1 commit: %v, want [db1]", crossB)
	}

	// AfterTx and AfterTxFor run on both commit (committed=true) and rollback
	// (committed=false), and run at once with committed=true outside a transaction.
	var txOutcomes []string
	AfterTx(baseCtx, func(_ context.Context, committed bool) {
		if committed {
			txOutcomes = append(txOutcomes, "now:true")
		}
	})
	AfterTxFor(baseCtx, "db1", func(_ context.Context, committed bool) {
		if committed {
			txOutcomes = append(txOutcomes, "for-now:true")
		}
	})
	txC1, txF1 := WithCommitHooks(baseCtx, "db1")
	AfterTx(txC1, func(_ context.Context, committed bool) {
		if committed {
			txOutcomes = append(txOutcomes, "c1:commit")
		} else {
			txOutcomes = append(txOutcomes, "c1:rollback")
		}
	})
	AfterTxFor(txC1, "db1", func(_ context.Context, committed bool) {
		if committed {
			txOutcomes = append(txOutcomes, "c1-for:commit")
		} else {
			txOutcomes = append(txOutcomes, "c1-for:rollback")
		}
	})
	txF1(true)
	txC2, txF2 := WithCommitHooks(baseCtx, "db1")
	AfterTx(txC2, func(_ context.Context, committed bool) {
		if committed {
			txOutcomes = append(txOutcomes, "c2:commit")
		} else {
			txOutcomes = append(txOutcomes, "c2:rollback")
		}
	})
	AfterTxFor(txC2, "db1", func(_ context.Context, committed bool) {
		if committed {
			txOutcomes = append(txOutcomes, "c2-for:commit")
		} else {
			txOutcomes = append(txOutcomes, "c2-for:rollback")
		}
	})
	txF2(false)
	wantOutcomes := []string{"now:true", "for-now:true", "c1:commit", "c1-for:commit", "c2:rollback", "c2-for:rollback"}
	if !reflect.DeepEqual(txOutcomes, wantOutcomes) {
		t.Fatalf("AfterTx / AfterTxFor outcomes = %v, want %v", txOutcomes, wantOutcomes)
	}
}
