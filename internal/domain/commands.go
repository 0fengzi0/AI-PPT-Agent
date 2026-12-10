package domain

import (
	"encoding/json"
	"fmt"
	"sort"
)

type Command struct {
	Type       string                     `json:"type"`
	SlideID    string                     `json:"slideId,omitempty"`
	NodeID     string                     `json:"nodeId,omitempty"`
	NodeIDs    []string                   `json:"nodeIds,omitempty"`
	GroupID    string                     `json:"groupId,omitempty"`
	Text       *string                    `json:"text,omitempty"`
	Box        *Box                       `json:"box,omitempty"`
	Node       *Node                      `json:"node,omitempty"`
	Slide      *Slide                     `json:"slide,omitempty"`
	Style      map[string]json.RawMessage `json:"style,omitempty"`
	Fill       *string                    `json:"fill,omitempty"`
	Background *string                    `json:"background,omitempty"`
	AssetID    string                     `json:"assetId,omitempty"`
	Crop       *Box                       `json:"crop,omitempty"`
	Fit        string                     `json:"fit,omitempty"`
	Rows       [][]string                 `json:"rows,omitempty"`
	Columns    []float64                  `json:"columns,omitempty"`
	Categories []string                   `json:"categories,omitempty"`
	Series     []Series                   `json:"series,omitempty"`
	Order      []string                   `json:"order,omitempty"`
	Theme      *Theme                     `json:"theme,omitempty"`
	Animations *[]Animation               `json:"animations,omitempty"`
	Transition *Transition                `json:"transition,omitempty"`
}
type Scope struct {
	SlideIDs  []string `json:"slideIds"`
	NodeIDs   []string `json:"nodeIds"`
	WholeDeck bool     `json:"wholeDeck"`
}

