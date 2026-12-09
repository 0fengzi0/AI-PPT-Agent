package application

import (
	"ai-ppt-agent/internal/storage"
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestWorkspaceSettingsBridgeAndRemovedFixtureMode(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	directory := filepath.Join(t.TempDir(), "演示项目")
	raw, _ := json.Marshal(storage.WorkspaceSettings{ProjectsDirectory: directory})
	saved := s.Invoke("Settings.Save", string(raw))
	if saved.Error != nil {
		t.Fatal(saved.Error)
	}
	got := s.Invoke("Settings.Get", "{}")
	if got.Error != nil || got.Result.(storage.WorkspaceSettings).ProjectsDirectory != directory {
		t.Fatalf("get settings: %+v", got)
	}
	created := s.Invoke("Project.Create", `{"title":"设置目录中的项目"}`)
	if created.Error != nil || filepath.Dir(created.Result.(storage.ProjectInfo).Directory) != directory {
		t.Fatalf("create in configured directory: %+v", created)
	}
	rejected := s.Invoke("Project.Create", `{"mode":"lesson-fixture"}`)
	if rejected.Error == nil || rejected.Error.Code != "INVALID_INPUT" {
		t.Fatalf("fixture mode should be removed: %+v", rejected)
	}
	items, err := s.Store.List()
	if err != nil || len(items) != 1 {
		t.Fatalf("fixture request must not create a project: %+v, %v", items, err)
	}
}
