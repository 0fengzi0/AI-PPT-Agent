package imports

import (
	"ai-ppt-agent/internal/domain"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
)

func (r *pageReader) loadTheme(tree *Element) {
	r.colors = map[string]string{"dk1": "#000000", "lt1": "#FFFFFF", "dk2": "#172033", "lt2": "#F4F6FA", "accent1": "#4472C4", "accent2": "#ED7D31", "accent3": "#A5A5A5", "accent4": "#FFC000", "accent5": "#5B9BD5", "accent6": "#70AD47", "hlink": "#0563C1", "folHlink": "#954F72"}
	r.colorMap = map[string]string{"tx1": "dk1", "bg1": "lt1", "tx2": "dk2", "bg2": "lt2"}
	for _, t := range []*Element{r.master, r.layout, r.slide} {
		m := descendant(t, pNS, "clrMap")
		if m == nil {
			m = descendant(t, aNS, "overrideClrMapping")
		}
		if m != nil {
			for _, a := range m.Attr {
				r.colorMap[a.Name.Local] = a.Value
			}
		}
	}
	clr := descendant(tree, aNS, "clrScheme")
	if clr != nil {
		for _, c := range clr.Children {
			if col, ok := r.color(c); ok {
				r.colors[c.Name.Local] = col
			}
		}
	}
	r.theme = domain.Blank("import").Theme
	r.theme.ID = stableID("theme", r.p.Report.SHA256+"/"+r.part)
	r.theme.Name = "导入主题"
	if fs := descendant(tree, aNS, "fontScheme"); fs != nil {
		if v := themeFont(child(fs, aNS, "minorFont")); v != "" {
			r.theme.BodyFont = v
		}
		if v := themeFont(child(fs, aNS, "majorFont")); v != "" {
			r.theme.DisplayFont = v
		}
	}
	r.theme.Colors = []string{}
	for _, name := range []string{"dk1", "lt1", "dk2", "lt2", "accent1", "accent2", "accent3", "accent4", "accent5", "accent6"} {
		r.theme.Colors = append(r.theme.Colors, r.colors[name])
	}
}

func themeFont(e *Element) string {
	if c := child(e, aNS, "ea"); c.attr("typeface") != "" {
		return c.attr("typeface")
	}
	for _, c := range children(e, aNS, "font") {
		if c.attr("script") == "Hans" {
			return c.attr("typeface")
		}
	}
	return child(e, aNS, "latin").attr("typeface")
}

func (r *pageReader) font(v string) string {
	if strings.HasPrefix(v, "+mj") {
		return r.theme.DisplayFont
	}
	if strings.HasPrefix(v, "+mn") {
		return r.theme.BodyFont
	}
	return v
}

func (r *pageReader) color(e *Element) (string, bool) {
	if e == nil {
		return "", false
	}
	var c *Element
	for _, v := range e.Children {
		if nsMatch(v.Name.Space, aNS) && (v.Name.Local == "srgbClr" || v.Name.Local == "schemeClr" || v.Name.Local == "sysClr" || v.Name.Local == "prstClr") {
			c = v
			break
		}
	}
	if c == nil {
		return "", false
	}
	col := ""
	switch c.Name.Local {
	case "srgbClr":
		col = "#" + c.attr("val")
	case "sysClr":
		col = "#" + c.attr("lastClr")
	case "schemeClr":
		key := c.attr("val")
		if mapped := r.colorMap[key]; mapped != "" {
			key = mapped
		}
		col = r.colors[key]
	case "prstClr":
		col = map[string]string{"black": "#000000", "white": "#FFFFFF", "red": "#FF0000", "blue": "#0000FF", "green": "#008000", "yellow": "#FFFF00", "gray": "#808080"}[c.attr("val")]
	}
	if !domain.ValidColor(col) {
		return "", false
	}
	// Tint/shade/luminance transforms are approximated in sRGB. Any such
	// approximation is reported by styleDiagnostics rather than called lossless.
	channels := []float64{}
	for i := 1; i < 7; i += 2 {
		v, _ := strconv.ParseUint(col[i:i+2], 16, 8)
		channels = append(channels, float64(v))
	}
	for _, t := range c.Children {
		v := number(t.attr("val")) / 100000
		for i, ch := range channels {
			switch t.Name.Local {
			case "tint":
				ch = ch + (255-ch)*v
			case "shade", "lumMod":
				ch *= v
			case "lumOff":
				ch += 255 * v
			}
			channels[i] = math.Max(0, math.Min(255, ch))
		}
	}
	return fmt.Sprintf("#%02X%02X%02X", int(math.Round(channels[0])), int(math.Round(channels[1])), int(math.Round(channels[2]))), true
}

