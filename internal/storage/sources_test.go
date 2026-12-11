package storage

import (
	"ai-ppt-agent/internal/domain"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSourceIntegrityAndOwnedDeletion(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p, err := s.Create("", domain.Blank("源文件"))
	if err != nil {
		t.Fatal(err)
	}
	source, err := s.ImportSource(p.ID, []byte("immutable source"), "原稿.pptx")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.ReadSource(p.ID, source.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ImportSource(p.ID, []byte("immutable source"), "原稿.pptx"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(p.Directory, filepath.FromSlash(source.Path))
	if err = os.WriteFile(path, []byte("tampered content"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.ReadSource(p.ID, source.ID); err == nil {
		t.Fatal("tampered source accepted")
	}
	if _, err = s.ImportSource(p.ID, []byte("immutable source"), "原稿.pptx"); err == nil {
		t.Fatal("modified source overwritten")
	}
	unrelated := filepath.Join(p.Directory, "sources", "用户保留.pptx")
	if err = os.WriteFile(unrelated, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Delete(p.ID, true, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("owned source not deleted", err)
	}
	if data, err := os.ReadFile(unrelated); err != nil || string(data) != "keep" {
		t.Fatal("unrelated source removed", err)
	}
}

func TestImportReportCommitRollsBackWithRevision(t *testing.T) {
	s, _ := New(t.TempDir())
	defer s.Close()
	p, err := s.Create("", domain.Blank("原项目"))
	if err != nil {
		t.Fatal(err)
	}
	d, _ := s.Snapshot(p.ID, 0)
	d.Title = "新内容"
	if _, err = s.ReplaceWithRecords(p.ID, 1, d, "import", "test", RevisionRecord{Kind: "pptx-import", ID: "bad", Value: make(chan int)}); err == nil {
		t.Fatal("record serialization error ignored")
	}
	current, _ := s.Snapshot(p.ID, 0)
	if current.Revision != 1 || current.Title != p.Title {
		t.Fatal("failed report committed scene")
	}
	records, _ := s.Records(p.ID, "pptx-import")
	if len(records) != 0 {
		t.Fatal(records)
	}
	if _, err = s.ReplaceWithRecords(p.ID, 2, d, "import", "test", RevisionRecord{Kind: "pptx-import", ID: "conflict", Value: true}); err == nil || !strings.Contains(err.Error(), "REVISION_CONFLICT") {
		t.Fatal(err)
	}
}
