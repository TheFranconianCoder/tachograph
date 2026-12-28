package gitflow

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/TheFranconianCoder/tachograph/internal/snapshotgate"
)

func TestManagerSerializesProjects(t *testing.T) {
	manager := NewManager(ManagerOptions{PreviewLimit: 1024})
	defer manager.Close()

	release := make(chan struct{})
	started := make(chan struct{})
	first, err := manager.Submit("project-a", "stage", "/worktree", "", true, func(context.Context) (Result, error) {
		close(started)
		<-release

		return Result{State: "succeeded", Output: "staged 2 files"}, nil
	})
	if err != nil {
		t.Fatalf("Submit(first): %v", err)
	}
	<-started

	if _, err := manager.Submit("project-a", "commit", "/worktree", "msg", true, func(context.Context) (Result, error) {
		return Result{}, nil
	}); !errors.Is(err, ErrOperationBusy) {
		t.Errorf("second operation error = %v, want ErrOperationBusy", err)
	}

	other, err := manager.Submit("project-b", "stage", "/other", "", true, func(context.Context) (Result, error) {
		return Result{State: "succeeded"}, nil
	})
	if err != nil {
		t.Fatalf("Submit(other project): %v", err)
	}
	if finished := waitOperation(t, manager, other.ID); finished.State != OperationSucceeded {
		t.Errorf("other operation = %+v", finished)
	}

	close(release)
	finished := waitOperation(t, manager, first.ID)
	if finished.State != OperationSucceeded || finished.Output != "staged 2 files" {
		t.Errorf("first operation = %+v", finished)
	}
}

