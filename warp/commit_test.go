package warp

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func TestAfterCommitRunsOnlyOnCommit(t *testing.T) {
	logs := captureLog(t)

	// Without a transaction, AfterCommit runs at once.
	var immediate []string
	AfterCommit(context.Background(), func() { immediate = append(immediate, "now") })
	if !reflect.DeepEqual(immediate, []string{"now"}) {
		t.Fatalf("without WithCommitHooks: %v, want [now]", immediate)
	}

	// Inside a transaction that commits, three hooks run in order; a panic in
	// one is recovered and logged, and the rest still run.
	ctx, finish := WithCommitHooks(context.Background())
	var order []string
	AfterCommit(ctx, func() { order = append(order, "first") })
	AfterCommit(ctx, func() {
		order = append(order, "second")
		panic("hook boom")
	})
	AfterCommit(ctx, func() { order = append(order, "third") })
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
	ctx2, finish2 := WithCommitHooks(context.Background())
	var rolledBack []string
	AfterCommit(ctx2, func() { rolledBack = append(rolledBack, "nope") })
	finish2(false)
	if len(rolledBack) != 0 {
		t.Fatalf("after rollback: %v, want none", rolledBack)
	}
	// Even if finish2(true) is called afterwards, the hooks were cleared.
	finish2(true)
	if len(rolledBack) != 0 {
		t.Fatalf("after rollback then finish(true): %v, want none", rolledBack)
	}

	// Nested WithCommitHooks shares the outer hooks and runs only when the
	// outer transaction commits.
	outerCtx, outerFinish := WithCommitHooks(context.Background())
	var nested []string
	AfterCommit(outerCtx, func() { nested = append(nested, "outer-1") })
	innerCtx, innerFinish := WithCommitHooks(outerCtx)
	AfterCommit(innerCtx, func() { nested = append(nested, "inner") })
	innerFinish(true)
	if len(nested) != 0 {
		t.Fatalf("inner finish ran hooks before outer commit: %v", nested)
	}
	AfterCommit(outerCtx, func() { nested = append(nested, "outer-2") })
	outerFinish(true)
	if want := []string{"outer-1", "inner", "outer-2"}; !reflect.DeepEqual(nested, want) {
		t.Fatalf("nested hooks after outer commit: %v, want %v", nested, want)
	}
}
