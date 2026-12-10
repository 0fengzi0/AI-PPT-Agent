package skills

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
)

type instructionMemoryStore struct {
	values map[string][]byte
	fail   bool
}

func (s *instructionMemoryStore) GetSetting(key string, target any) error {
	value, ok := s.values[key]
	if !ok {
		return sql.ErrNoRows
	}
	return json.Unmarshal(value, target)
}

func (s *instructionMemoryStore) SetSetting(key string, value any) error {
	if s.fail {
		return errors.New("test write failure")
	}
	encoded, err := json.Marshal(value)
	if err == nil {
		s.values[key] = encoded
	}
	return err
}

func (s *instructionMemoryStore) DeleteSetting(key string) error {
	if s.fail {
		return errors.New("test delete failure")
	}
	delete(s.values, key)
	return nil
}

func promptRegistry(t *testing.T) (*Registry, *instructionMemoryStore, Detail) {
	t.Helper()
	store := &instructionMemoryStore{values: map[string][]byte{}}
	r, err := NewWithStore(store)
	if err != nil {
		t.Fatal(err)
	}
	original, err := r.Get("requirement-analysis")
	if err != nil {
		t.Fatal(err)
	}
	return r, store, original
}

func TestPromptOverridePersistsAndResetUsesImmutableOriginal(t *testing.T) {
	r, store, original := promptRegistry(t)
	if original.Instructions != original.OriginalInstructions || original.Customized {
		t.Fatalf("unexpected original: %+v", original)
	}
	// Editing text that resembles metadata cannot change the runtime contract.
	body := strings.ReplaceAll(original.Instructions, "version: 0.1.0", "version: user text") + "\n中文修改与原样保留的 <tag>、引号 \" 和尾部\n"
	saved, err := r.SaveInstructions(original.ID, body, original.Digest)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Instructions != body || !saved.Customized || saved.Digest == original.Digest || saved.OriginalInstructions != original.Instructions || saved.Version != original.Version || !saved.Builtin {
		t.Fatalf("incorrect saved prompt: %+v", saved)
	}
	prompt, refs, err := r.Prompt(original.ID)
	if err != nil || !strings.Contains(prompt, body) || len(refs) != 1 || refs[0].Digest != saved.Digest || refs[0].Instructions != "" {
		t.Fatalf("runtime did not use saved prompt: %s, %+v, %v", prompt, refs, err)
	}
	if err := r.AuthorizeStep("llm.text", "GenerateText", refs); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewWithStore(store)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := reopened.Get(original.ID)
	if got.Instructions != body || got.Digest != saved.Digest || got.OriginalInstructions != original.Instructions {
		t.Fatal("override was not restored on reopen")
	}
	reset, err := reopened.ResetInstructions(original.ID, saved.Digest)
	if err != nil || reset.Instructions != original.Instructions || reset.Digest != original.Digest || reset.Customized {
		t.Fatalf("reset: %+v, %v", reset, err)
	}
	if _, ok := store.values[instructionsKey(original.ID)]; ok {
		t.Fatal("reset must delete the override, so future built-in updates apply")
	}
	reopened, err = NewWithStore(store)
	if err != nil {
		t.Fatal(err)
	}
	got, _ = reopened.Get(original.ID)
	if got.Instructions != original.Instructions || got.Customized {
		t.Fatal("reset did not persist")
	}
}

func TestPromptFailureAndStaleEditsPreserveLastSavedText(t *testing.T) {
	r, store, original := promptRegistry(t)
	for _, test := range []struct{ name, id, body, digest, code string }{
		{"empty", original.ID, " \n\t", original.Digest, "SKILL_PROMPT_EMPTY"},
		{"large", original.ID, strings.Repeat("x", MaxInstructionsBytes+1), original.Digest, "SKILL_PROMPT_TOO_LARGE"},
		{"missing version", original.ID, "valid", "", "SKILL_REVISION_REQUIRED"},
		{"missing skill", "../unknown", "valid", original.Digest, "SKILL_NOT_FOUND"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := r.SaveInstructions(test.id, test.body, test.digest); err == nil || !strings.HasPrefix(err.Error(), test.code) {
				t.Fatalf("expected %s, got %v", test.code, err)
			}
		})
	}
	store.fail = true
	if _, err := r.SaveInstructions(original.ID, "new prompt", original.Digest); err == nil {
		t.Fatal("failed storage write unexpectedly succeeded")
	}
	got, _ := r.Get(original.ID)
	if got.Instructions != original.Instructions || len(store.values) != 0 {
		t.Fatal("failed save changed the current prompt")
	}
	store.fail = false
	saved, err := r.SaveInstructions(original.ID, "first saved prompt", original.Digest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.SaveInstructions(original.ID, "stale overwrite", original.Digest); err == nil || !strings.HasPrefix(err.Error(), "SKILL_PROMPT_CONFLICT") {
		t.Fatalf("stale save was accepted: %v", err)
	}
	if _, err = r.ResetInstructions(original.ID, original.Digest); err == nil || !strings.HasPrefix(err.Error(), "SKILL_PROMPT_CONFLICT") {
		t.Fatalf("stale reset was accepted: %v", err)
	}
	store.fail = true
	if _, err = r.ResetInstructions(original.ID, saved.Digest); err == nil {
		t.Fatal("failed reset unexpectedly succeeded")
	}
	got, _ = r.Get(original.ID)
	if got.Instructions != saved.Instructions || got.Digest != saved.Digest {
		t.Fatal("failed/stale reset changed the saved prompt")
	}
	store.fail = false
	got, err = r.SaveInstructions(original.ID, original.Instructions, saved.Digest)
	if err != nil || got.Customized || len(store.values) != 0 {
		t.Fatalf("saving the original must clear customization: %+v, %v", got, err)
	}
}

func TestConcurrentPromptEditsOnlySaveOneBaseRevision(t *testing.T) {
	r, _, original := promptRegistry(t)
	start := make(chan struct{})
	results := make(chan error, 2)
	var workers sync.WaitGroup
	for _, body := range []string{"concurrent A", "concurrent B"} {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			_, err := r.SaveInstructions(original.ID, body, original.Digest)
			results <- err
		}()
	}
	close(start)
	for range 20 {
		_, _, _ = r.Prompt(original.ID)
		_ = r.List()
	}
	workers.Wait()
	close(results)
	succeeded, conflicts := 0, 0
	for err := range results {
		if err == nil {
			succeeded++
		} else if strings.HasPrefix(err.Error(), "SKILL_PROMPT_CONFLICT") {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if succeeded != 1 || conflicts != 1 {
		t.Fatalf("saves=%d conflicts=%d", succeeded, conflicts)
	}
}