func Apply(base Deck, revision int, commands []Command, scope *Scope) (Deck, error) {
	if base.Revision != revision {
		return Deck{}, fmt.Errorf("REVISION_CONFLICT: 页面已经变化，请基于最新修订重新生成")
	}
	if len(commands) == 0 || len(commands) > 2000 {
		return Deck{}, fmt.Errorf("SCHEMA_INVALID: 命令数量无效")
	}
	d := Clone(base)
	d.SchemaVersion = SceneVersion
	changed := map[string]bool{}
	for _, c := range commands {
		if scope != nil && !scope.WholeDeck {
			if c.Type == "UpdateTheme" || c.Type == "ReorderSlides" || !contains(scope.SlideIDs, c.SlideID) {
				return Deck{}, fmt.Errorf("SCOPE_VIOLATION: 修改超出指定页面")
			}
			if len(scope.NodeIDs) > 0 && !contains(scope.NodeIDs, c.NodeID) {
				return Deck{}, fmt.Errorf("SCOPE_VIOLATION: 修改超出选中对象")
			}
			if len(scope.NodeIDs) > 0 {
				allowed := map[string]bool{"SetText": true, "SetNodeStyle": true, "MoveNode": true, "ResizeNode": true, "ReplaceNode": true, "RemoveNode": true, "ReplaceAsset": true, "SetTableCells": true, "SetChartData": true, "SetNodeAnimations": true}
				if !allowed[c.Type] {
					return Deck{}, fmt.Errorf("SCOPE_VIOLATION: 对象范围不允许整页或新对象操作")
				}
			}
		}
		if c.Type == "UpdateTheme" {
			if c.Theme == nil {
				return Deck{}, fmt.Errorf("主题缺失")
			}
			d.Theme = *c.Theme
			for i := range d.Slides {
				for j := range d.Slides[i].Nodes {
					n := &d.Slides[i].Nodes[j]
					if n.Type == "text" {
						n.Style.FontFamily = d.Theme.BodyFont
						if n.Role == "title" {
							n.Style.FontFamily = d.Theme.DisplayFont
						}
					}
				}
				changed[d.Slides[i].ID] = true
			}
			continue
		}
		if c.Type == "InsertSlide" {
			if c.Slide == nil {
				return Deck{}, fmt.Errorf("页面缺失")
			}
			d.Slides = append(d.Slides, *c.Slide)
			changed[c.Slide.ID] = true
			continue
		}
		if c.Type == "ReorderSlides" {
			if len(c.Order) != len(d.Slides) {
				return Deck{}, fmt.Errorf("页序不完整")
			}
			m := map[string]Slide{}
			for _, s := range d.Slides {
				m[s.ID] = s
			}
			ordered := []Slide{}
			for _, id := range c.Order {
				s, ok := m[id]
				if !ok {
					return Deck{}, fmt.Errorf("页序重复或不存在")
				}
				ordered = append(ordered, s)
				delete(m, id)
			}
			d.Slides = ordered
			continue
		}
		si := -1
		for i := range d.Slides {
			if d.Slides[i].ID == c.SlideID {
				si = i
				break
			}
		}
		if si < 0 {
			return Deck{}, fmt.Errorf("NOT_FOUND: 页面不存在")
		}
		s := &d.Slides[si]
		changed[s.ID] = true
		switch c.Type {
		case "GroupNodes":
			if err := groupNodes(s, c.GroupID, c.NodeIDs); err != nil {
				return Deck{}, err
			}
			continue
		case "UngroupNodes":
			found := false
			for i, group := range s.Groups {
				if group.ID == c.GroupID {
					s.Groups = append(s.Groups[:i], s.Groups[i+1:]...)
					found = true
					break
				}
			}
			if !found {
				return Deck{}, fmt.Errorf("NOT_FOUND: 组合不存在")
			}
			continue
		case "SetSlideAnimations":
			if c.Animations == nil {
				return Deck{}, fmt.Errorf("ANIMATION_INVALID: 缺少动画列表")
			}
			s.Animations = append([]Animation{}, (*c.Animations)...)
			continue
		case "SetSlideTransition":
			s.Transition = c.Transition
			continue
		case "RemoveSlide":
			if len(d.Slides) == 1 {
				return Deck{}, fmt.Errorf("至少保留一页")
			}
			d.Slides = append(d.Slides[:si], d.Slides[si+1:]...)
			continue
		case "ReplaceSlide":
			if c.Slide == nil || c.Slide.ID != s.ID {
				return Deck{}, fmt.Errorf("替换页面标识错误")
			}
			oldRev := s.Revision
			*s = *c.Slide
			s.Revision = oldRev
			continue
		case "SetSlideBackground":
			if c.Background == nil {
				return Deck{}, fmt.Errorf("缺少颜色")
			}
			s.Background = *c.Background
			continue
		case "SetSlideTitle":
			if c.Text == nil {
				return Deck{}, fmt.Errorf("缺少标题")
			}
			s.Title = *c.Text
			continue
		case "InsertNode":
			if c.Node == nil {
				return Deck{}, fmt.Errorf("缺少对象")
			}
			s.Nodes = append(s.Nodes, *c.Node)
			continue
		case "ReorderNodes":
			if len(c.Order) != len(s.Nodes) {
				return Deck{}, fmt.Errorf("对象顺序不完整")
			}
			m := map[string]Node{}
			for _, n := range s.Nodes {
				m[n.ID] = n
			}
			a := []Node{}
			for z, id := range c.Order {
				n, ok := m[id]
				if !ok {
					return Deck{}, fmt.Errorf("对象顺序无效")
				}
				n.Z = z
				a = append(a, n)
				delete(m, id)
			}
			s.Nodes = a
			continue
		}
		ni := -1
		for i := range s.Nodes {
			if s.Nodes[i].ID == c.NodeID {
				ni = i
				break
			}
		}
		if ni < 0 {
			return Deck{}, fmt.Errorf("NOT_FOUND: 对象不存在")
		}
		n := &s.Nodes[ni]
		switch c.Type {
		case "SetNodeAnimations":
			if c.Animations == nil {
				return Deck{}, fmt.Errorf("ANIMATION_INVALID: 缺少动画列表")
			}
			for _, a := range *c.Animations {
				if a.NodeID != c.NodeID {
					return Deck{}, fmt.Errorf("SCOPE_VIOLATION: 动画目标超出指定对象")
				}
			}
			next := []Animation{}
			inserted := false
			for _, a := range s.Animations {
				if a.NodeID != c.NodeID {
					next = append(next, a)
					continue
				}
				if !inserted {
					next = append(next, (*c.Animations)...)
					inserted = true
				}
			}
			if !inserted {
				next = append(next, (*c.Animations)...)
			}
			s.Animations = next
		case "SetText":
			if n.Type != "text" || c.Text == nil {
				return Deck{}, fmt.Errorf("文字对象无效")
			}
			n.Text = *c.Text
		case "MoveNode", "ResizeNode":
			if c.Box == nil {
				return Deck{}, fmt.Errorf("位置缺失")
			}
			n.Box = *c.Box
			if n.Type == "table" && c.Type == "ResizeNode" {
				sum := 0.0
				for _, v := range n.Columns {
					sum += v
				}
				for i := range n.Columns {
					n.Columns[i] *= n.Box.W / sum
				}
			}
		case "SetNodeStyle":
			if c.Style != nil {
				if n.Style == nil {
					return Deck{}, fmt.Errorf("对象无样式")
				}
				a, _ := json.Marshal(n.Style)
				b, _ := json.Marshal(c.Style)
				var merged, patch map[string]any
				_ = json.Unmarshal(a, &merged)
				_ = json.Unmarshal(b, &patch)
				for k, v := range patch {
					allowed := map[string]bool{"fontFamily": true, "fontSizePt": true, "color": true, "bold": true, "italic": true, "align": true, "verticalAlign": true, "paddingPx": true, "lineHeight": true, "textColor": true, "headerFill": true, "bodyFill": true, "borderColor": true, "cellPaddingPx": true, "showLegend": true}
					if !allowed[k] || v == nil {
						return Deck{}, fmt.Errorf("STYLE_INVALID: 不支持的样式字段 %s", k)
					}
					merged[k] = v
				}
				x, _ := json.Marshal(merged)
				if err := json.Unmarshal(x, &n.Style); err != nil {
					return Deck{}, fmt.Errorf("STYLE_INVALID: 样式类型无效")
				}
			}
			if c.Fill != nil {
				n.Fill = *c.Fill
			}
		case "ReplaceNode":
			if c.Node == nil || c.Node.ID != n.ID {
				return Deck{}, fmt.Errorf("对象标识不匹配")
			}
			*n = *c.Node
		case "RemoveNode":
			s.Nodes = append(s.Nodes[:ni], s.Nodes[ni+1:]...)
			removeGroupMember(s, c.NodeID)
			animations := []Animation{}
			for _, a := range s.Animations {
				if a.NodeID != c.NodeID {
					animations = append(animations, a)
				}
			}
			s.Animations = animations
		case "ReplaceAsset":
			if n.Type != "image" {
				return Deck{}, fmt.Errorf("不是图片")
			}
			if c.AssetID != "" {
				n.AssetID = c.AssetID
			}
			if c.Fit != "" {
				n.Fit = c.Fit
			}
			n.Crop = c.Crop
		case "SetTableCells":
			if n.Type != "table" {
				return Deck{}, fmt.Errorf("不是表格")
			}
			n.Rows = c.Rows
			if c.Columns != nil {
				n.Columns = c.Columns
			}
		case "SetChartData":
			if n.Type != "chart" {
				return Deck{}, fmt.Errorf("不是图表")
			}
			n.Categories = c.Categories
			n.Series = c.Series
		default:
			return Deck{}, fmt.Errorf("COMMAND_UNSUPPORTED: %s", c.Type)
		}
	}
	for i := range d.Slides {
		if changed[d.Slides[i].ID] {
			d.Slides[i].Revision++
		}
		sort.SliceStable(d.Slides[i].Nodes, func(a, b int) bool { return d.Slides[i].Nodes[a].Z < d.Slides[i].Nodes[b].Z })
	}
	d.Revision++
	if err := d.Validate(); err != nil {
		return Deck{}, err
	}
	return d, nil
}
func contains(a []string, v string) bool {
	for _, x := range a {
		if x == v {
			return true
		}
	}
	return false
}
