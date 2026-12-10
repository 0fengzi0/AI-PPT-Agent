package domain

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestGroupedExamplePassesFullSchemaAndSemantics(t *testing.T) {
	raw, err := os.ReadFile("../../examples/decks/grouped.deck.json")
	if err != nil {
		t.Fatal(err)
	}
	var deck Deck
	if err = json.Unmarshal(raw, &deck); err != nil {
		t.Fatal(err)
	}
	if err = deck.Validate(); err != nil {
		t.Fatal(err)
	}
}

func groupFixture() Deck {
	d := Blank("组合测试")
	d.Slides[0].Nodes = []Node{
		TextNode("第一项", "body", Box{100, 100, 300, 100}, 24, "#172033"),
		TextNode("间隔对象", "body", Box{500, 100, 300, 100}, 24, "#172033"),
		TextNode("第二项", "body", Box{100, 300, 300, 100}, 24, "#172033"),
	}
	for i := range d.Slides[0].Nodes {
		d.Slides[0].Nodes[i].Z = i
	}
	return d
}

func TestGroupCommandsPreserveGeometryAndAreRevisionBound(t *testing.T) {
	d := groupFixture()
	s := d.Slides[0]
	ids := []string{s.Nodes[0].ID, s.Nodes[2].ID}
	c := Command{Type: "GroupNodes", SlideID: s.ID, GroupID: "group-example", NodeIDs: ids}
	next, err := Apply(d, d.Revision, []Command{c}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Slides[0].Groups) != 1 || next.Revision != d.Revision+1 || len(d.Slides[0].Groups) != 0 {
		t.Fatal("group did not commit atomically or mutated input")
	}
	for _, n := range next.Slides[0].Nodes {
		for _, original := range s.Nodes {
			if n.ID == original.ID && (n.Box != original.Box || n.Text != original.Text) {
				t.Fatal("group changed native content")
			}
		}
	}
	if next.Slides[0].Nodes[0].ID != s.Nodes[1].ID || next.Slides[0].Nodes[1].ID != ids[0] {
		t.Fatal("group members must become contiguous at their frontmost layer")
	}
	if _, err = Apply(next, d.Revision, []Command{c}, nil); err == nil || !strings.Contains(err.Error(), "REVISION_CONFLICT") {
		t.Fatal("accepted stale grouping", err)
	}
	ungrouped, err := Apply(next, next.Revision, []Command{{Type: "UngroupNodes", SlideID: s.ID, GroupID: c.GroupID}}, nil)
	if err != nil || len(ungrouped.Slides[0].Groups) != 0 {
		t.Fatal("ungroup failed", err)
	}
}

func TestGroupsRejectInvalidMembershipAndScopedEscape(t *testing.T) {
	d := groupFixture()
	s := d.Slides[0]
	for name, ids := range map[string][]string{
		"single": {s.Nodes[0].ID}, "duplicate": {s.Nodes[0].ID, s.Nodes[0].ID}, "missing": {s.Nodes[0].ID, "missing-node"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Apply(d, d.Revision, []Command{{Type: "GroupNodes", SlideID: s.ID, GroupID: "group-test", NodeIDs: ids}}, nil); err == nil {
				t.Fatal("invalid membership accepted")
			}
		})
	}
	c := Command{Type: "GroupNodes", SlideID: s.ID, GroupID: "group-test", NodeIDs: []string{s.Nodes[0].ID, s.Nodes[1].ID}}
	if _, err := Apply(d, d.Revision, []Command{c}, &Scope{SlideIDs: []string{s.ID}, NodeIDs: []string{s.Nodes[0].ID}}); err == nil {
		t.Fatal("group command escaped node scope")
	}
	grouped, err := Apply(d, d.Revision, []Command{c}, nil)
	if err != nil {
		t.Fatal(err)
	}
	partial := Command{Type: "GroupNodes", SlideID: s.ID, GroupID: "partial", NodeIDs: []string{s.Nodes[0].ID, s.Nodes[2].ID}}
	if _, err := Apply(grouped, grouped.Revision, []Command{partial}, nil); err == nil {
		t.Fatal("partial existing group accepted")
	}
	partial.NodeIDs = []string{s.Nodes[0].ID, s.Nodes[1].ID, s.Nodes[2].ID}
	merged, err := Apply(grouped, grouped.Revision, []Command{partial}, nil)
	if err != nil || len(merged.Slides[0].Groups) != 1 || len(merged.Slides[0].Groups[0].NodeIDs) != 3 {
		t.Fatal("regroup failed", err)
	}
	deleted, err := Apply(grouped, grouped.Revision, []Command{{Type: "RemoveNode", SlideID: s.ID, NodeID: s.Nodes[0].ID}}, nil)
	if err != nil || len(deleted.Slides[0].Groups) != 0 {
		t.Fatal("singleton group not dissolved after delete", err)
	}
}

func TestGroupSchemaVersionsAndSemanticReferences(t *testing.T) {
	d := groupFixture()
	s := &d.Slides[0]
	s.Groups = []NodeGroup{{ID: "group-test", NodeIDs: []string{s.Nodes[0].ID, s.Nodes[1].ID}}}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"0.1.0", "0.2.0"} {
		d.SchemaVersion = version
		if err := d.Validate(); err == nil {
			t.Fatal("old contract accepted groups", version)
		}
		legacy := groupFixture()
		legacy.SchemaVersion = version
		if err := legacy.Validate(); err != nil {
			t.Fatal("legacy deck no longer readable", err)
		}
	}
	d.SchemaVersion = SceneVersion
	s.Groups[0].NodeIDs[1] = s.Nodes[2].ID
	if err := d.Validate(); err == nil {
		t.Fatal("interleaved group accepted")
	}
	s.Groups[0].NodeIDs[1] = "missing"
	if err := d.Validate(); err == nil {
		t.Fatal("dangling group reference accepted")
	}
}
