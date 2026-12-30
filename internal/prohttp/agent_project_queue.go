package prohttp

import (
	"context"
	"fmt"
	"sync"
)

type projectExecutionKey struct{}

var projectExecutions sync.Map

// One top-level model execution per project. Child calls inherit the lease and
// run synchronously within it, avoiding a parent waiting for its own lock.
func (s modelConnections) acquireProjectExecution(ctx context.Context, projectID uint) (context.Context, func(), error) {
	key := fmt.Sprintf("%p:%d", s.db, projectID)
	if ctx.Value(projectExecutionKey{}) == key {
		return ctx, func() {}, nil
	}
	ch, _ := projectExecutions.LoadOrStore(key, make(chan struct{}, 1))
	gate := ch.(chan struct{})
	select {
	case gate <- struct{}{}:
		return context.WithValue(ctx, projectExecutionKey{}, key), func() { <-gate }, nil
	case <-ctx.Done():
		return ctx, func() {}, ctx.Err()
	}
}
