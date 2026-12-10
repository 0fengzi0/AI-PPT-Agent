package storage

import (
	"ai-ppt-agent/internal/domain"
	"testing"
)

func TestGroupsPersistAcrossRestartUndoAndRedo(t *testing.T) {
	root := t.TempDir()
	store, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	d := domain.Blank("组合持久化")
	d.Slides[0].Nodes = append(d.Slides[0].Nodes, domain.TextNode("组内正文", "body", domain.Box{120, 400, 900, 160}, 24, "#172033"))
	p, err := store.Create("", d)
	if err != nil {
		store.Close()
		t.Fatal(err)
	}
	id, slideID := "persisted-group", d.Slides[0].ID
	nodeIDs := []string{d.Slides[0].Nodes[0].ID, d.Slides[0].Nodes[1].ID}
	_, err = store.Apply(p.ID, d.Revision, []domain.Command{{Type: "GroupNodes", SlideID: slideID, GroupID: id, NodeIDs: nodeIDs}}, nil, "manual", "成组")
	store.Close()
	if err != nil {
		t.Fatal(err)
	}
	store, err = New(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	saved, err := store.Snapshot(p.ID, 0)
	if err != nil || len(saved.Slides[0].Groups) != 1 || saved.Slides[0].Groups[0].ID != id {
		t.Fatal("group lost after backend restart", err)
	}
	undo, err := store.Restore(p.ID, 0, "undo")
	if err != nil || len(undo.Slides[0].Groups) != 0 {
		t.Fatal("group undo failed after restart", err)
	}
	redo, err := store.Restore(p.ID, 0, "redo")
	if err != nil || len(redo.Slides[0].Groups) != 1 {
		t.Fatal("group redo failed after restart", err)
	}
	_, err = store.Apply(p.ID, redo.Revision, []domain.Command{{Type: "GroupNodes", SlideID: slideID, GroupID: "invalid", NodeIDs: []string{nodeIDs[0], "missing"}}}, nil, "manual", "无效成组")
	if err == nil {
		t.Fatal("invalid group was saved")
	}
	current, err := store.Snapshot(p.ID, 0)
	if err != nil || current.Revision != redo.Revision || len(current.Slides[0].Groups) != 1 {
		t.Fatal("failed grouping changed saved revision", err)
	}
}
