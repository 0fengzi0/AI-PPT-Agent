package imports

import (
	"ai-ppt-agent/internal/domain"
	"ai-ppt-agent/internal/templates"
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
)

type Element struct {
	Name     xml.Name
	Attr     []xml.Attr
	Text     string
	Children []*Element
}

func parseXML(b []byte) (*Element, error) {
	return parseXMLContext(context.Background(), b)
}

func parseXMLContext(ctx context.Context, b []byte) (*Element, error) {
	dec := xml.NewDecoder(bytes.NewReader(b))
	root := &Element{}
	stack := []*Element{root}
	count := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		tok, e := dec.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, e
		}
		switch t := tok.(type) {
		case xml.StartElement:
			count++
			if count > 200000 || len(stack) > 128 {
				return nil, fmt.Errorf("XML_LIMIT")
			}
			n := &Element{Name: t.Name, Attr: t.Attr}
			p := stack[len(stack)-1]
			p.Children = append(p.Children, n)
			stack = append(stack, n)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			stack[len(stack)-1].Text += string(t)
		case xml.Directive:
			return nil, fmt.Errorf("XML_DIRECTIVE_DENIED")
		}
	}
	return root, nil
}
func (e *Element) all(name string) []*Element {
	out := []*Element{}
	for _, c := range e.Children {
		if c.Name.Local == name {
			out = append(out, c)
		}
		out = append(out, c.all(name)...)
	}
	return out
}
func (e *Element) first(name string) *Element {
	for _, c := range e.Children {
		if c.Name.Local == name {
			return c
		}
		if n := c.first(name); n != nil {
			return n
		}
	}
	return nil
}
func (e *Element) attr(name string) string {
	if e == nil {
		return ""
	}
	for _, a := range e.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}
func number(s string) float64 { v, _ := strconv.ParseFloat(s, 64); return v }

// ReadPackage bounds all expansion and rejects external relationships and active
// content. Callers never execute scripts or trust instructions in source text.
func ReadPackage(data []byte) (map[string][]byte, error) {
	return readPackage(context.Background(), data, false)
}

