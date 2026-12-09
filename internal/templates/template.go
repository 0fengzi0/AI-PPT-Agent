package templates

import (
	"ai-ppt-agent/internal/domain"
	"encoding/json"
	"fmt"
	"strings"
)

// Source business text and data never become immutable template decoration.
type Source struct {
	Kind     string   `json:"kind"`
	Filename string   `json:"filename"`
	SHA256   string   `json:"sha256"`
	Pages    []int    `json:"pages"`
	Warnings []string `json:"warnings"`
}
type Slot struct {
	ID       string       `json:"id"`
	Kind     string       `json:"kind"`
	Box      domain.Box   `json:"box"`
	Style    domain.Style `json:"style"`
	MaxChars int          `json:"maxChars"`
}
type Layout struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Background  string        `json:"background"`
	Decorations []domain.Node `json:"decorations"`
	Slots       []Slot        `json:"slots"`
}
type Template struct {
	ID      string        `json:"id"`
	Version int           `json:"version"`
	Name    string        `json:"name"`
	Canvas  domain.Canvas `json:"canvas"`
	Theme   domain.Theme  `json:"theme"`
	Layouts []Layout      `json:"layouts"`
	Source  Source        `json:"source"`
}
type Content struct {
	Title    string   `json:"title"`
	Body     []string `json:"body"`
	LayoutID string   `json:"layoutId,omitempty"`
}

func (t Template) Validate() error {
	if strings.TrimSpace(t.Name) == "" || len(t.Name) > 200 || len(t.Layouts) < 1 || len(t.Layouts) > 30 {
		return fmt.Errorf("TEMPLATE_INVALID: 名称或版式数量无效")
	}
	ids := map[string]bool{}
	for _, l := range t.Layouts {
		if l.ID == "" || ids[l.ID] || len(l.Slots) < 1 || len(l.Slots) > 50 || len(l.Decorations) > 100 {
			return fmt.Errorf("TEMPLATE_INVALID: 版式无效")
		}
		ids[l.ID] = true
		slots := map[string]bool{}
		titles := 0
		for _, slot := range l.Slots {
			if slots[slot.ID] || slot.ID == "" || (slot.Kind != "title" && slot.Kind != "body") || slot.MaxChars < 1 || slot.MaxChars > 20000 {
				return fmt.Errorf("TEMPLATE_INVALID: 槽位无效")
			}
			slots[slot.ID] = true
			if slot.Kind == "title" {
				titles++
			}
		}
		if titles != 1 {
			return fmt.Errorf("TEMPLATE_INVALID: 每个版式需恰有一个标题槽")
		}
		for _, n := range l.Decorations {
			if n.Type != "shape" {
				return fmt.Errorf("TEMPLATE_INVALID: 固定装饰只允许无文字基本形状")
			}
		}
		d, e := t.instantiate("模板预览", []Content{{Title: "新标题", Body: []string{}, LayoutID: l.ID}})
		if e != nil {
			return e
		}
		if e = d.Validate(); e != nil {
			return e
		}
	}
	return nil
}
func (t Template) Instantiate(title string, pages []Content) (domain.Deck, error) {
	if e := t.Validate(); e != nil {
		return domain.Deck{}, e
	}
	return t.instantiate(title, pages)
}
func (t Template) instantiate(title string, pages []Content) (domain.Deck, error) {
	d := domain.Blank(title)
	d.Canvas = t.Canvas
	d.Theme = t.Theme
	d.Frame = domain.Frame{}
	d.Slides = []domain.Slide{}
	if len(pages) < 1 || len(pages) > 100 {
		return d, fmt.Errorf("TEMPLATE_CONTENT_INVALID")
	}
	for _, p := range pages {
		l := t.Layouts[0]
		if p.LayoutID != "" {
			found := false
			for _, item := range t.Layouts {
				if item.ID == p.LayoutID {
					l = item
					found = true
					break
				}
			}
			if !found {
				return d, fmt.Errorf("TEMPLATE_LAYOUT_MISSING")
			}
		}
		b, _ := json.Marshal(l.Decorations)
		nodes := []domain.Node{}
		_ = json.Unmarshal(b, &nodes)
		for i := range nodes {
			nodes[i].ID = domain.ID("node")
			nodes[i].Z = i
		}
		bodySlots := 0
		for _, s := range l.Slots {
			if s.Kind == "body" {
				bodySlots++
			}
		}
		if bodySlots == 0 && len(p.Body) > 0 {
			return d, fmt.Errorf("TEMPLATE_OVERFLOW: 所选版式没有正文槽，请选择其他版式")
		}
		chunks := make([][]string, bodySlots)
		for i, line := range p.Body {
			at := i * bodySlots / max(1, len(p.Body))
			chunks[at] = append(chunks[at], line)
		}
		bodyIndex := 0
		for _, s := range l.Slots {
			text := p.Title
			if s.Kind == "body" {
				text = strings.Join(chunks[bodyIndex], "\n")
				bodyIndex++
				if text == "" {
					text = " "
				}
			}
			if len([]rune(text)) > s.MaxChars {
				return d, fmt.Errorf("TEMPLATE_OVERFLOW: %s 超过槽位 %s 容量，请拆页或换版式", p.Title, s.ID)
			}
			style := s.Style
			nodes = append(nodes, domain.Node{ID: domain.ID("node"), Type: "text", Role: s.Kind, Box: s.Box, Z: len(nodes) + 1, Text: text, Style: &style})
		}
		d.Slides = append(d.Slides, domain.Slide{ID: domain.ID("slide"), Revision: 1, Title: p.Title, Background: l.Background, Nodes: nodes, Notes: []string{fmt.Sprintf("模板 %s v%d，版式 %s；源业务文字与数据未复用。", t.Name, t.Version, l.Name)}})
	}
	if e := d.Validate(); e != nil {
		return d, e
	}
	return d, nil
}