func TestManagerClassifiesErrors(t *testing.T) {
	manager := NewManager(ManagerOptions{})
	defer manager.Close()

	rejected, err := manager.Submit("p", "commit", "/w", "", true, func(context.Context) (Result, error) {
		return Result{}, ErrNoStagedChanges
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	finished := waitOperation(t, manager, rejected.ID)
	if finished.State != OperationRejected || !strings.Contains(finished.Error, ErrNoStagedChanges.Error()) {
		t.Errorf("rejected operation = %+v", finished)
	}

	failed, err := manager.Submit("p", "commit", "/w", "", true, func(context.Context) (Result, error) {
		return Result{}, errors.New("git commit failed")
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	finished = waitOperation(t, manager, failed.ID)
	if finished.State != OperationFailed || !strings.Contains(finished.Output, "git commit failed") {
		t.Errorf("failed operation = %+v", finished)
	}
}

func TestManagerCancel(t *testing.T) {
	manager := NewManager(ManagerOptions{})
	defer manager.Close()

	started := make(chan struct{})
	fetch, err := manager.Submit("p", "fetch", "/w", "", false, func(ctx context.Context) (Result, error) {
		close(started)
		<-ctx.Done()

		return Result{}, ctx.Err()
	})
	if err != nil {
		t.Fatalf("Submit(fetch): %v", err)
	}
	<-started
	if err := manager.Cancel(fetch.ID); err != nil {
		t.Fatalf("Cancel(fetch): %v", err)
	}
	if finished := waitOperation(t, manager, fetch.ID); finished.State != OperationCancelled {
		t.Errorf("fetch operation = %+v, want cancelled", finished)
	}

	pullStarted := make(chan struct{})
	release := make(chan struct{})
	pull, err := manager.Submit("p", "pull", "/w", "", false, func(ctx context.Context) (Result, error) {
		close(pullStarted)
		<-release

		return Result{}, nil
	})
	if err != nil {
		t.Fatalf("Submit(pull): %v", err)
	}
	<-pullStarted
	if err := manager.Cancel(pull.ID); !errors.Is(err, ErrNotCancellable) {
		t.Errorf("Cancel(pull) error = %v, want ErrNotCancellable", err)
	}
	close(release)
	if finished := waitOperation(t, manager, pull.ID); finished.State != OperationSucceeded {
		t.Errorf("pull operation = %+v, want succeeded", finished)
	}
	if err := manager.Cancel("op_missing"); !errors.Is(err, ErrUnknownOperation) {
		t.Errorf("Cancel(missing) error = %v, want ErrUnknownOperation", err)
	}
}

func TestManagerHoldsWriteGateForMutatingOperations(t *testing.T) {
	gate := snapshotgate.New()
	manager := NewManager(ManagerOptions{Gate: gate})
	defer manager.Close()

	started := make(chan struct{})
	release := make(chan struct{})
	operation, err := manager.Submit("p", "pull", "/worktree", "", true, func(context.Context) (Result, error) {
		close(started)
		<-release

		return Result{State: "succeeded"}, nil
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	<-started

	readFinished := make(chan struct{})
	go func() {
		_ = gate.Read("/worktree", func() error {
			close(readFinished)

			return nil
		})
	}()

	select {
	case <-readFinished:
		t.Fatal("a snapshot read entered the worktree while the pull held the write lock")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	waitOperation(t, manager, operation.ID)
	select {
	case <-readFinished:
	case <-time.After(time.Second):
		t.Fatal("the snapshot read did not continue after the pull finished")
	}
}

func TestManagerBoundsOutput(t *testing.T) {
	manager := NewManager(ManagerOptions{PreviewLimit: 32})
	defer manager.Close()

	operation, err := manager.Submit("p", "stage", "/w", "", true, func(context.Context) (Result, error) {
		return Result{State: "succeeded", Output: strings.Repeat("line\n", 100)}, nil
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	finished := waitOperation(t, manager, operation.ID)
	if !strings.Contains(finished.Output, "(output truncated)") {
		t.Errorf("output = %q, want a truncation marker", finished.Output)
	}
	if len(finished.Output) > 64 {
		t.Errorf("output = %q, want a bounded buffer", finished.Output)
	}
}

func TestManagerPreviewAndDetailOutput(t *testing.T) {
	manager := NewManager(ManagerOptions{PreviewLimit: 64, DetailLimit: 512})
	defer manager.Close()

	lines := strings.Repeat("secret https://user:token@example.com/repo line\n", 100)
	operation, err := manager.Submit("p", "commit", "/w", "", true, func(context.Context) (Result, error) {
		return Result{State: "succeeded", Output: lines}, nil
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	finished := waitOperation(t, manager, operation.ID)

	if !strings.Contains(finished.Output, "(output truncated)") {
		t.Errorf("preview = %q, want a truncation marker", finished.Output)
	}
	if strings.Contains(finished.Output, "token") {
		t.Errorf("preview leaked a credential: %q", finished.Output)
	}

	detail, ok := manager.DetailOutput(operation.ID)
	if !ok {
		t.Fatal("DetailOutput returned no operation")
	}
	if !detail.Truncated {
		t.Error("detail was not marked truncated")
	}
	if len(detail.Output) <= len(finished.Output) {
		t.Errorf("detail length %d <= preview length %d", len(detail.Output), len(finished.Output))
	}
	if strings.Contains(detail.Output, "token") {
		t.Errorf("detail leaked a credential: %q", detail.Output)
	}

	if _, ok := manager.DetailOutput("op_missing"); ok {
		t.Error("DetailOutput accepted an unknown id")
	}
}

func TestManagerClassifiesSquashConflict(t *testing.T) {
	manager := NewManager(ManagerOptions{})
	defer manager.Close()

	operation, err := manager.Submit("p", "squash", "/w", "", true, func(context.Context) (Result, error) {
		return Result{Conflicts: []string{"a.txt"}}, &SquashConflictError{Paths: []string{"a.txt"}}
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	finished := waitOperation(t, manager, operation.ID)
	if finished.State != OperationConflicted || len(finished.Conflicts) != 1 || finished.Conflicts[0] != "a.txt" {
		t.Errorf("conflicted operation = %+v", finished)
	}
}

func TestManagerCloseCancels(t *testing.T) {
	manager := NewManager(ManagerOptions{})
	started := make(chan struct{})
	operation, err := manager.Submit("p", "stage", "/w", "", true, func(ctx context.Context) (Result, error) {
		close(started)
		<-ctx.Done()

		return Result{}, ctx.Err()
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	<-started
	manager.Close()

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		finished, ok := manager.Operation(operation.ID)
		if ok && finished.State == OperationCancelled {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	finished, _ := manager.Operation(operation.ID)
	t.Fatalf("operation = %+v, want cancelled", finished)
}

func waitOperation(t *testing.T, manager *Manager, id string) Operation {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		operation, ok := manager.Operation(id)
		if ok {
			switch operation.State {
			case OperationSucceeded, OperationFailed, OperationRejected, OperationConflicted, OperationCancelled:
				return operation
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("operation %s did not finish", id)

	return Operation{}
}
