package harness

import (
	"ai-ppt-agent/internal/storage"
	"context"
	"encoding/json"
	"fmt"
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
			return task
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
