package warp

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
)

type commitHooksKey struct{}

type commitHooks struct {
	owner      any
	parent     *commitHooks
	outerCtx   context.Context
	mu         sync.Mutex
	list       []func(context.Context)
	done       bool
	committed  bool
	loggedDrop bool
}

// WithCommitHooks returns a context that collects functions given to
// AfterCommit and AfterCommitFor(ctx, owner, ...), and a function that runs
// them in the order they were added when committed is true, or discards them
// when committed is false. Each hook receives the context the outermost
// transaction was begun with (with its values and without any transaction or
// transaction cancellation). A panic in one is recovered and logged, and the
// rest still run. A nested call with the same non-nil owner shares that
// owner's active hooks, and only the outer finish runs or discards them.
func WithCommitHooks(ctx context.Context, owner any) (context.Context, func(committed bool)) {
	parent, _ := ctx.Value(commitHooksKey{}).(*commitHooks)
	if owner != nil {
		for cur := parent; cur != nil; cur = cur.parent {
			if cur.owner == owner {
				cur.mu.Lock()
				done := cur.done
				cur.mu.Unlock()
				if !done {
					return ctx, func(bool) {}
				}
			}
		}
	}
	outerCtx := context.WithoutCancel(ctx)
	if parent != nil && parent.outerCtx != nil {
		outerCtx = parent.outerCtx
	}
	h := &commitHooks{
		owner:    owner,
		parent:   parent,
		outerCtx: outerCtx,
	}
	return context.WithValue(ctx, commitHooksKey{}, h), func(committed bool) {
		h.mu.Lock()
		if h.done {
			h.mu.Unlock()
			return
		}
		h.done = true
		h.committed = committed
		list := h.list
		h.list = nil
		h.mu.Unlock()
		if !committed {
			return
		}
		for _, fn := range list {
			runCommitHook(h.outerCtx, fn)
		}
	}
}

// AfterCommit runs fn after the innermost active transaction on ctx commits,
// and never if it rolls back. When ctx carries no transaction begun with
// WithCommitHooks, fn runs at once. When ctx carries only a finished,
// rolled-back transaction, fn is dropped and logged once.
func AfterCommit(ctx context.Context, fn func(ctx context.Context)) {
	if fn == nil {
		return
	}
	top, _ := ctx.Value(commitHooksKey{}).(*commitHooks)
	if top == nil {
		runCommitHook(ctx, fn)
		return
	}
	var rolledBack *commitHooks
	for cur := top; cur != nil; cur = cur.parent {
		cur.mu.Lock()
		if !cur.done {
			cur.list = append(cur.list, fn)
			cur.mu.Unlock()
			return
		}
		if !cur.committed && rolledBack == nil {
			rolledBack = cur
		}
		cur.mu.Unlock()
	}
	if rolledBack != nil {
		logDroppedHook(rolledBack)
		return
	}
	runCommitHook(top.outerCtx, fn)
}

// AfterCommitFor runs fn after the active transaction for owner on ctx commits,
// and never if it rolls back. When ctx carries no transaction for owner, fn
// runs at once. When the transaction for owner on ctx has already rolled back,
// fn is dropped and logged once.
func AfterCommitFor(ctx context.Context, owner any, fn func(ctx context.Context)) {
	if fn == nil {
		return
	}
	if owner == nil {
		AfterCommit(ctx, fn)
		return
	}
	top, _ := ctx.Value(commitHooksKey{}).(*commitHooks)
	var rolledBack *commitHooks
	for cur := top; cur != nil; cur = cur.parent {
		if cur.owner != owner {
			continue
		}
		cur.mu.Lock()
		if !cur.done {
			cur.list = append(cur.list, fn)
			cur.mu.Unlock()
			return
		}
		if !cur.committed && rolledBack == nil {
			rolledBack = cur
		}
		cur.mu.Unlock()
	}
	if rolledBack != nil {
		logDroppedHook(rolledBack)
		return
	}
	if top != nil && top.outerCtx != nil {
		runCommitHook(top.outerCtx, fn)
		return
	}
	runCommitHook(ctx, fn)
}

func logDroppedHook(h *commitHooks) {
	h.mu.Lock()
	already := h.loggedDrop
	h.loggedDrop = true
	h.mu.Unlock()
	if !already {
		slog.Warn("warp: AfterCommit was called on a transaction context that already rolled back, so the hook was dropped.")
	}
}

func runCommitHook(ctx context.Context, fn func(context.Context)) {
	defer func() {
		if v := recover(); v != nil {
			slog.Error(fmt.Sprintf("warp: AfterCommit panic: %v\n%s", v, debug.Stack()))
		}
	}()
	fn(ctx)
}
