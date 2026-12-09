package storage

import (
	"ai-ppt-agent/internal/domain"
	"os"
	"path/filepath"
	"testing"
)

func TestProjectDirectoryPersistsWithoutMovingExistingProjects(t *testing.T) {
	root := t.TempDir()
	s, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	settings, err := s.WorkspaceSettings()
	if err != nil || settings.ProjectsDirectory != filepath.Join(root, "projects") {
		t.Fatalf("default directory: %+v, %v", settings, err)
	}
	old, err := s.Create("", domain.Blank("原位置"))
	if err != nil {
		t.Fatal(err)
	}
	directory := filepath.Join(t.TempDir(), "中文项目 空格", "演示文稿")
	settings, err = s.SaveWorkspaceSettings("  " + directory + "  ")
	if err != nil || settings.ProjectsDirectory != directory {
		t.Fatalf("save directory: %+v, %v", settings, err)
	}
	entries, err := os.ReadDir(directory)
	if err != nil || len(entries) != 0 {
		t.Fatalf("write probe must be removed: %v, %v", entries, err)
	}
	s.Close()
	s, err = New(root)
	if err != nil {
		t.Fatal(err)
	}
	settings, err = s.WorkspaceSettings()
	if err != nil || settings.ProjectsDirectory != directory {
		t.Fatalf("restart settings: %+v, %v", settings, err)
	}
	first, err := s.Create("", domain.Blank("新位置一"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Create("", domain.Blank("新位置二"))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(first.Directory) != directory || filepath.Dir(second.Directory) != directory || first.Directory == second.Directory {
		t.Fatalf("independent subdirectories: %+v, %+v", first, second)
	}
	for _, info := range []ProjectInfo{old, first, second} {
		if _, err = os.Stat(filepath.Join(info.Directory, "project.db")); err != nil {
			t.Fatal(err)
		}
		if _, err = s.Snapshot(info.ID, 0); err != nil {
			t.Fatalf("project remains openable: %v", err)
		}
	}
	explicitDirectory := filepath.Join(t.TempDir(), "单次指定")
	explicit, err := s.Create(explicitDirectory, domain.Blank("单次项目"))
	if err != nil || explicit.Directory != explicitDirectory {
		t.Fatalf("explicit directory: %+v, %v", explicit, err)
	}
	settings, err = s.WorkspaceSettings()
	if err != nil || settings.ProjectsDirectory != directory {
		t.Fatalf("explicit directory must not change default: %+v, %v", settings, err)
	}
}

func TestInvalidProjectDirectoryKeepsSavedSetting(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	directory := t.TempDir()
	if _, err = s.SaveWorkspaceSettings(directory); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "existing.txt")
	if err = os.WriteFile(file, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"", "  ", "relative-path", file, filepath.Join(file, "nested"), directory + string(rune(0))} {
		if _, err = s.SaveWorkspaceSettings(invalid); err == nil {
			t.Fatalf("accepted invalid directory: %q", invalid)
		}
		settings, err := s.WorkspaceSettings()
		if err != nil || settings.ProjectsDirectory != directory {
			t.Fatalf("invalid save changed setting: %+v, %v", settings, err)
		}
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "keep" {
		t.Fatalf("existing file changed: %s, %v", b, err)
	}
}
