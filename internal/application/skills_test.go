package application

import (
	"ai-ppt-agent/internal/harness"
	"ai-ppt-agent/internal/providers"
	"ai-ppt-agent/internal/skills"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func skillResponse(t *testing.T, s *Service, method string, params map[string]any) skills.Detail {
	t.Helper()
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	response := s.Invoke(method, string(raw))
	if response.Error != nil {
		t.Fatalf("%s: %+v", method, response.Error)
	}
	return response.Result.(skills.Detail)
}

func TestSkillPromptBridgePersistsThroughServiceRestart(t *testing.T) {
	root := t.TempDir()
	s, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if s != nil {
			s.Close()
		}
	}()
	original := skillResponse(t, s, "Skill.Get", map[string]any{"id": "visual-design"})
	body := original.Instructions + "\n用户保存的视觉设计提示词\n"
	saved := skillResponse(t, s, "Skill.Save", map[string]any{"id": original.ID, "instructions": body, "expectedDigest": original.Digest})
	list := s.Invoke("Skill.List", "{}")
	encoded, _ := json.Marshal(list.Result)
	if list.Error != nil || strings.Contains(string(encoded), `"instructions":`) || strings.Contains(string(encoded), `"originalInstructions":`) {
		t.Fatalf("list should only expose metadata: %+v", list)
	}
	if response := s.Invoke("Skill.Get", `{"id":"unknown"}`); response.Error == nil || response.Error.Code != "SKILL_NOT_FOUND" {
		t.Fatalf("unknown skill: %+v", response)
	}
	s.Close()
	s = nil
	s, err = New(root)
	if err != nil {
		t.Fatal(err)
	}
	got := skillResponse(t, s, "Skill.Get", map[string]any{"id": original.ID})
	if got.Instructions != body || got.Digest != saved.Digest || !got.Customized || got.OriginalInstructions != original.Instructions {
		t.Fatal("service restart lost the saved prompt or original")
	}
	reset := skillResponse(t, s, "Skill.Reset", map[string]any{"id": original.ID, "expectedDigest": got.Digest})
	if reset.Instructions != original.Instructions || reset.Customized || reset.Digest != original.Digest {
		t.Fatal("reset did not restore original prompt")
	}
	s.Close()
	s = nil
	s, err = New(root)
	if err != nil {
		t.Fatal(err)
	}
	got = skillResponse(t, s, "Skill.Get", map[string]any{"id": original.ID})
	if got.Instructions != original.Instructions || got.Customized {
		t.Fatal("reset did not persist through restart")
	}
}

func TestWorkflowUsesSavedPromptAndChangedCheckpointDigest(t *testing.T) {
	const marker = "仅用于本机测试的自定义技能提示词"
	fixture := LessonDeck()
	plan := Plan{Title: "本机提示词测试", Audience: "测试", Theme: fixture.Theme, Pages: []PlanPage{{Title: "测试页", Points: []string{"准确测试文案"}, Design: "测试版式"}}}
	prompts := make(chan string, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct{ Content string } `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) == 0 {
			http.Error(w, "bad test request", http.StatusBadRequest)
			return
		}
		prompt := body.Messages[0].Content
		answer := asJSON(plan)
		if strings.Contains(prompt, "只输出此字符串") {
			answer = strings.Split(prompt, "：")[1]
		} else {
			prompts <- prompt
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": answer}}}})
	}))
	defer server.Close()
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	project, err := s.Store.Create("", fixture)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Providers.Save(providers.Config{ID: "llm", Name: "LOCAL TEST ONLY", BaseURL: server.URL + "/v1", Model: "test", Mode: "chat-completions", Timeout: 5}, "", false); err != nil {
		t.Fatal(err)
	}
	if result, err := s.Providers.Test(context.Background(), "llm", "text"); err != nil || result.Status != "passed" {
		t.Fatalf("mock provider test: %+v, %v", result, err)
	}
	start := func() harness.Task {
		t.Helper()
		input, err := s.prepareWorkflow(project.ID, "outline", WorkflowInput{Prompt: "同一个本机测试输入", PageCount: 1, BaseRevision: 1})
		if err != nil {
			t.Fatal(err)
		}
		task, err := s.Runs.Start(project.ID, "outline", input, harness.Limits{Requests: 1, Images: 0})
		if err != nil {
			t.Fatal(err)
		}
		task = awaitRun(t, s, task.ID)
		if task.Status != "succeeded" || len(task.Steps) != 1 {
			t.Fatalf("test task failed: %+v", task)
		}
		return task
	}
	original := skillResponse(t, s, "Skill.Get", map[string]any{"id": "requirement-analysis"})
	baseline := start()
	if strings.Contains(<-prompts, marker) {
		t.Fatal("baseline unexpectedly contained customization")
	}
	saved := skillResponse(t, s, "Skill.Save", map[string]any{"id": original.ID, "instructions": original.Instructions + "\n" + marker, "expectedDigest": original.Digest})
	customized := start()
	if !strings.Contains(<-prompts, marker) || customized.Steps[0].InputHash == baseline.Steps[0].InputHash {
		t.Fatal("saved instructions did not reach the provider or change the checkpoint binding")
	}
	var refs []skills.Skill
	encoded, _ := json.Marshal(customized.Steps[0].Skills)
	if err = json.Unmarshal(encoded, &refs); err != nil || len(refs) != 2 || refs[0].Digest != saved.Digest || refs[0].Instructions != "" {
		t.Fatalf("incorrect skill audit: %+v, %v", refs, err)
	}
	skillResponse(t, s, "Skill.Reset", map[string]any{"id": original.ID, "expectedDigest": saved.Digest})
	restored := start()
	if strings.Contains(<-prompts, marker) || restored.Steps[0].InputHash != baseline.Steps[0].InputHash {
		t.Fatal("reset did not restore the provider prompt and checkpoint digest")
	}
}
