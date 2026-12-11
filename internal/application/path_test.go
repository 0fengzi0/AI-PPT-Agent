package application

import (
	"ai-ppt-agent/internal/domain"
	"ai-ppt-agent/internal/storage"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestProjectLifecycleInUnicodeWorkingDirectory(t *testing.T) {
	const childEnv = "AI_PPT_UNICODE_PROJECT_TEST"
	if os.Getenv(childEnv) != "1" {
		executable, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		directory := filepath.Join(t.TempDir(), "中文 启动 #100%+")
		if err := os.MkdirAll(directory, 0700); err != nil {
			t.Fatal(err)
		}
		command := exec.Command(executable, "-test.run=^TestProjectLifecycleInUnicodeWorkingDirectory$", "-test.v")
		command.Dir = directory
		command.Env = append(os.Environ(), childEnv+"=1")
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("project lifecycle from Unicode launch directory: %v\n%s", err, output)
		}
		return
	}

	root := filepath.Join(t.TempDir(), "中文 数据 #100%+")
	directory := filepath.Join(t.TempDir(), "中文 项目 #100%+", "演示文稿")
	service, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if service != nil {
			service.Close()
		}
	})
	call := func(method string, input any) any {
		t.Helper()
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		response := service.Invoke(method, string(raw))
		if response.Error != nil {
			t.Fatalf("%s: %+v", method, response.Error)
		}
		return response.Result
	}
	project := call("Project.Create", map[string]any{"title": "中文路径回归", "directory": directory}).(storage.ProjectInfo)
	deck := call("Project.Snapshot", map[string]any{"projectId": project.ID}).(domain.Deck)
	text := "中文保存及重开验证"
	changed := call("Scene.Apply", map[string]any{
		"projectId": project.ID, "baseRevision": deck.Revision,
		"commands": []domain.Command{{Type: "SetText", SlideID: deck.Slides[0].ID, NodeID: deck.Slides[0].Nodes[0].ID, Text: &text}},
	}).(domain.Deck)
	if changed.Revision != 2 || changed.Slides[0].Nodes[0].Text != text {
		t.Fatalf("edit was not saved: %+v", changed)
	}
	service.Close()
	service = nil
	service, err = New(root)
	if err != nil {
		t.Fatal(err)
	}
	opened := call("Project.Open", map[string]any{"directory": directory}).(storage.ProjectInfo)
	loaded := call("Project.Snapshot", map[string]any{"projectId": opened.ID}).(domain.Deck)
	if opened.ID != project.ID || opened.Directory != directory || loaded.Revision != changed.Revision || loaded.Slides[0].Nodes[0].Text != text {
		t.Fatalf("reopen lost project identity or content: %+v %+v", opened, loaded)
	}
	undo := call("Scene.Restore", map[string]any{"projectId": opened.ID, "mode": "undo"}).(domain.Deck)
	if undo.Slides[0].Nodes[0].Text != deck.Slides[0].Nodes[0].Text {
		t.Fatal("undo history was not restored")
	}
	redo := call("Scene.Restore", map[string]any{"projectId": opened.ID, "mode": "redo"}).(domain.Deck)
	if redo.Slides[0].Nodes[0].Text != text {
		t.Fatal("redo history was not restored")
	}
	if _, err := os.Stat(filepath.Join(directory, "deck.json")); !os.IsNotExist(err) {
		t.Fatalf("project lifecycle must not require an external deck.json: %v", err)
	}
}
