package storage

import (
	"ai-ppt-agent/internal/domain"
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestRestartUndoRedoAndOptimisticConcurrency(t *testing.T) {
	root := t.TempDir()
	s, e := New(root)
	if e != nil {
		t.Fatal(e)
	}
	d := domain.Blank("持久化")
	p, e := s.Create("", d)
	if e != nil {
		t.Fatal(e)
	}
	text := "修改后"
	cmd := []domain.Command{{Type: "SetText", SlideID: d.Slides[0].ID, NodeID: d.Slides[0].Nodes[0].ID, Text: &text}}
	if _, e = s.Apply(p.ID, 1, cmd, nil, "manual", "改字"); e != nil {
		t.Fatal(e)
	}
	s.Close()
	s, e = New(root)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	undo, e := s.Restore(p.ID, 0, "undo")
	if e != nil || undo.Slides[0].Nodes[0].Text != "新页面" {
		t.Fatalf("undo after restart: %v %+v", e, undo)
	}
	redo, e := s.Restore(p.ID, 0, "redo")
	if e != nil || redo.Slides[0].Nodes[0].Text != text {
		t.Fatalf("redo: %v", e)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.Apply(p.ID, redo.Revision, cmd, nil, "manual", "并发")
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	ok, conflicts := 0, 0
	for err := range results {
		if err == nil {
			ok++
		} else if strings.Contains(err.Error(), "REVISION_CONFLICT") {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if ok != 1 || conflicts != 1 {
		t.Fatalf("ok=%d conflicts=%d", ok, conflicts)
	}
}
func TestProjectLockAndAssetTampering(t *testing.T) {
	s, _ := New(t.TempDir())
	defer s.Close()
	p, e := s.Create("", domain.Blank("assets"))
	if e != nil {
		t.Fatal(e)
	}
	other, _ := New(t.TempDir())
	defer other.Close()
	if _, e = other.Open(p.Directory); e == nil || !strings.Contains(e.Error(), "PROJECT_LOCKED") {
		t.Fatal("project lock missing", e)
	}
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 10, 10)))
	a, e := s.ImportAsset(p.ID, b.Bytes(), "test.png")
	if e != nil {
		t.Fatal(e)
	}
	d, _ := s.Snapshot(p.ID, 0)
	d.Assets = append(d.Assets, a)
	if _, e = s.Replace(p.ID, d.Revision, d, "manual", "asset"); e != nil {
		t.Fatal(e)
	}
	if _, _, e = s.ReadAsset(p.ID, a.ID); e != nil {
		t.Fatal(e)
	}
	os.WriteFile(filepath.Join(p.Directory, filepath.FromSlash(a.Path)), []byte("changed"), 0600)
	if _, _, e = s.ReadAsset(p.ID, a.ID); e == nil {
		t.Fatal("corrupt asset accepted")
	}
}
