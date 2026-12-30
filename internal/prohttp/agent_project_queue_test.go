package prohttp

import (
	"context"
	"testing"
	"time"
)

func TestProjectExecutionQueueAndNestedCalls(t *testing.T) {
	service := modelConnections{}
	ctx, release, err := service.acquireProjectExecution(t.Context(), 99991)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	nested, done, err := service.acquireProjectExecution(ctx, 99991)
	if err != nil || nested == nil {
		t.Fatal(err)
	}
	done()
	timeout, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, _, err := service.acquireProjectExecution(timeout, 99991); err == nil {
		t.Fatal("concurrent execution was admitted")
	}
	_, other, err := service.acquireProjectExecution(t.Context(), 99992)
	if err != nil {
		t.Fatal(err)
	}
	other()
}
