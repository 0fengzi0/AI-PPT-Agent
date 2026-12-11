package harness

import (
	"ai-ppt-agent/internal/storage"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
)

type contractCacheSkillRef struct {
	ID             string `json:"id"`
	Version        string `json:"version"`
	Digest         string `json:"digest"`
	ContractDigest string `json:"contractDigest"`
}

type contractCacheProbe struct {
	refs         []contractCacheSkillRef
	input        map[string]any
	failSecond   bool
	firstCalls   atomic.Int32
	secondCalls  atomic.Int32
	outputChecks atomic.Int32
}

// Both steps use the same validator, but only the first succeeds initially.
// Retrying can therefore exercise a persisted checkpoint before new work.
func newContractCacheProbe(t *testing.T) (*Runner, *contractCacheProbe) {
	t.Helper()
	store, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	r, err := New(store.Catalog)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	p := &contractCacheProbe{
		refs: []contractCacheSkillRef{{ID: "visual-design", Version: "1.0.0", Digest: "instructions-v1", ContractDigest: "contract-v1"}},
		input: map[string]any{
			"prompt": "Make a slide",
			"layout": map[string]string{"theme": "light"},
		},
		failSecond: true,
	}
	r.SetContractValidator(func(_ any, direction string, raw []byte) error {
		switch direction {
		case "input":
			var input struct {
				Prompt string `json:"prompt"`
			}
			if err := json.Unmarshal(raw, &input); err != nil || input.Prompt == "" {
				return fmt.Errorf("CONTRACT_INPUT_INVALID: prompt is required")
			}
		case "output":
			p.outputChecks.Add(1)
			var output struct {
				Result string `json:"result"`
			}
			if err := json.Unmarshal(raw, &output); err != nil || output.Result != "saved" {
				return fmt.Errorf("CONTRACT_OUTPUT_INVALID: expected saved result")
			}
		default:
			return fmt.Errorf("unexpected contract direction %q", direction)
		}
		return nil
	})
	r.Register("contract-cache", func(ctx context.Context, x *Execution) (any, error) {
		first, err := x.StepWithContract(ctx, "one", "image.generate", "GenerateImage", "caller-fixed-v1", p.refs, true, p.input, func(context.Context) (any, error) {
			p.firstCalls.Add(1)
			return map[string]string{"result": "saved"}, nil
		})
		if err != nil {
			return nil, err
		}
		_, err = x.StepWithContract(ctx, "two", "llm.text", "GenerateText", "finish-v1", p.refs, false, map[string]string{"prompt": "Finish"}, func(context.Context) (any, error) {
			p.secondCalls.Add(1)
			if p.failSecond {
				return nil, fmt.Errorf("LOCAL_FAILURE: test gate")
			}
			return map[string]string{"result": "saved"}, nil
		})
		return first, err
	})
	return r, p
}

func startContractCacheProbe(t *testing.T, r *Runner, p *contractCacheProbe) Task {
	t.Helper()
	task, err := r.Start("project", "contract-cache", nil, Limits{Requests: 4, Images: 2, EstimateUSD: 10, TextUSD: 0.25, ImageUSD: 1.5})
	if err != nil {
		t.Fatal(err)
	}
	task = wait(t, r, task.ID)
	if task.Status != "failed" || task.Error != "LOCAL_FAILURE: test gate" || len(task.Steps) != 2 || task.Steps[0].Status != "succeeded" || task.Steps[1].Status != "failed" {
		t.Fatalf("setup did not preserve a successful checkpoint before failure: %+v", task)
	}
	if task.Requests != 2 || task.Images != 1 || task.EstimatedUSD != 1.75 || p.firstCalls.Load() != 1 || p.secondCalls.Load() != 1 || p.outputChecks.Load() != 1 {
		t.Fatalf("unexpected setup usage: task=%+v first=%d second=%d outputChecks=%d", task, p.firstCalls.Load(), p.secondCalls.Load(), p.outputChecks.Load())
	}
	return task
}

func retryContractCacheProbe(t *testing.T, r *Runner, id string) Task {
	t.Helper()
	if _, err := r.Retry(id, false, nil); err != nil {
		t.Fatal(err)
	}
	return wait(t, r, id)
}

func assertContractCacheNoNewCalls(t *testing.T, p *contractCacheProbe, before, after Task) {
	t.Helper()
	if after.Requests != before.Requests || after.Images != before.Images || after.EstimatedUSD != before.EstimatedUSD || p.firstCalls.Load() != 1 || p.secondCalls.Load() != 1 {
		t.Fatalf("rejected checkpoint caused a call or charge: before=%+v after=%+v first=%d second=%d", before, after, p.firstCalls.Load(), p.secondCalls.Load())
	}
	if len(after.Steps) != 2 || after.Steps[0].Attempt != 1 || after.Steps[0].CacheHit || after.Steps[0].InputHash != before.Steps[0].InputHash || after.Steps[1].Attempt != 1 {
		t.Fatalf("rejected checkpoint was reused or rerun: %+v", after.Steps)
	}
}

