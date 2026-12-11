package harness

import (
	"ai-ppt-agent/internal/storage"
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
)

func TestLocalCancelRestartRetryReusesCheckpointsWithoutProviderOrBudget(t *testing.T) {
	store, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	r, err := New(store.Catalog)
	if err != nil {
		t.Fatal(err)
	}
	var first, providers atomic.Int32
	started := make(chan struct{})
	r.SetAuthorizer(func(string, string, any) error { providers.Add(1); return fmt.Errorf("provider must not be used") })
	r.RegisterLocal("import-test", func(ctx context.Context, x *Execution) (any, error) {
		if _, err := x.LocalStep(ctx, "page-1", "source/version/page1", func(context.Context) (any, error) { first.Add(1); return "原文", nil }); err != nil {
			return nil, err
		}
		return x.LocalStep(ctx, "page-2", "source/version/page2", func(ctx context.Context) (any, error) { close(started); <-ctx.Done(); return nil, ctx.Err() })
	})
	if _, err = r.Start("project", "import-test", nil, Limits{Requests: 1}); err == nil {
		t.Fatal("local task accepted model budget")
	}
	task, err := r.Start("project", "import-test", nil, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	if err = r.Cancel(task.ID); err != nil {
		t.Fatal(err)
	}
	task = wait(t, r, task.ID)
	if task.Status != "cancelled" || task.Steps[1].Status != "cancelled" {
		t.Fatal(task)
	}
	r.Close()
	// Model a process exit while the last local step was running.
	task.Status = "running"
	task.Steps[1].Status = "running"
	if err = r.save(task, "test.crashed"); err != nil {
		t.Fatal(err)
	}
	r, err = New(store.Catalog)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	task, err = r.Get(task.ID)
	if err != nil || task.Steps[1].Status != "interrupted" || strings.Contains(task.Error, "远端") {
		t.Fatal(task, err)
	}
	r.RegisterLocal("import-test", func(ctx context.Context, x *Execution) (any, error) {
		if _, err := x.LocalStep(ctx, "page-1", "source/version/page1", func(context.Context) (any, error) { first.Add(1); return "duplicate", nil }); err != nil {
			return nil, err
		}
		return x.LocalStep(ctx, "page-2", "source/version/page2", func(context.Context) (any, error) { return "完成", nil })
	})
	if _, err = r.Retry(task.ID, false, nil); err != nil {
		t.Fatal(err)
	}
	task = wait(t, r, task.ID)
	if task.Status != "succeeded" || first.Load() != 1 || providers.Load() != 0 || !task.Steps[0].CacheHit || task.Steps[1].Attempt != 2 || task.Requests != 0 || task.Images != 0 || task.EstimatedUSD != 0 || task.RetryAllowance.Requests != 0 {
		t.Fatalf("bad local recovery: %+v first=%d", task, first.Load())
	}
}

func TestLocalTaskRejectsProviderStepsAndChangedSourceCheckpoint(t *testing.T) {
	store, _ := storage.New(t.TempDir())
	defer store.Close()
	r, _ := New(store.Catalog)
	defer r.Close()
	r.RegisterLocal("provider-denied", func(ctx context.Context, x *Execution) (any, error) {
		return x.Step(ctx, "remote", "text", "h", nil, false, func(context.Context) (any, error) { t.Error("provider executed"); return true, nil })
	})
	task, err := r.Start("project", "provider-denied", nil, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	task = wait(t, r, task.ID)
	if task.Status != "failed" || !strings.Contains(task.Error, "LOCAL_PROVIDER_DENIED") || task.Requests != 0 {
		t.Fatal(task)
	}
	r.RegisterLocal("hash", func(ctx context.Context, x *Execution) (any, error) {
		if _, err := x.LocalStep(ctx, "one", "version1", func(context.Context) (any, error) { return true, nil }); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("injected stop")
	})
	task, err = r.Start("project", "hash", nil, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	task = wait(t, r, task.ID)
	r.RegisterLocal("hash", func(ctx context.Context, x *Execution) (any, error) {
		return x.LocalStep(ctx, "one", "version2", func(context.Context) (any, error) { t.Error("changed checkpoint executed"); return true, nil })
	})
	if _, err = r.Retry(task.ID, false, nil); err != nil {
		t.Fatal(err)
	}
	task = wait(t, r, task.ID)
	if !strings.Contains(task.Error, "CHECKPOINT_INPUT_CHANGED") {
		t.Fatal(task)
	}
}
