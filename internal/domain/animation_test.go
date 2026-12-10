package domain

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"ai-ppt-agent/schemas"
)

func animationFixture() Deck {
	d := Blank("动画中文验收")
	d.Slides[0].Animations = []Animation{{ID: "entrance", NodeID: d.Slides[0].Nodes[0].ID, Effect: "fade-in", Trigger: "on-click", DurationMs: 500, DelayMs: 0}}
	return d
}

func TestAnimationSchemaAndSemantics(t *testing.T) {
	valid := animationFixture()
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*Deck){
		"missing-target":          func(d *Deck) { d.Slides[0].Animations[0].NodeID = "missing" },
		"effect":                  func(d *Deck) { d.Slides[0].Animations[0].Effect = "eval" },
		"trigger":                 func(d *Deck) { d.Slides[0].Animations[0].Trigger = "arbitrary" },
		"duration-zero":           func(d *Deck) { d.Slides[0].Animations[0].DurationMs = 0 },
		"delay-limit":             func(d *Deck) { d.Slides[0].Animations[0].DelayMs = 30001 },
		"wipe-direction-required": func(d *Deck) { d.Slides[0].Animations[0].Effect = "wipe-in" },
		"unexpected-direction":    func(d *Deck) { d.Slides[0].Animations[0].Direction = "left" },
		"duplicate":               func(d *Deck) { d.Slides[0].Animations = append(d.Slides[0].Animations, d.Slides[0].Animations[0]) },
		"phase-order": func(d *Deck) {
			a := d.Slides[0].Animations[0]
			a.ID = "exit"
			a.Effect = "fade-out"
			d.Slides[0].Animations = append([]Animation{a}, d.Slides[0].Animations...)
		},
		"overlap": func(d *Deck) {
			a := d.Slides[0].Animations[0]
			a.ID = "spin"
			a.Effect = "spin"
			a.Trigger = "with-previous"
			d.Slides[0].Animations = append(d.Slides[0].Animations, a)
		},
		"old-contract":     func(d *Deck) { d.SchemaVersion = "0.1.0" },
		"transition-limit": func(d *Deck) { d.Slides[0].Transition = &Transition{Effect: "fade", DurationMs: 3001} },
	} {
		t.Run(name, func(t *testing.T) {
			d := Clone(valid)
			mutate(&d)
			if d.Validate() == nil {
				t.Fatal("invalid animation accepted")
			}
		})
	}
	raw, _ := json.Marshal(valid)
	for _, replace := range []string{`"durationMs":500.5`, `"durationMs":"500"`} {
		if schemas.Validate([]byte(strings.Replace(string(raw), `"durationMs":500`, replace, 1)), "") == nil {
			t.Fatal("non-integer animation duration accepted")
		}
	}
}

func TestAnimationCommandsPreserveScopeAndCleanup(t *testing.T) {
	d := animationFixture()
	slide := d.Slides[0].ID
	node := d.Slides[0].Nodes[0].ID
	other := TextNode("未选中内容", "body", Box{120, 400, 1000, 100}, 24, "#172033")
	d.Slides[0].Nodes = append(d.Slides[0].Nodes, other)
	d.Slides[0].Animations = append(d.Slides[0].Animations, Animation{ID: "other-effect", NodeID: other.ID, Effect: "fade-in", Trigger: "on-click", DurationMs: 500})
	a := []Animation{{ID: "new", NodeID: node, Effect: "wipe-in", Direction: "down", Trigger: "on-click", DurationMs: 800}}
	scope := &Scope{SlideIDs: []string{slide}, NodeIDs: []string{node}}
	commands := []Command{{Type: "SetNodeAnimations", SlideID: slide, NodeID: node, Animations: &a}}
	next, err := Apply(d, d.Revision, commands, scope)
	if err != nil {
		t.Fatal(err)
	}
	if next.Slides[0].Animations[1] != d.Slides[0].Animations[1] {
		t.Fatal("unselected effect changed")
	}
	for _, typ := range []string{"SetSlideAnimations", "SetSlideTransition"} {
		commands[0].Type = typ
		if _, err = Apply(d, d.Revision, commands, scope); err == nil {
			t.Fatal("page command escaped node scope")
		}
	}
	commands[0].Type = "SetNodeAnimations"
	a[0].NodeID = other.ID
	if _, err = Apply(d, d.Revision, commands, scope); err == nil {
		t.Fatal("cross-node animation accepted")
	}
	removed, err := Apply(next, next.Revision, []Command{{Type: "RemoveNode", SlideID: slide, NodeID: node}}, nil)
	if err != nil || len(removed.Slides[0].Animations) != 1 || removed.Slides[0].Animations[0].NodeID != other.ID {
		t.Fatal("animation cleanup failed", err)
	}
	if _, err = Apply(next, d.Revision, commands, nil); err == nil || !strings.Contains(err.Error(), "REVISION_CONFLICT") {
		t.Fatal("stale edit accepted", err)
	}
}

func TestLegacySceneUpgradesOnEdit(t *testing.T) {
	d := Blank("旧项目")
	d.SchemaVersion = "0.1.0"
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	a := []Animation{{ID: "new", NodeID: d.Slides[0].Nodes[0].ID, Effect: "fade-in", Trigger: "on-click", DurationMs: 500}}
	next, err := Apply(d, d.Revision, []Command{{Type: "SetSlideAnimations", SlideID: d.Slides[0].ID, Animations: &a}}, nil)
	if err != nil || next.SchemaVersion != SceneVersion || d.SchemaVersion != "0.1.0" {
		t.Fatal("upgrade mutated old scene", err)
	}
}

func TestAnimationExchangeExample(t *testing.T) {
	raw, err := os.ReadFile("../../examples/decks/animated.deck.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = schemas.Validate(raw, ""); err != nil {
		t.Fatal(err)
	}
	var d Deck
	if err = json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	if err = d.Validate(); err != nil {
		t.Fatal(err)
	}
}
