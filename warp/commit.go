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
	mu   sync.Mutex
	list []func()
	done bool
}

// WithCommitHooks returns a context that collects functions given to
// AfterCommit, and a function that runs them in the order they were added when
// committed is true, or discards them when committed is false. A panic in one
// is recovered and logged, and the rest still run. A nested call shares the
// outer one's hooks, and only the outer finish runs or discards them.
func WithCommitHooks(ctx context.Context) (context.Context, func(committed bool)) {
	if h, ok := ctx.Value(commitHooksKey{}).(*commitHooks); ok {
		h.mu.Lock()
		done := h.done
		h.mu.Unlock()
		if !done {
			return ctx, func(bool) {}
		}
	}
	h := &commitHooks{}
	return context.WithValue(ctx, commitHooksKey{}, h), func(committed bool) {
		h.mu.Lock()
		if h.done {
			h.mu.Unlock()
			return
		}
		h.done = true
		list := h.list
		h.list = nil
		h.mu.Unlock()
		if !committed {
			return
		}
		for _, fn := range list {
			runCommitHook(fn)
		}
	}
}

// AfterCommit runs fn after the transaction on ctx commits, and never if it
// rolls back. When ctx carries no active transaction begun with
// WithCommitHooks, fn runs at once.
func AfterCommit(ctx context.Context, fn func()) {
	if fn == nil {
		return
	}
	if h, ok := ctx.Value(commitHooksKey{}).(*commitHooks); ok {
		h.mu.Lock()
		if !h.done {
			h.list = append(h.list, fn)
			h.mu.Unlock()
			return
		}
		h.mu.Unlock()
	}
	runCommitHook(fn)
}

func runCommitHook(fn func()) {
	defer func() {
		if v := recover(); v != nil {
			slog.Error(fmt.Sprintf("warp: AfterCommit panic: %v\n%s", v, debug.Stack()))
		}
	}()
	fn()
}
