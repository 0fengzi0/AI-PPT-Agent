package templates

import (
	"ai-ppt-agent/internal/domain"
	"strings"
	"testing"
)

func fixture() Template {
	d := domain.Blank("source")
	style := domain.Style{FontFamily: "Microsoft YaHei", FontSizePt: 24, Color: "#172033", Align: "left", VerticalAlign: "top", PaddingPx: []float64{0, 0, 0, 0}, LineHeight: 1.2}
	return Template{ID: "template-demo", Version: 1, Name: "课件母版", Canvas: d.Canvas, Theme: d.Theme, Layouts: []Layout{{ID: "title-body", Name: "标题与正文", Background: "#FFFFFF", Decorations: []domain.Node{{ID: "deco-1", Type: "shape", Role: "decoration", Box: domain.Box{X: 50, Y: 50, W: 80, H: 80}, Z: 0, Shape: "rect", Fill: "#3366CC", StrokeColor: "#3366CC"}}, Slots: []Slot{{ID: "title", Kind: "title", Box: domain.Box{X: 100, Y: 80, W: 1700, H: 140}, Style: style, MaxChars: 40}, {ID: "body", Kind: "body", Box: domain.Box{X: 100, Y: 260, W: 1700, H: 700}, Style: style, MaxChars: 1000}}}}, Source: Source{Kind: "pptx", Filename: "old-customer.pptx", SHA256: strings.Repeat("a", 64)}}
}
func TestInstantiateUsesNewContentAndKeepsNativeNodes(t *testing.T) {
	template := fixture()
	deck, e := template.Instantiate("新课程", []Content{{Title: "新标题", Body: []string{"新的正文"}}})
	if e != nil {
		t.Fatal(e)
	}
	if e = deck.Validate(); e != nil {
		t.Fatal(e)
	}
	if deck.Slides[0].Nodes[0].Type != "shape" {
		t.Fatal("native decoration missing")
	}
	joined := ""
	for _, n := range deck.Slides[0].Nodes {
		joined += n.Text
	}
	if strings.Contains(joined, "old-customer") || !strings.Contains(joined, "新标题") || !strings.Contains(joined, "新的正文") {
		t.Fatal("source business content leaked or new content missing")
	}
}
func TestTemplateRejectsOverflowAndTextDecoration(t *testing.T) {
	template := fixture()
	if _, e := template.Instantiate("x", []Content{{Title: strings.Repeat("超", 41)}}); e == nil || !strings.Contains(e.Error(), "TEMPLATE_OVERFLOW") {
		t.Fatalf("expected visible overflow, got %v", e)
	}
	template.Layouts[0].Decorations = append(template.Layouts[0].Decorations, domain.Node{Type: "text"})
	if e := template.Validate(); e == nil {
		t.Fatal("template must not preserve source wording as decoration")
	}
}