func objectText(e *Element) string {
	if e == nil {
		return ""
	}
	body := child(e, pNS, "txBody")
	if body == nil {
		body = child(e, aNS, "txBody")
	}
	if body == nil {
		body = e
	}
	paragraphs := children(body, aNS, "p")
	if len(paragraphs) == 0 {
		return ""
	}
	parts := []string{}
	for _, p := range paragraphs {
		var b strings.Builder
		for _, c := range p.Children {
			if !nsMatch(c.Name.Space, aNS) {
				continue
			}
			switch c.Name.Local {
			case "r", "fld":
				if t := child(c, aNS, "t"); t != nil {
					b.WriteString(t.Text)
				}
			case "br":
				b.WriteByte('\n')
			case "tab":
				b.WriteByte('\t')
			}
		}
		parts = append(parts, b.String())
	}
	return strings.Join(parts, "\n")
}

// Unsupported groups/frames can still expose their text in the loss report.
func sourceText(e *Element) string {
	if e == nil {
		return ""
	}
	if text := objectText(e); text != "" {
		return text
	}
	parts := []string{}
	for _, c := range e.Children {
		if text := sourceText(c); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n")
}

func placeholder(e *Element) *Element { return descendant(e, pNS, "ph") }

func matchPlaceholder(tree, e *Element) *Element {
	ph := placeholder(e)
	if ph == nil || tree == nil {
		return nil
	}
	idx := ph.attr("idx")
	if idx == "" {
		idx = "0"
	}
	typ := ph.attr("type")
	if typ == "" {
		typ = "body"
	}
	var sameType *Element
	for _, sp := range children(descendant(tree, pNS, "spTree"), pNS, "sp") {
		candidate := placeholder(sp)
		if candidate == nil {
			continue
		}
		ci := candidate.attr("idx")
		if ci == "" {
			ci = "0"
		}
		ct := candidate.attr("type")
		if ct == "" {
			ct = "body"
		}
		if ci == idx {
			return sp
		}
		if ct == typ {
			sameType = sp
		}
	}
	return sameType
}

func (r *pageReader) chain(e *Element, inherited bool) []*Element {
	if inherited || placeholder(e) == nil {
		return []*Element{e}
	}
	l := matchPlaceholder(r.layout, e)
	m := matchPlaceholder(r.master, l)
	if m == nil {
		m = matchPlaceholder(r.master, e)
	}
	return []*Element{m, l, e}
}

func shapeProperties(e *Element) *Element {
	if e == nil {
		return nil
	}
	return child(e, pNS, "spPr")
}

func pickProperty(chain []*Element, ns, name string) *Element {
	var found *Element
	for _, e := range chain {
		if c := child(shapeProperties(e), ns, name); c != nil {
			found = c
		}
	}
	return found
}

func effectiveFill(chain []*Element) *Element {
	var found *Element
	for _, e := range chain {
		props := shapeProperties(e)
		if props == nil {
			continue
		}
		for _, c := range props.Children {
			if nsMatch(c.Name.Space, aNS) {
				switch c.Name.Local {
				case "noFill", "solidFill", "gradFill", "pattFill", "blipFill", "grpFill":
					found = c
				}
			}
		}
	}
	return found
}

// Empty lines do not establish a visible outline. Fully transparent or
// explicitly zero-width lines can be represented exactly by omitting a stroke.
func hasVisibleLine(line *Element) bool {
	if line == nil || child(line, aNS, "noFill") != nil || line.attr("w") != "" && number(line.attr("w")) <= 0 {
		return false
	}
	if alpha := descendant(line, aNS, "alpha"); alpha != nil && alpha.attr("val") == "0" && descendant(line, aNS, "alphaOff") == nil {
		return false
	}
	return line.attr("w") != "" || child(line, aNS, "solidFill") != nil || child(line, aNS, "gradFill") != nil || child(line, aNS, "pattFill") != nil
}

func (r *pageReader) applyRunStyle(st *domain.Style, pr *Element) {
	if pr == nil {
		return
	}
	if sz := number(pr.attr("sz")); sz > 0 {
		st.FontSizePt = sz / 100
	}
	if pr.attr("b") != "" {
		st.Bold = pr.attr("b") == "1" || pr.attr("b") == "true"
	}
	if pr.attr("i") != "" {
		st.Italic = pr.attr("i") == "1" || pr.attr("i") == "true"
	}
	if col, ok := r.color(child(pr, aNS, "solidFill")); ok {
		st.Color = col
	}
	for _, kind := range []string{"latin", "ea"} {
		if font := child(pr, aNS, kind).attr("typeface"); font != "" {
			st.FontFamily = r.font(font)
		}
	}
	latin, ea := r.font(child(pr, aNS, "latin").attr("typeface")), r.font(child(pr, aNS, "ea").attr("typeface"))
	if latin != "" && ea != "" && latin != ea {
		r.issue("MIXED_SCRIPT_FONTS", "simplified", "中西文字体统一为东亚字体，请核对字体与换行。", "")
	}
}

func (r *pageReader) applyParagraph(st *domain.Style, pr *Element) {
	if pr == nil {
		return
	}
	if align := pr.attr("algn"); align != "" {
		st.Align = map[string]string{"l": "left", "ctr": "center", "r": "right"}[align]
		if st.Align == "" {
			st.Align = "left"
			r.issue("PARAGRAPH_ALIGNMENT", "simplified", "两端/分散对齐简化为左对齐。", "")
		}
	}
	if spc := child(child(pr, aNS, "lnSpc"), aNS, "spcPct"); spc != nil {
		st.LineHeight = number(spc.attr("val")) / 100000
		if st.LineHeight < 1 {
			st.LineHeight = 1
			r.issue("LINE_SPACING", "simplified", "小于单倍的行距简化为单倍。", "")
		}
	}
	if child(child(pr, aNS, "lnSpc"), aNS, "spcPts") != nil {
		r.issue("LINE_SPACING", "simplified", "固定磅值行距简化为相对行距。", "")
	}
	r.applyRunStyle(st, child(pr, aNS, "defRPr"))
	for _, name := range []string{"buChar", "buAutoNum", "buBlip", "spcBef", "spcAft", "tabLst"} {
		if child(pr, aNS, name) != nil {
			r.issue("PARAGRAPH_FORMAT", "simplified", "项目符号、段间距或制表位未完整保留；文字及换行保留。", "")
		}
	}
	if pr.attr("lvl") != "" && pr.attr("lvl") != "0" || pr.attr("marL") != "" && pr.attr("marL") != "0" || pr.attr("indent") != "" && pr.attr("indent") != "0" {
		r.issue("PARAGRAPH_INDENT", "simplified", "段落缩进与列表层级未保留。", "")
	}
}

func (r *pageReader) textStyle(chain []*Element, body *Element, role string) domain.Style {
	ppi := r.p.Canvas.WidthPx / r.p.Canvas.WidthIn
	st := domain.Style{FontFamily: r.theme.BodyFont, FontSizePt: 18, Color: "#000000", Align: "left", VerticalAlign: "top", PaddingPx: []float64{.05 * ppi, .1 * ppi, .05 * ppi, .1 * ppi}, LineHeight: 1}
	if role == "title" {
		st.FontFamily = r.theme.DisplayFont
	}
	root := child(r.p.root, pNS, "presentation")
	r.applyParagraph(&st, child(child(root, pNS, "defaultTextStyle"), aNS, "lvl1pPr"))
	kind := "otherStyle"
	if role == "title" {
		kind = "titleStyle"
	} else if placeholder(chain[len(chain)-1]) != nil {
		kind = "bodyStyle"
	}
	r.applyParagraph(&st, child(child(child(child(r.master, pNS, "sldMaster"), pNS, "txStyles"), pNS, kind), aNS, "lvl1pPr"))
	for _, e := range chain {
		if ref := child(child(e, pNS, "style"), aNS, "fontRef"); ref != nil {
			if col, ok := r.color(ref); ok {
				st.Color = col
			}
			if ref.attr("idx") == "major" {
				st.FontFamily = r.theme.DisplayFont
			} else if ref.attr("idx") == "minor" {
				st.FontFamily = r.theme.BodyFont
			}
		}
		tx := child(e, pNS, "txBody")
		if tx == nil {
			continue
		}
		r.applyParagraph(&st, child(child(tx, aNS, "lstStyle"), aNS, "lvl1pPr"))
		// Placeholder formatting can live in an empty inherited paragraph.
		paragraph := child(tx, aNS, "p")
		r.applyParagraph(&st, child(paragraph, aNS, "pPr"))
		r.applyRunStyle(&st, child(paragraph, aNS, "endParaRPr"))
		if e != chain[len(chain)-1] {
			r.applyRunStyle(&st, child(child(paragraph, aNS, "r"), aNS, "rPr"))
		}
		pr := child(tx, aNS, "bodyPr")
		if pr != nil {
			for i, name := range []string{"tIns", "rIns", "bIns", "lIns"} {
				if pr.attr(name) != "" {
					st.PaddingPx[i] = math.Max(0, number(pr.attr(name))/914400*r.p.Canvas.WidthPx/r.p.Canvas.WidthIn)
				}
			}
			if anchor := pr.attr("anchor"); anchor != "" {
				if v := map[string]string{"t": "top", "ctr": "middle", "b": "bottom"}[anchor]; v != "" {
					st.VerticalAlign = v
				} else {
					r.issue("TEXT_ANCHOR", "simplified", "文字锚点简化为顶部。", "")
				}
			}
		}
	}
	base := st
	var first *domain.Style
	var firstParagraph *domain.Style
	for _, p := range children(body, aNS, "p") {
		ps := base
		r.applyParagraph(&ps, child(p, aNS, "pPr"))
		if firstParagraph == nil {
			copy := ps
			firstParagraph = &copy
		} else if !reflect.DeepEqual(*firstParagraph, ps) {
			r.issue("RICH_TEXT", "simplified", "同一文字框的多种字符/段落样式统一为首段样式，完整文字保留。", "")
		}
		for _, run := range p.Children {
			if !nsMatch(run.Name.Space, aNS) || (run.Name.Local != "r" && run.Name.Local != "fld") {
				continue
			}
			current := ps
			r.applyRunStyle(&current, child(run, aNS, "rPr"))
			if first == nil {
				copy := current
				first = &copy
			} else if !reflect.DeepEqual(*first, current) {
				r.issue("RICH_TEXT", "simplified", "同一文字框的多种字符/段落样式统一为首段样式，完整文字保留。", "")
			}
		}
	}
	if first != nil {
		st = *first
	}
	if pr := child(body, aNS, "bodyPr"); pr != nil {
		if pr.attr("vert") != "" && pr.attr("vert") != "horz" || number(pr.attr("rot")) != 0 {
			r.issue("VERTICAL_TEXT", "simplified", "竖排或旋转文字改为横排。", "")
		}
		if fit := child(pr, aNS, "normAutofit"); fit.attr("fontScale") != "" && fit.attr("fontScale") != "100000" || child(pr, aNS, "spAutoFit") != nil {
			r.issue("TEXT_AUTOFIT", "simplified", "源文件自动适应策略未保留，请检查字框与换行。", "")
		}
		if pr.attr("numCol") != "" && pr.attr("numCol") != "1" {
			r.issue("TEXT_COLUMNS", "simplified", "文字分栏改为单栏。", "")
		}
		if pr.attr("wrap") == "none" {
			r.issue("TEXT_WRAP", "simplified", "源文件不自动换行设置未保留，请核对文字框。", "")
		}
	}
	return st
}

func (r *pageReader) styleDiagnostics(e *Element) {
	if e == nil {
		return
	}
	if nsMatch(e.Name.Space, aNS) && e.Name.Local == "ln" && !hasVisibleLine(e) {
		return
	}
	for _, c := range e.Children {
		if nsMatch(c.Name.Space, aNS) {
			switch c.Name.Local {
			case "gradFill", "pattFill":
				r.issue("COMPLEX_FILL", "simplified", "渐变、图案或纹理填充未完整保留。", "")
			case "solidFill":
				if _, ok := r.color(c); !ok {
					r.issue("COLOR_UNSUPPORTED", "simplified", "此颜色表达无法解析，采用基础颜色。", "")
				}
			case "effectLst", "effectDag":
				if len(c.Children) > 0 {
					r.issue("EFFECTS", "simplified", "阴影、发光等特效未保留。", "")
				}
			case "alpha", "alphaMod", "alphaOff":
				if c.Name.Local == "alphaOff" && number(c.attr("val")) != 0 || c.Name.Local != "alphaOff" && c.attr("val") != "100000" {
					r.issue("TRANSPARENCY", "simplified", "对象透明度未保留。", "")
				}
			case "tint", "shade", "lumMod", "lumOff":
				r.issue("COLOR_TRANSFORM", "simplified", "主题颜色变换采用近似换算，请核对颜色。", "")
			case "hlinkClick", "hlinkMouseOver":
				r.issue("HYPERLINK", "unsupported", "超链接功能未导入。", "")
			case "prstDash", "custDash", "headEnd", "tailEnd":
				if c.Name.Local == "custDash" || c.Name.Local == "prstDash" && c.attr("val") != "solid" || (c.Name.Local == "headEnd" || c.Name.Local == "tailEnd") && c.attr("type") != "none" {
					r.issue("LINE_FORMAT", "simplified", "虚线、箭头或复杂线型简化为基础描边。", "")
				}
			case "blip":
				for _, effect := range c.Children {
					if nsMatch(effect.Name.Space, aNS) && effect.Name.Local != "extLst" {
						r.issue("IMAGE_EFFECT", "simplified", "图片颜色或透明度特效未保留。", "")
					}
				}
			}
			if c.Name.Local == "rPr" || c.Name.Local == "defRPr" {
				for _, a := range c.Attr {
					if (a.Name.Local == "u" && a.Value != "none") || (a.Name.Local == "strike" && a.Value != "noStrike") || (a.Name.Local == "baseline" && a.Value != "0") || (a.Name.Local == "spc" && a.Value != "0") {
						r.issue("CHARACTER_FORMAT", "simplified", "下划线、删除线、上下标或字间距未完整保留。", "")
					}
				}
			}
		}
		r.styleDiagnostics(c)
	}
}
