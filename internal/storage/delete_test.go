package storage

import (
	"ai-ppt-agent/internal/domain"
	"bytes"
	"database/sql"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeleteProjectPreservesExportsOtherFilesAndOtherProjects(t *testing.T) {
	root := t.TempDir()
	s, e := New(root)
	if e != nil {
		t.Fatal(e)
	}
	p, e := s.Create(filepath.Join(t.TempDir(), "自选项目目录"), domain.Blank("待删除"))
	if e != nil {
		t.Fatal(e)
	}
	other, e := s.Create("", domain.Blank("保留项目"))
	if e != nil {
		t.Fatal(e)
	}
	var data bytes.Buffer
	if e = png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 8, 8))); e != nil {
		t.Fatal(e)
	}
	asset, e := s.ImportAsset(p.ID, data.Bytes(), "test.png")
	if e != nil {
		t.Fatal(e)
	}
	for _, rel := range []string{"exports/课件.pptx", "exports/课件.pptx.report.json", "exports/课件.html", "笔记.txt", "assets/sha256/用户文件.txt"} {
		if e = AtomicWrite(filepath.Join(p.Directory, filepath.FromSlash(rel)), []byte(rel)); e != nil {
			t.Fatal(e)
		}
	}
	// Exercise deletion after restart with no cached project handles.
	s.Close()
	s, e = New(root)
	if e != nil {
		t.Fatal(e)
	}
	result, e := s.Delete(p.ID, true, nil)
	if e != nil || !result.FilesDeleted || result.Warning != "" {
		t.Fatalf("delete: %+v %v", result, e)
	}
	for _, rel := range []string{"project.db", "project.db-wal", "project.db-shm", ".project.lock", asset.Path} {
		if _, e = os.Stat(filepath.Join(p.Directory, filepath.FromSlash(rel))); !os.IsNotExist(e) {
			t.Fatalf("source file still present: %s %v", rel, e)
		}
	}
	for _, rel := range []string{"exports/课件.pptx", "exports/课件.pptx.report.json", "exports/课件.html", "笔记.txt", "assets/sha256/用户文件.txt"} {
		b, e := os.ReadFile(filepath.Join(p.Directory, filepath.FromSlash(rel)))
		if e != nil || string(b) != rel {
			t.Fatalf("unrelated file changed: %s %v", rel, e)
		}
	}
	if _, e = s.Snapshot(other.ID, 0); e != nil {
		t.Fatal("other project changed", e)
	}
	s.Close()
	s, e = New(root)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	items, e := s.List()
	if e != nil || len(items) != 1 || items[0].ID != other.ID {
		t.Fatalf("catalog after restart: %+v %v", items, e)
	}
	if _, e = s.Project(p.ID); e == nil {
		t.Fatal("deleted project remains open")
	}
}

func TestRemoveProjectRecordCanReopenAndRemoveMissing(t *testing.T) {
	s, e := New(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	p, e := s.Create("", domain.Blank("仅移除"))
	if e != nil {
		t.Fatal(e)
	}
	called := false
	result, e := s.Delete(p.ID, false, func(*sql.Tx) error { called = true; return nil })
	if e != nil || result.FilesDeleted || called {
		t.Fatalf("remove record: %+v %v prune=%v", result, e, called)
	}
	if _, e = os.Stat(filepath.Join(p.Directory, "project.db")); e != nil {
		t.Fatal("record removal deleted source", e)
	}
	if _, e = s.Project(p.ID); e == nil {
		t.Fatal("removed project still cached")
	}
	if reopened, e := s.Open(p.Directory); e != nil || reopened.ID != p.ID || reopened.Revision != 1 {
		t.Fatalf("reopen removed project: %+v %v", reopened, e)
	}
	if _, e = s.Delete(p.ID, false, nil); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Catalog.Exec("INSERT INTO projects VALUES(?,?,?,?,?,?)", "missing", "缺失", filepath.Join(t.TempDir(), "missing"), 1, 1, ""); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Delete("missing", true, nil); e == nil {
		t.Fatal("missing project reported files deleted")
	}
	if _, e = s.Delete("missing", false, nil); e != nil {
		t.Fatal("could not remove missing project", e)
	}
}

func TestDeleteRollsBackCatalogAndRejectsChangedIdentity(t *testing.T) {
	s, e := New(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	p, e := s.Create("", domain.Blank("回滚"))
	if e != nil {
		t.Fatal(e)
	}
	_, e = s.Delete(p.ID, true, func(tx *sql.Tx) error {
		_, e := tx.Exec("UPDATE projects SET title='should rollback' WHERE id=?", p.ID)
		if e != nil {
			return e
		}
		return fmt.Errorf("injected cleanup error")
	})
	if e == nil || !strings.Contains(e.Error(), "injected cleanup error") {
		t.Fatal("expected cleanup failure", e)
	}
	items, e := s.List()
	if e != nil || len(items) != 1 || items[0].Title != p.Title {
		t.Fatalf("catalog did not roll back: %+v %v", items, e)
	}
	if _, e = s.Snapshot(p.ID, 0); e != nil {
		t.Fatal("project not usable after rollback", e)
	}
	project, _ := s.Project(p.ID)
	if _, e = project.DB.Exec("UPDATE meta SET id='replacement-project'"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Delete(p.ID, true, nil); e == nil || !strings.Contains(e.Error(), "PROJECT_ID_MISMATCH") {
		t.Fatal("changed directory identity was deleted", e)
	}
	if _, e = os.Stat(filepath.Join(p.Directory, "project.db")); e != nil {
		t.Fatal(e)
	}
}
