package harness

import (
	"ai-ppt-agent/internal/storage"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestOptionalUnlimitedBudgetAndAuditedUpdate(t *testing.T) {
	store, _ := storage.New(t.TempDir())
	defer store.Close()
	r, _ := New(store.Catalog)
	defer r.Close()
	r.Register("probe", func(ctx context.Context, x *Execution) (any, error) {
		for _, id := range []string{"a", "b", "c"} {
			if _, err := x.Step(ctx, id, "image", id, nil, true, func(context.Context) (any, error) { return true, nil }); err != nil {
				return nil, err
			}
		}
		return true, nil
	})
	task, err := r.Start("project", "probe", nil, Limits{Requests: 1, Images: 1})
	if err != nil {
		t.Fatal(err)
	}
	task = wait(t, r, task.ID)
	if task.Requests != 1 || task.Status != "failed" {
		t.Fatal(task)
	}
	// Explicit unlimited flags are separate from zero, which still forbids images.
	_, err = r.UpdateLimits(task.ID, Limits{RequestsUnlimited: true, ImagesUnlimited: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Resume(task.ID, false); err != nil {
		t.Fatal(err)
	}
	task = wait(t, r, task.ID)
	if task.Status != "succeeded" || task.Requests != 3 || task.Images != 3 || !task.Steps[0].CacheHit {
		t.Fatal(task)
	}
	var events int
	if err = store.Catalog.QueryRow("SELECT count(*) FROM harness_events WHERE task_id=? AND type=?", task.ID, "run.limits_updated").Scan(&events); err != nil || events != 1 {
		t.Fatalf("missing audit %d %v", events, err)
	}
	task, err = r.Start("project", "probe", nil, Limits{RequestsUnlimited: true, Images: 0})
	if err != nil {
		t.Fatal(err)
	}
	task = wait(t, r, task.ID)
	if task.Status != "failed" || task.Requests != 0 || task.Images != 0 {
		t.Fatal(task)
	}
}

func TestFailedResponseIsPersistedWithoutMarkingSuccess(t *testing.T) {
	store, _ := storage.New(t.TempDir())
	defer store.Close()
	r, _ := New(store.Catalog)
	defer r.Close()
	r.Register("probe", func(ctx context.Context, x *Execution) (any, error) {
		return x.Step(ctx, "scene", "vision", "hash", nil, false, func(context.Context) (any, error) {
			return map[string]any{"rawResponse": "{malformed", "usage": 20}, fmt.Errorf("SCENE_RECONSTRUCTION_INVALID: JSON")
		})
	})
	task, err := r.Start("project", "probe", nil, Limits{Requests: 1})
	if err != nil {
		t.Fatal(err)
	}
	task = wait(t, r, task.ID)
	var out map[string]any
	if len(task.Steps) != 1 || task.Steps[0].Status != "failed" || json.Unmarshal(task.Steps[0].Output, &out) != nil || out["rawResponse"] != "{malformed" {
		t.Fatal(task)
	}
}

func wait(t *testing.T, r *Runner, id string) Task {
	t.Helper()
	for i := 0; i < 2000; i++ {
		task, e := r.Get(id)
		if e != nil {
			t.Fatal(e)
		}
		if task.Status != "running" && task.Status != "queued" {
			r.mu.Lock()
			active := r.active[id] != nil
			r.mu.Unlock()
			if !active {
				return task
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("timeout")
	return Task{}
}
func TestRecoveryReusesSuccessfulCheckpointsAndCountsRequests(t *testing.T) {
	store, e := storage.New(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer store.Close()
	r, e := New(store.Catalog)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	var first atomic.Int32
	fail := true
	r.Register("probe", func(ctx context.Context, x *Execution) (any, error) {
		a, e := x.Step(ctx, "one", "text", "fixed-v1", nil, false, func(context.Context) (any, error) { first.Add(1); return "saved", nil })
		if e != nil {
			return nil, e
		}
		_, e = x.Step(ctx, "two", "text", "fixed-v1", nil, false, func(context.Context) (any, error) {
			if fail {
				return nil, fmt.Errorf("SCHEMA_INVALID: explicit local failure")
			}
			return "finished", nil
		})
		return a, e
	})
	task, e := r.Start("project", "probe", map[string]any{}, Limits{Requests: 3})
	if e != nil {
		t.Fatal(e)
	}
	task = wait(t, r, task.ID)
	if task.Status != "failed" || task.Requests != 2 {
		t.Fatalf("%+v", task)
	}
	fail = false
	if _, e = r.Resume(task.ID, false); e != nil {
		t.Fatal(e)
	}
	task = wait(t, r, task.ID)
	if task.Status != "succeeded" || task.Requests != 3 || first.Load() != 1 || !task.Steps[0].CacheHit {
		t.Fatalf("cache/resume failed: %+v", task)
	}
}
func TestUnknownOutcomeNeedsExplicitConfirmation(t *testing.T) {
	store, _ := storage.New(t.TempDir())
	defer store.Close()
	r, e := New(store.Catalog)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	r.Register("probe", func(ctx context.Context, x *Execution) (any, error) {
		return x.Step(ctx, "remote", "image", "hash", nil, true, func(context.Context) (any, error) { return nil, fmt.Errorf("PROVIDER_INTERRUPTED: timeout") })
	})
	task, e := r.Start("project", "probe", nil, Limits{Requests: 3, Images: 2})
	if e != nil {
		t.Fatal(e)
	}
	task = wait(t, r, task.ID)
	if task.Steps[0].Status != "outcome_unknown" {
		t.Fatal(task)
	}
	if _, e = r.Resume(task.ID, false); e == nil {
		t.Fatal("unknown outcome repeated without confirmation")
	}
}
func TestBudgetPreventsSecondExternalCall(t *testing.T) {
	store, _ := storage.New(t.TempDir())
	defer store.Close()
	r, _ := New(store.Catalog)
	defer r.Close()
	calls := 0
	r.Register("probe", func(ctx context.Context, x *Execution) (any, error) {
		for _, id := range []string{"a", "b"} {
			_, e := x.Step(ctx, id, "text", id, nil, false, func(context.Context) (any, error) { calls++; return true, nil })
			if e != nil {
				return nil, e
			}
		}
		return true, nil
	})
	task, e := r.Start("project", "probe", nil, Limits{Requests: 1})
	if e != nil {
		t.Fatal(e)
	}
	task = wait(t, r, task.ID)
	if task.Status != "failed" || calls != 1 || task.Requests != 1 {
		t.Fatalf("budget exceeded %+v calls=%d", task, calls)
	}
}

func TestStepAuthorizationHappensBeforeChargingAndPersistsTool(t *testing.T) {
	store, _ := storage.New(t.TempDir())
	defer store.Close()
	r, _ := New(store.Catalog)
	defer r.Close()
	var authorized bool
	r.SetAuthorizer(func(kind, tool string, skills any) error {
		authorized = kind == "llm.text" && tool == "GenerateText" && skills == "bound"
		return fmt.Errorf("SKILL_PERMISSION_DENIED")
	})
	r.Register("probe", func(ctx context.Context, x *Execution) (any, error) {
		_, err := x.StepWithTool(ctx, "blocked", "llm.text", "GenerateText", "hash", "bound", false, func(context.Context) (any, error) {
			t.Fatal("external function ran after authorization denial")
			return nil, nil
		})
		return nil, err
	})
	task, err := r.Start("project", "probe", nil, Limits{Requests: 1})
	if err != nil {
		t.Fatal(err)
	}
	task = wait(t, r, task.ID)
	if !authorized || task.Requests != 0 || len(task.Steps) != 0 || task.Status != "failed" {
		t.Fatalf("authorization was not enforced before charging: %+v", task)
	}
}

func TestStepStoresExplicitTool(t *testing.T) {
	store, _ := storage.New(t.TempDir())
	defer store.Close()
	r, _ := New(store.Catalog)
	defer r.Close()
	r.Register("probe", func(ctx context.Context, x *Execution) (any, error) {
		_, err := x.StepWithTool(ctx, "ok", "llm.text", "GenerateText", "hash", "bound", false, func(context.Context) (any, error) { return true, nil })
		return true, err
	})
	task, err := r.Start("project", "probe", nil, Limits{Requests: 1})
	if err != nil {
		t.Fatal(err)
	}
	task = wait(t, r, task.ID)
	if task.Status != "succeeded" || len(task.Steps) != 1 || task.Steps[0].Tool != "GenerateText" {
		t.Fatalf("tool binding not persisted: %+v", task)
	}
}

func TestContractInputIsValidatedBeforeChargingAndOutputBeforeCheckpoint(t *testing.T) {
	store, _ := storage.New(t.TempDir())
	defer store.Close()
	r, _ := New(store.Catalog)
	defer r.Close()
	allowInput := false
	allowOutput := false
	r.SetContractValidator(func(_ any, direction string, raw []byte) error {
		if direction == "input" && allowInput && string(raw) == "{\"ok\":true}" {
			return nil
		}
		if direction == "output" && allowOutput && string(raw) == "{\"valid\":true}" {
			return nil
		}
		return fmt.Errorf("CONTRACT_REJECTED")
	})
	calls := 0
	r.Register("probe", func(ctx context.Context, x *Execution) (any, error) {
		_, err := x.StepWithContract(ctx, "remote", "llm.text", "GenerateText", "stable-input", "skill-contract-v1", false, map[string]bool{"ok": true}, func(context.Context) (any, error) {
			calls++
			return map[string]bool{"valid": true}, nil
		})
		return true, err
	})
	task, err := r.Start("project", "probe", nil, Limits{Requests: 2})
	if err != nil {
		t.Fatal(err)
	}
	task = wait(t, r, task.ID)
	if task.Status != "failed" || calls != 0 || task.Requests != 0 || len(task.Steps) != 0 {
		t.Fatalf("invalid input reached provider or budget: %+v calls=%d", task, calls)
	}
	allowInput = true
	if _, err = r.Retry(task.ID, false, nil); err != nil {
		t.Fatal(err)
	}
	task = wait(t, r, task.ID)
	if task.Status != "failed" || calls != 1 || task.Requests != 1 || len(task.Steps) != 1 || task.Steps[0].Status != "failed" || string(task.Steps[0].Output) != "{\"valid\":true}" {
		t.Fatalf("invalid output was not retained as failed evidence: %+v calls=%d", task, calls)
	}
	allowOutput = true
	if _, err = r.Retry(task.ID, false, nil); err != nil {
		t.Fatal(err)
	}
	task = wait(t, r, task.ID)
	if task.Status != "succeeded" || calls != 2 || task.Steps[0].Status != "succeeded" || task.Steps[0].Attempt != 2 {
		t.Fatalf("failed invalid output was reused: %+v calls=%d", task, calls)
	}
}

func TestRetryLimitIsCumulativeAndEnforced(t *testing.T) {
	store, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	r, err := New(store.Catalog)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	var calls atomic.Int32
	r.Register("always-fails", func(ctx context.Context, x *Execution) (any, error) {
		return x.Step(ctx, "operation", "text", "stable-input", nil, false, func(context.Context) (any, error) {
			calls.Add(1)
			return nil, fmt.Errorf("LOCAL_FAILURE: expected test failure")
		})
	})

	maxRetries := 2
	task, err := r.Start("project", "always-fails", nil, Limits{Requests: 1, MaxRetries: &maxRetries})
	if err != nil {
		t.Fatal(err)
	}
	task = wait(t, r, task.ID)
	for expected := 1; expected <= maxRetries; expected++ {
		if _, err = r.Retry(task.ID, false, nil); err != nil {
			t.Fatalf("retry %d was rejected: %v", expected, err)
		}
		task = wait(t, r, task.ID)
		if task.Status != "failed" || task.RetryCount != expected {
			t.Fatalf("retry count did not accumulate: expected=%d task=%+v", expected, task)
		}
	}
	if _, err = r.Retry(task.ID, false, nil); err == nil || !strings.HasPrefix(err.Error(), "RETRY_EXHAUSTED:") {
		t.Fatalf("expected exhausted retry limit, got %v", err)
	}
	task, err = r.Get(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if task.Status != "failed" || task.RetryCount != maxRetries || task.Requests != 3 || calls.Load() != 3 {
		t.Fatalf("exhausted retry changed task or lost cumulative usage: task=%+v calls=%d", task, calls.Load())
	}
}

func TestRetryRequiresUnknownConfirmationAndReusesSuccessfulCheckpoints(t *testing.T) {
	store, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	r, err := New(store.Catalog)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	var checkpointCalls, uncertainCalls atomic.Int32
	r.Register("unknown-then-succeeds", func(ctx context.Context, x *Execution) (any, error) {
		if _, stepErr := x.Step(ctx, "checkpoint", "text", "checkpoint-v1", nil, false, func(context.Context) (any, error) {
			checkpointCalls.Add(1)
			return "kept-result", nil
		}); stepErr != nil {
			return nil, stepErr
		}
		_, stepErr := x.Step(ctx, "uncertain", "image", "image-v1", nil, true, func(context.Context) (any, error) {
			if uncertainCalls.Add(1) == 1 {
				return nil, fmt.Errorf("PROVIDER_INTERRUPTED: response status unknown")
			}
			return "completed-after-confirmation", nil
		})
		return "workflow-complete", stepErr
	})

	maxRetries := 1
	task, err := r.Start("project", "unknown-then-succeeds", nil, Limits{Requests: 5, Images: 2, MaxRetries: &maxRetries})
	if err != nil {
		t.Fatal(err)
	}
	task = wait(t, r, task.ID)
	if task.Status != "failed" || len(task.Steps) != 2 || task.Steps[1].Status != "outcome_unknown" {
		t.Fatalf("expected uncertain remote step: %+v", task)
	}
	if _, err = r.Retry(task.ID, false, nil); err == nil || !strings.HasPrefix(err.Error(), "OUTCOME_UNKNOWN:") {
		t.Fatalf("retry without confirmation was not rejected: %v", err)
	}
	afterRejectedRetry, err := r.Get(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterRejectedRetry.RetryCount != 0 || afterRejectedRetry.Status != "failed" || afterRejectedRetry.Requests != 2 {
		t.Fatalf("rejected retry changed task state: %+v", afterRejectedRetry)
	}

	if _, err = r.Retry(task.ID, true, nil); err != nil {
		t.Fatalf("confirmed retry was rejected: %v", err)
	}
	task = wait(t, r, task.ID)
	if task.Status != "succeeded" || task.RetryCount != 1 || !task.RetryConfirmedUnknown {
		t.Fatalf("confirmed retry did not complete: %+v", task)
	}
	if checkpointCalls.Load() != 1 || uncertainCalls.Load() != 2 || task.Requests != 3 {
		t.Fatalf("retry reran a successful step or skipped the uncertain step: task=%+v checkpointCalls=%d uncertainCalls=%d", task, checkpointCalls.Load(), uncertainCalls.Load())
	}
	if len(task.Steps) != 2 || task.Steps[0].Status != "succeeded" || !task.Steps[0].CacheHit || string(task.Steps[0].Output) != `"kept-result"` {
		t.Fatalf("successful checkpoint was not preserved and reused: %+v", task.Steps)
	}
	if task.Steps[1].Status != "succeeded" || task.Steps[1].Attempt != 2 || string(task.Steps[1].Output) != `"completed-after-confirmation"` {
		t.Fatalf("uncertain step was not retried successfully: %+v", task.Steps[1])
	}
}

func TestRetryRejectsSucceededAndActiveTasks(t *testing.T) {
	store, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	r, err := New(store.Catalog)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	r.Register("quick-success", func(context.Context, *Execution) (any, error) { return "done", nil })

	succeeded, err := r.Start("project", "quick-success", nil, Limits{Requests: 1})
	if err != nil {
		t.Fatal(err)
	}
	succeeded = wait(t, r, succeeded.ID)
	if succeeded.Status != "succeeded" {
		t.Fatalf("setup task did not succeed: %+v", succeeded)
	}
	if _, err = r.Retry(succeeded.ID, false, nil); err == nil || err.Error() != "RUN_ALREADY_COMPLETE" {
		t.Fatalf("succeeded task was not excluded from retries: %v", err)
	}

	entered := make(chan struct{})
	release := make(chan struct{})
	r.Register("blocked", func(ctx context.Context, _ *Execution) (any, error) {
		close(entered)
		select {
		case <-release:
			return "done", nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	active, err := r.Start("project", "blocked", nil, Limits{Requests: 1})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for active task handler")
	}
	_, retryErr := r.Retry(active.ID, false, nil)
	close(release)
	if retryErr == nil || retryErr.Error() != "RUN_ACTIVE" {
		t.Fatalf("active task was not excluded from retries: %v", retryErr)
	}
	active = wait(t, r, active.ID)
	if active.Status != "succeeded" {
		t.Fatalf("active setup task did not finish: %+v", active)
	}
}
