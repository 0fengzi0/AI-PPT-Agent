//go:build windows

package storage

import (
	"ai-ppt-agent/internal/domain"
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestDeleteLockedAssetRestoresStagedDatabase(t *testing.T) {
	s, e := New(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	p, e := s.Create("", domain.Blank("占用时保留项目"))
	if e != nil {
		t.Fatal(e)
	}
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	asset, e := s.ImportAsset(p.ID, b.Bytes(), "locked.png")
	if e != nil {
		t.Fatal(e)
	}
	release, e := lockProject(filepath.Join(p.Directory, filepath.FromSlash(asset.Path)))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Delete(p.ID, true, nil); e == nil {
		release()
		t.Fatal("locked file should reject deletion")
	}
	release()
	if _, e = s.Snapshot(p.ID, 0); e != nil {
		t.Fatal("staged database was not restored", e)
	}
	items, e := s.List()
	if e != nil || len(items) != 1 || !items[0].Available {
		t.Fatalf("catalog damaged: %+v %v", items, e)
	}
	if data, e := os.ReadFile(filepath.Join(p.Directory, filepath.FromSlash(asset.Path))); e != nil || !bytes.Equal(data, b.Bytes()) {
		t.Fatal("locked asset changed", e)
	}
	if result, e := s.Delete(p.ID, true, nil); e != nil || !result.FilesDeleted {
		t.Fatalf("retry after unlocking: %+v %v", result, e)
	}
}
