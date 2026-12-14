package store

import (
	"context"
	"testing"
	"time"
)

func TestMutationQueueLifecycle(t *testing.T) {
	ctx := context.Background()
	s, err := OpenMemory(ctx)
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	defer s.Close()

	now := time.Now().Truncate(time.Second)
	m := Mutation{
		ID:           "mut-1",
		AccountID:    "acc-1",
		Op:           "move",
		Folder:       "inbox",
		TargetFolder: "trash",
		UIDs:         []uint32{10, 11, 12},
		NextAttempt:  now,
		CreatedAt:    now,
	}
	if err := s.EnqueueMutation(ctx, m); err != nil {
		t.Fatalf("EnqueueMutation: %v", err)
	}

	pending, err := s.PendingMutations(ctx, now)
	if err != nil {
		t.Fatalf("PendingMutations: %v", err)
	}
	if len(pending) != 1 || len(pending[0].UIDs) != 3 || pending[0].Op != "move" {
		t.Fatalf("PendingMutations = %+v", pending)
	}

	retryAt := now.Add(30 * time.Second)
	if err := s.MarkMutationFailed(ctx, "mut-1", 1, "timeout", retryAt); err != nil {
		t.Fatalf("MarkMutationFailed: %v", err)
	}
	pendingNow, err := s.PendingMutations(ctx, now.Add(5*time.Second))
	if err != nil {
		t.Fatalf("PendingMutations before retry: %v", err)
	}
	if len(pendingNow) != 0 {
		t.Fatalf("expected 0 pending before retryAt, got %d", len(pendingNow))
	}

	pendingLater, err := s.PendingMutations(ctx, retryAt)
	if err != nil {
		t.Fatalf("PendingMutations at retryAt: %v", err)
	}
	if len(pendingLater) != 1 || pendingLater[0].Attempts != 1 {
		t.Fatalf("PendingMutations at retryAt = %+v", pendingLater)
	}

	if err := s.RemoveMutation(ctx, "mut-1"); err != nil {
		t.Fatalf("RemoveMutation: %v", err)
	}
	pendingEnd, err := s.PendingMutations(ctx, retryAt)
	if err != nil {
		t.Fatalf("PendingMutations after remove: %v", err)
	}
	if len(pendingEnd) != 0 {
		t.Fatalf("expected 0 pending after remove, got %d", len(pendingEnd))
	}
}
