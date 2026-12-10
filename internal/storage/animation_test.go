package storage

import (
	"ai-ppt-agent/internal/domain"
	"testing"
)

func TestAnimationSaveRestartUndoRedo(t *testing.T) {
	root := t.TempDir()
	s, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	d := domain.Blank("动画保存")
	d.SchemaVersion = "0.1.0"
	p, err := s.Create("", d)
	if err != nil {
		t.Fatal(err)
	}
	a := []domain.Animation{{ID: "test", NodeID: d.Slides[0].Nodes[0].ID, Effect: "fade-in", Trigger: "on-click", DurationMs: 500}}
	_, err = s.Apply(p.ID, d.Revision, []domain.Command{{Type: "SetSlideAnimations", SlideID: d.Slides[0].ID, Animations: &a}, {Type: "SetSlideTransition", SlideID: d.Slides[0].ID, Transition: &domain.Transition{Effect: "fade", DurationMs: 400}}}, nil, "manual", "动画")
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = New(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.Snapshot(p.ID, 0)
	if err != nil || got.SchemaVersion != domain.SceneVersion || len(got.Slides[0].Animations) != 1 || got.Slides[0].Transition == nil {
		t.Fatal("animation lost on restart", err)
	}
	undo, err := s.Restore(p.ID, 0, "undo")
	if err != nil || len(undo.Slides[0].Animations) != 0 || undo.Slides[0].Transition != nil {
		t.Fatal("batch not undone", err)
	}
	redo, err := s.Restore(p.ID, 0, "redo")
	if err != nil || len(redo.Slides[0].Animations) != 1 || redo.Slides[0].Transition == nil {
		t.Fatal("animation not redone", err)
	}
}