func TestContractCheckpointBindsSkillReferences(t *testing.T) {
	tests := []struct {
		name   string
		change func(*contractCacheSkillRef)
	}{
		{name: "unchanged binding reuses checkpoint"},
		{name: "contract digest changed", change: func(ref *contractCacheSkillRef) { ref.ContractDigest = "contract-v2" }},
		{name: "instruction digest changed", change: func(ref *contractCacheSkillRef) { ref.Digest = "instructions-v2" }},
		{name: "skill version changed", change: func(ref *contractCacheSkillRef) { ref.Version = "2.0.0" }},
		{name: "skill id changed", change: func(ref *contractCacheSkillRef) { ref.ID = "scene-reconstruction" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, p := newContractCacheProbe(t)
			before := startContractCacheProbe(t, r, p)
			p.failSecond = false
			if tt.change != nil {
				tt.change(&p.refs[0])
			}
			after := retryContractCacheProbe(t, r, before.ID)
			if tt.change == nil {
				if after.Status != "succeeded" || after.Requests != 3 || after.Images != 1 || after.EstimatedUSD != 2 || p.firstCalls.Load() != 1 || p.secondCalls.Load() != 2 {
					t.Fatalf("valid checkpoint was not reused with cumulative usage: task=%+v first=%d second=%d", after, p.firstCalls.Load(), p.secondCalls.Load())
				}
				if len(after.Steps) != 2 || !after.Steps[0].CacheHit || after.Steps[0].Status != "succeeded" || after.Steps[0].Attempt != 1 || string(after.Steps[0].Output) != string(before.Steps[0].Output) || after.Steps[1].Status != "succeeded" || after.Steps[1].Attempt != 2 || p.outputChecks.Load() != 3 {
					t.Fatalf("cache validation or checkpoint preservation failed: task=%+v outputChecks=%d", after, p.outputChecks.Load())
				}
				return
			}
			if after.Status != "failed" || !strings.HasPrefix(after.Error, "CHECKPOINT_INPUT_CHANGED:") {
				t.Fatalf("changed skill binding did not invalidate checkpoint: %+v", after)
			}
			assertContractCacheNoNewCalls(t, p, before, after)
		})
	}
}

func TestContractCheckpointRevalidatesPersistedOutput(t *testing.T) {
	r, p := newContractCacheProbe(t)
	before := startContractCacheProbe(t, r, p)
	corrupted, err := r.Get(before.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Keep valid JSON so persistence succeeds, while violating the output shape.
	corrupted.Steps[0].Output = json.RawMessage(`{"result":42}`)
	if err = r.save(corrupted, "test.checkpoint_corrupted"); err != nil {
		t.Fatal(err)
	}
	p.failSecond = false
	after := retryContractCacheProbe(t, r, before.ID)
	if after.Status != "failed" || !strings.HasPrefix(after.Error, "CHECKPOINT_CONTRACT_INVALID:") || !strings.Contains(after.Error, "CONTRACT_OUTPUT_INVALID") {
		t.Fatalf("invalid persisted output bypassed contract validation: %+v", after)
	}
	assertContractCacheNoNewCalls(t, p, before, after)
	if after.Steps[0].Status != "failed" || !strings.HasPrefix(after.Steps[0].Error, "CHECKPOINT_CONTRACT_INVALID:") || string(after.Steps[0].Output) != string(corrupted.Steps[0].Output) || p.outputChecks.Load() != 2 {
		t.Fatalf("invalid cached output was not retained as failed evidence: task=%+v outputChecks=%d", after, p.outputChecks.Load())
	}
}

func TestContractCheckpointBindsPayloadDespiteUnchangedCallerHash(t *testing.T) {
	r, p := newContractCacheProbe(t)
	before := startContractCacheProbe(t, r, p)
	// The caller hash and skill references stay fixed; only a nested value changes.
	p.input["layout"].(map[string]string)["theme"] = "dark"
	p.failSecond = false
	after := retryContractCacheProbe(t, r, before.ID)
	if after.Status != "failed" || !strings.HasPrefix(after.Error, "CHECKPOINT_INPUT_CHANGED:") {
		t.Fatalf("changed payload reused a checkpoint with the same caller hash: %+v", after)
	}
	assertContractCacheNoNewCalls(t, p, before, after)
}
