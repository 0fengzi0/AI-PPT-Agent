package domain

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCommandsAreAtomicAndRevisionBound(t *testing.T) {
	d := Blank("中文编辑")
	id, slide := d.Slides[0].Nodes[0].ID, d.Slides[0].ID
	text := "有效修改"
	bad := Box{-1, 0, 100, 100}
	_, err := Apply(d, 1, []Command{{Type: "SetText", SlideID: slide, NodeID: id, Text: &text}, {Type: "MoveNode", SlideID: slide, NodeID: id, Box: &bad}}, nil)
	if err == nil {
		t.Fatal("invalid batch accepted")
	}
	if d.Slides[0].Nodes[0].Text != "新页面" || d.Revision != 1 {
		t.Fatal("input mutated")
	}
	_, err = Apply(d, 0, []Command{{Type: "SetText", SlideID: slide, NodeID: id, Text: &text}}, nil)
	if err == nil || !strings.Contains(err.Error(), "REVISION_CONFLICT") {
		t.Fatal(err)
	}
}
func TestScopeCannotEscapeAndFalseStyleCanBeApplied(t *testing.T) {
	d := Blank("style")
	n := d.Slides[0].Nodes[0]
	c := Command{Type: "SetNodeStyle", SlideID: d.Slides[0].ID, NodeID: n.ID, Style: map[string]json.RawMessage{"bold": json.RawMessage("false"), "paddingPx": json.RawMessage("[0,0,0,0]")}}
	next, e := Apply(d, 1, []Command{c}, &Scope{SlideIDs: []string{d.Slides[0].ID}, NodeIDs: []string{n.ID}})
	if e != nil {
		t.Fatal(e)
	}
	if next.Slides[0].Nodes[0].Style.Bold {
		t.Fatal("false style omitted")
	}
	c.Type = "SetSlideBackground"
	c.Background = new(string)
	*c.Background = "#FFFFFF"
	c.NodeID = ""
	if _, e = Apply(d, 1, []Command{c}, &Scope{SlideIDs: []string{d.Slides[0].ID}, NodeIDs: []string{n.ID}}); e == nil {
		t.Fatal("node-scoped operation escaped")
	}
}
