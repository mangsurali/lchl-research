package service

import (
	"context"
	"testing"
)

func TestExecuteHashVerify(t *testing.T) {
	svc := NewComputeService()
	ctx := context.Background()

	resp, err := svc.ExecuteHashVerify(ctx, 500, "test-payload")
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if resp.Iterations != 500 {
		t.Errorf("expected 500 iterations, got %d", resp.Iterations)
	}
	if len(resp.HashResult) == 0 {
		t.Errorf("expected non-empty hash result")
	}
	if resp.DurationMs <= 0 {
		t.Errorf("expected positive duration in ms, got %f", resp.DurationMs)
	}
}