// Object imports can inspect inert attachments and links without executing or
// fetching them. Template analysis retains its original stricter policy.
func readPackage(ctx context.Context, data []byte, objects bool) (map[string][]byte, error) {
	if len(data) > 64<<20 {
		return nil, fmt.Errorf("IMPORT_TOO_LARGE")
	}
	z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if e != nil {
		return nil, fmt.Errorf("PPTX_INVALID")
	}
	if len(z.File) > 5000 {
		return nil, fmt.Errorf("PPTX_ENTRY_LIMIT")
	}
	out := map[string][]byte{}
	var total uint64
	for _, f := range z.File {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		name := f.Name
		if path.Clean(name) != name || strings.HasPrefix(name, "/") || strings.ContainsAny(name, ":\\") || strings.HasPrefix(name, "../") || out[name] != nil {
			return nil, fmt.Errorf("PPTX_PATH_INVALID")
		}
		total += f.UncompressedSize64
		if total > 256<<20 || f.UncompressedSize64 > 32<<20 {
			return nil, fmt.Errorf("PPTX_EXPANSION_LIMIT")
		}
		low := strings.ToLower(name)
		if strings.Contains(low, "vbaproject") || (!objects && strings.Contains(low, "/embeddings/")) || strings.Contains(low, "activex") {
			return nil, fmt.Errorf("PPTX_ACTIVE_CONTENT_DENIED")
		}
		r, e := f.Open()
		if e != nil {
			return nil, e
		}
		b, e := io.ReadAll(io.LimitReader(r, 32<<20+1))
		r.Close()
		if e != nil || len(b) > 32<<20 {
			return nil, fmt.Errorf("PPTX_ENTRY_INVALID")
		}
		out[name] = b
		if strings.HasSuffix(name, ".xml") || strings.HasSuffix(name, ".rels") {
			tree, e := parseXMLContext(ctx, b)
			if e != nil {
				return nil, e
			}
			for _, rel := range tree.all("Relationship") {
				if !objects && rel.attr("TargetMode") == "External" {
					return nil, fmt.Errorf("PPTX_EXTERNAL_RELATIONSHIP_DENIED: 请先移除外链")
				}
			}
		}
	}
	if out["ppt/presentation.xml"] == nil || out["[Content_Types].xml"] == nil {
		return nil, fmt.Errorf("PPTX_INVALID")
	}
	return out, nil
}
func AnalyzePPTX(data []byte, filename string, selected []int) (templates.Template, error) {
	files, e := ReadPackage(data)
	if e != nil {
		return templates.Template{}, e
	}
	presentation, e := parseXML(files["ppt/presentation.xml"])
	if e != nil {
		return templates.Template{}, e
	}
	size := presentation.first("sldSz")
	cx, cy := number(size.attr("cx")), number(size.attr("cy"))
	if cx <= 0 || cy <= 0 {
		return templates.Template{}, fmt.Errorf("PPTX_SIZE_INVALID")
	}
	blank := domain.Blank("template")
	sum := sha256.Sum256(data)
	t := templates.Template{Name: strings.TrimSuffix(filename, path.Ext(filename)), Canvas: domain.Canvas{WidthPx: 1920, HeightPx: 1920 * cy / cx, WidthIn: cx / 914400, HeightIn: cy / 914400}, Theme: blank.Theme, Source: templates.Source{Kind: "pptx", Filename: filename, SHA256: hex.EncodeToString(sum[:]), Pages: selected, Warnings: []string{"原生几何与文字角色提取；未进行源PPTX原生视觉检查。母版、特效、动画和图表数据未还原。图片与旧业务文字不作为固定装饰。"}}, Layouts: []templates.Layout{}}
	relTree, e := parseXML(files["ppt/_rels/presentation.xml.rels"])
	if e != nil {
		return t, e
	}
	rels := map[string]string{}
	for _, r := range relTree.all("Relationship") {
		target := path.Clean(path.Join("ppt", r.attr("Target")))
		if !strings.HasPrefix(target, "ppt/") {
			return t, fmt.Errorf("PPTX_RELATIONSHIP_INVALID")
		}
		rels[r.attr("Id")] = target
	}
	slides := presentation.all("sldId")
	if len(slides) == 0 || len(slides) > 500 {
		return t, fmt.Errorf("PPTX_SLIDE_LIMIT")
	}
	if len(selected) == 0 {
		for i := 0; i < min(6, len(slides)); i++ {
			selected = append(selected, i+1)
		}
	}
	if len(selected) > 30 {
		return t, fmt.Errorf("TEMPLATE_PAGE_LIMIT")
	}
	t.Source.Pages = selected
	for _, i := range selected {
		if i < 1 || i > len(slides) {
			return t, fmt.Errorf("PPTX_PAGE_INVALID")
		}
		sid := ""
		for _, a := range slides[i-1].Attr {
			if a.Name.Local == "id" && strings.Contains(a.Name.Space, "relationships") {
				sid = a.Value
			}
		}
		b := files[rels[sid]]
		if len(b) == 0 {
			return t, fmt.Errorf("PPTX_SLIDE_MISSING")
		}
		tree, e := parseXML(b)
		if e != nil {
			return t, e
		}
		layout := templates.Layout{ID: fmt.Sprintf("layout-%d", i), Name: fmt.Sprintf("第%d页版式", i), Background: "#FFFFFF", Decorations: []domain.Node{}, Slots: []templates.Slot{}}
		if bg := tree.first("bg"); bg != nil {
			if c := bg.first("srgbClr"); c != nil && domain.ValidColor("#"+c.attr("val")) {
				layout.Background = "#" + c.attr("val")
			}
		}
		shapes := tree.all("sp")
		titleAdded := false
		for _, shape := range shapes {
			xfrm := shape.first("xfrm")
			if xfrm == nil {
				continue
			}
			off, ext := xfrm.first("off"), xfrm.first("ext")
			box := domain.Box{X: number(off.attr("x")) / cx * t.Canvas.WidthPx, Y: number(off.attr("y")) / cy * t.Canvas.HeightPx, W: number(ext.attr("cx")) / cx * t.Canvas.WidthPx, H: number(ext.attr("cy")) / cy * t.Canvas.HeightPx}
			if box.W < 1 || box.H < 1 || box.X < 0 || box.Y < 0 || box.X+box.W > t.Canvas.WidthPx+1 || box.Y+box.H > t.Canvas.HeightPx+1 {
				continue
			}
			texts := shape.all("t")
			text := ""
			for _, v := range texts {
				text += v.Text
			}
			if strings.TrimSpace(text) != "" {
				kind := "body"
				ph := shape.first("ph")
				if !titleAdded && (ph.attr("type") == "title" || ph.attr("type") == "ctrTitle" || len(layout.Slots) == 0) {
					kind = "title"
					titleAdded = true
				}
				style := domain.Style{FontFamily: t.Theme.BodyFont, FontSizePt: 24, Color: "#172033", Align: "left", VerticalAlign: "top", PaddingPx: []float64{0, 0, 0, 0}, LineHeight: 1.2}
				if kind == "title" {
					style.FontSizePt = 36
					style.Bold = true
				}
				run := shape.first("rPr")
				if run != nil {
					if v := number(run.attr("sz")) / 100; v >= 8 && v <= 120 {
						style.FontSizePt = v
					}
					style.Bold = run.attr("b") == "1"
					if c := run.first("srgbClr"); c != nil && domain.ValidColor("#"+c.attr("val")) {
						style.Color = "#" + c.attr("val")
					}
					if font := run.first("ea"); font != nil && font.attr("typeface") != "" {
						style.FontFamily = font.attr("typeface")
					}
				}
				maxChars := max(20, int(box.W/(style.FontSizePt*2)*box.H/(style.FontSizePt*2.5)))
				layout.Slots = append(layout.Slots, templates.Slot{ID: domain.ID("slot"), Kind: kind, Box: box, Style: style, MaxChars: maxChars})
				continue
			}
			geom := shape.first("prstGeom")
			fill := shape.first("solidFill")
			if geom != nil && fill != nil {
				c := fill.first("srgbClr")
				color := "#" + c.attr("val")
				if domain.ValidColor(color) && (geom.attr("prst") == "rect" || geom.attr("prst") == "roundRect" || geom.attr("prst") == "ellipse") {
					layout.Decorations = append(layout.Decorations, domain.Node{ID: domain.ID("node"), Type: "shape", Role: "decoration", Box: box, Z: len(layout.Decorations), Shape: geom.attr("prst"), Fill: color})
				}
			}
		}
		if len(layout.Slots) == 0 {
			t.Source.Warnings = append(t.Source.Warnings, fmt.Sprintf("第%d页没有可提取原生文字，跳过；可改用PDF/图片视觉分析。", i))
			continue
		}
		t.Layouts = append(t.Layouts, layout)
	}
	return t, t.Validate()
}
