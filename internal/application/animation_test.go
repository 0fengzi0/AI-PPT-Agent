package application

import (
	"ai-ppt-agent/internal/domain"
	"ai-ppt-agent/internal/harness"
	"ai-ppt-agent/internal/providers"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAnimationOnlyAIUsesCandidateAndRejectsContentEdits(t *testing.T) {
	d := domain.Blank("AI动画")
	var forbidden atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			http.Error(w, "bad", 400)
			return
		}
		prompt := body.Messages[0].Content
		answer := ""
		if strings.Contains(prompt, "只输出此字符串") {
			answer = strings.Split(prompt, "：")[1]
		} else {
			if !strings.Contains(prompt, "本次仅设计动画") {
				t.Error("missing animation-only instructions")
			}
			if !strings.Contains(prompt, "id: animation-design") || !strings.Contains(prompt, "不得承诺浏览器中任意 CSS") {
				t.Error("animation task did not load the dedicated animation skill")
			}
			a := []domain.Animation{{ID: "ai-effect", NodeID: d.Slides[0].Nodes[0].ID, Effect: "fade-in", Trigger: "on-click", DurationMs: 500}}
			commands := []domain.Command{{Type: "SetNodeAnimations", SlideID: d.Slides[0].ID, NodeID: d.Slides[0].Nodes[0].ID, Animations: &a}}
			if forbidden.Load() {
				text := "不允许的改字"
				commands = []domain.Command{{Type: "SetText", SlideID: d.Slides[0].ID, NodeID: d.Slides[0].Nodes[0].ID, Text: &text}}
			}
			answer = asJSON(map[string]any{"commands": commands, "explanation": "本地模拟动画候选"})
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": answer}}}})
	}))
	defer server.Close()
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p, err := s.Store.Create("", d)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Providers.Save(providers.Config{ID: "llm", Name: "LOCAL MOCK", BaseURL: server.URL + "/v1", Model: "mock", Mode: "chat-completions", Timeout: 5}, "", false); err != nil {
		t.Fatal(err)
	}
	if result, err := s.Providers.Test(context.Background(), "llm", "text"); err != nil || result.Status != "passed" {
		t.Fatal(result, err)
	}
	start := func(prompt string) harness.Task {
		t.Helper()
		in, err := s.prepareWorkflow(p.ID, "edit", WorkflowInput{Prompt: prompt, BaseRevision: 1, AnimationOnly: true, Scope: &domain.Scope{SlideIDs: []string{d.Slides[0].ID}, NodeIDs: []string{d.Slides[0].Nodes[0].ID}}})
		if err != nil {
			t.Fatal(err)
		}
		task, err := s.Runs.Start(p.ID, "edit", in, harness.Limits{Requests: 3})
		if err != nil {
			t.Fatal(err)
		}
		return awaitRun(t, s, task.ID)
	}
	task := start("淡入标题")
	if task.Status != "succeeded" || task.Requests != 1 {
		t.Fatal(task.Error)
	}
	before, _ := s.Store.Snapshot(p.ID, 0)
	if len(before.Slides[0].Animations) != 0 {
		t.Fatal("candidate applied without confirmation")
	}
	forbidden.Store(true)
	denied := start("动画任务禁止改字")
	if denied.Status != "failed" || !strings.Contains(denied.Error, "COMMAND_DENIED") {
		t.Fatal("animation-only escaped", denied)
	}
	if reply := s.Invoke("Run.Apply", asJSON(map[string]string{"id": task.ID})); reply.Error != nil {
		t.Fatal(reply.Error)
	}
	after, _ := s.Store.Snapshot(p.ID, 0)
	if len(after.Slides[0].Animations) != 1 || after.Slides[0].Nodes[0].Text != d.Slides[0].Nodes[0].Text {
		t.Fatal("apply changed content or lost animation")
	}
	undo, err := s.Store.Restore(p.ID, 0, "undo")
	if err != nil || len(undo.Slides[0].Animations) != 0 {
		t.Fatal("AI animation cannot undo", err)
	}
}
