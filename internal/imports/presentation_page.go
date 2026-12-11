package imports

import (
	"ai-ppt-agent/internal/domain"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"strings"
)

type pageReader struct {
	p                                *Presentation
	page                             int
	part, currentPart, objectID      string
	slide, layout, master, themeTree *Element
	theme                            domain.Theme
	colors, colorMap                 map[string]string
	out                              ImportedPage
	issues                           map[string]bool
	objects                          map[string]bool
	current                          *Element
	err                              error
}

type coordinateTransform struct{ sx, sy, tx, ty float64 }

func (r *pageReader) issue(code, kind, message, text string) {
	if text == "" && kind == "unsupported" {
		text = sourceText(r.current)
	}
	key := r.currentPart + "#" + r.objectID + ":" + code
	if r.issues[key] {
		return
	}
	r.issues[key] = true
	if len(r.out.Issues) >= 10000 {
		r.err = fmt.Errorf("PPTX_OBJECT_LIMIT: 诊断数量超限")
		return
	}
	if len([]rune(text)) > 10000 {
		text = string([]rune(text)[:10000]) + "…"
	}
	r.out.Issues = append(r.out.Issues, ImportIssue{Page: r.page, Part: r.currentPart, ObjectID: r.objectID, Code: code, Kind: kind, Message: message, Text: text})
}

func (p *Presentation) ReadPage(ctx context.Context, page int) (ImportedPage, domain.Theme, error) {
	if page < 1 || page > len(p.slideParts) {
		return ImportedPage{}, domain.Theme{}, fmt.Errorf("PPTX_PAGE_INVALID")
	}
	r := &pageReader{p: p, page: page, part: p.slideParts[page-1], issues: map[string]bool{}, objects: map[string]bool{}}
	r.currentPart = r.part
	var err error
	r.slide, err = p.tree(r.part)
	if err != nil {
		return r.out, r.theme, err
	}
	lp, err := p.related(r.part, "slideLayout")
	if err != nil {
		return r.out, r.theme, err
	}
	mp, tp := "", ""
	if lp != "" {
		r.layout, err = p.tree(lp)
		if err != nil {
			return r.out, r.theme, err
		}
		mp, err = p.related(lp, "slideMaster")
		if err != nil {
			return r.out, r.theme, err
		}
	}
	if mp != "" {
		r.master, err = p.tree(mp)
		if err != nil {
			return r.out, r.theme, err
		}
		tp, err = p.related(mp, "theme")
		if err != nil {
			return r.out, r.theme, err
		}
	}
	if tp == "" {
		tp, err = p.related("ppt/presentation.xml", "theme")
		if err != nil {
			return r.out, r.theme, err
		}
	}
	if tp != "" {
		r.themeTree, err = p.tree(tp)
		if err != nil {
			return r.out, r.theme, err
		}
	}
	r.loadTheme(r.themeTree)
	r.out = ImportedPage{Slide: domain.Slide{ID: stableID("slide", p.Report.SHA256+r.part), Revision: 1, Title: fmt.Sprintf("第%d页", page), Background: "#FFFFFF", Nodes: []domain.Node{}, Notes: []string{}}, Assets: []domain.Asset{}, Issues: []ImportIssue{}, Mappings: []ImportMapping{}}
	if r.themeTree == nil {
		r.issue("THEME_MISSING", "simplified", "来源缺少主题，未显式指定的颜色和字体采用基础主题。", "")
	}
	for _, t := range []*Element{r.master, r.layout, r.slide} {
		if bg := descendant(t, pNS, "bg"); bg != nil {
			if col, ok := r.color(child(child(bg, pNS, "bgPr"), aNS, "solidFill")); ok {
				r.out.Slide.Background = col
			} else if ref := child(bg, pNS, "bgRef"); ref != nil {
				if col, ok := r.color(ref); ok {
					r.out.Slide.Background = col
				}
				r.issue("BACKGROUND_STYLE", "simplified", "主题背景简化为纯色。", "")
			} else {
				r.issue("BACKGROUND", "simplified", "复杂背景未还原，使用纯色背景。", "")
			}
			r.styleDiagnostics(bg)
		}
	}
	root := child(r.slide, pNS, "sld")
	if root == nil {
		return r.out, r.theme, fmt.Errorf("PPTX_SLIDE_INVALID")
	}
	if root.attr("show") == "0" || root.attr("show") == "false" {
		r.issue("HIDDEN_SLIDE", "simplified", "此页在原稿中隐藏，导入后将成为普通页面。", "")
	}
	if descendant(r.slide, pNS, "timing") != nil {
		r.issue("SOURCE_ANIMATION", "unsupported", "原稿动画未导入，可在编辑器中重新设计。", "")
	}
	if descendant(r.slide, pNS, "transition") != nil {
		r.issue("SOURCE_TRANSITION", "unsupported", "原稿转场未导入。", "")
	}
	identity := coordinateTransform{sx: 1, sy: 1}
	if root.attr("showMasterSp") != "0" && root.attr("showMasterSp") != "false" {
		if lr := child(r.layout, pNS, "sldLayout"); lr.attr("showMasterSp") != "0" && lr.attr("showMasterSp") != "false" {
			r.walk(ctx, descendant(r.master, pNS, "spTree"), mp, identity, true, false)
		}
		r.walk(ctx, descendant(r.layout, pNS, "spTree"), lp, identity, true, false)
	}
	r.walk(ctx, descendant(r.slide, pNS, "spTree"), r.part, identity, false, false)
	r.currentPart, r.objectID = r.part, ""
	if np, e := p.related(r.part, "notesSlide"); e != nil {
		return r.out, r.theme, e
	} else if np != "" {
		t, e := p.tree(np)
		if e != nil {
			return r.out, r.theme, e
		}
		for _, sp := range children(descendant(t, pNS, "spTree"), pNS, "sp") {
			if placeholder(sp).attr("type") == "body" {
				if text := objectText(sp); text != "" {
					r.out.Slide.Notes = append(r.out.Slide.Notes, text)
				}
			}
		}
	}
	for _, node := range r.out.Slide.Nodes {
		if node.Type == "text" && node.Role == "title" && strings.TrimSpace(node.Text) != "" {
			r.out.Slide.Title = strings.Split(node.Text, "\n")[0]
			break
		}
	}
	return r.out, r.theme, r.err
}

func (r *pageReader) walk(ctx context.Context, tree *Element, part string, tr coordinateTransform, inherited, inGroup bool) {
	if tree == nil || r.err != nil {
		return
	}
	for i, e := range tree.Children {
		if err := ctx.Err(); err != nil {
			r.err = err
			return
		}
		if len(r.out.Slide.Nodes) > 10000 {
			r.err = fmt.Errorf("PPTX_OBJECT_LIMIT: 单页对象数量超限")
			return
		}
		if nsMatch(e.Name.Space, pNS) && (e.Name.Local == "nvGrpSpPr" || e.Name.Local == "grpSpPr" || e.Name.Local == "extLst") {
			continue
		}
		r.currentPart = part
		r.current = e
		if e.Name.Local == "AlternateContent" && e.Name.Space == "http://schemas.openxmlformats.org/markup-compatibility/2006" {
			r.objectID = fmt.Sprintf("alternate-%d", i)
			var fallback *Element
			for _, c := range e.Children {
				if c.Name.Local == "Fallback" {
					fallback = c
					break
				}
			}
			r.issue("ALTERNATE_CONTENT", "simplified", "兼容对象使用后备内容；高级分支未导入。", "")
			if fallback != nil {
				r.walk(ctx, fallback, part, tr, inherited, inGroup)
			} else {
				r.issue("ALTERNATE_MISSING", "unsupported", "兼容对象没有可读取的后备内容。", sourceText(e))
			}
			continue
		}
		id := descendant(e, pNS, "cNvPr").attr("id")
		if id == "" {
			id = fmt.Sprintf("%s-%d", e.Name.Local, i)
		}
		r.objectID = id
		if inherited && placeholder(e) != nil {
			if typ := placeholder(e).attr("type"); typ == "ftr" || typ == "dt" || typ == "sldNum" {
				r.issue("MASTER_FIELD", "unsupported", "母版中的页脚、日期或页码字段未物化；请核对原稿显示规则。", sourceText(e))
			}
			continue
		}
		key := part + "#" + id
		if r.objects[key] {
			r.err = fmt.Errorf("PPTX_OBJECT_INVALID: 源对象ID重复")
			return
		}
		r.objects[key] = true
		if !nsMatch(e.Name.Space, pNS) {
			r.issue("UNKNOWN_OBJECT", "unsupported", "此对象类型未导入。", sourceText(e))
			continue
		}
		chain := r.chain(e, inherited)
		if e.Name.Local == "grpSp" {
			r.styleDiagnostics(child(e, pNS, "grpSpPr"))
			x := child(child(e, pNS, "grpSpPr"), aNS, "xfrm")
			if transformUnsupported(x) {
				r.issue("GROUP_TRANSFORM", "unsupported", "旋转或镜像的组合未导入。", sourceText(e))
				continue
			}
			off, ext, co, ce := child(x, aNS, "off"), child(x, aNS, "ext"), child(x, aNS, "chOff"), child(x, aNS, "chExt")
			if number(ce.attr("cx")) <= 0 || number(ce.attr("cy")) <= 0 {
				r.issue("GROUP_COORDINATES", "unsupported", "组合坐标无效。", sourceText(e))
				continue
			}
			sx, sy := number(ext.attr("cx"))/number(ce.attr("cx")), number(ext.attr("cy"))/number(ce.attr("cy"))
			next := coordinateTransform{sx: tr.sx * sx, sy: tr.sy * sy, tx: tr.tx + tr.sx*(number(off.attr("x"))-sx*number(co.attr("x"))), ty: tr.ty + tr.sy*(number(off.attr("y"))-sy*number(co.attr("y")))}
			start := len(r.out.Slide.Nodes)
			if inGroup {
				r.issue("NESTED_GROUP", "simplified", "嵌套组合展开到外层组合，成员坐标保留。", "")
			}
			r.walk(ctx, e, part, next, inherited, true)
			r.currentPart, r.objectID = part, id
			r.current = e
			if !inGroup && len(r.out.Slide.Nodes)-start >= 2 {
				r.addGroup(key, r.out.Slide.Nodes[start:])
			}
			continue
		}
		switch e.Name.Local {
		case "sp", "pic", "graphicFrame":
		default:
			r.issue("OBJECT_TYPE", "unsupported", "连接线、媒体或其他复杂对象未导入。", sourceText(e))
			continue
		}
		box, ok := r.geometry(e, chain, tr)
		if !ok {
			r.issue("GEOMETRY", "unsupported", "对象坐标缺失、旋转/镜像、越界或超出支持范围，未导入。", sourceText(e))
			continue
		}
		for _, shape := range chain {
			r.styleDiagnostics(shape)
		}
		start := len(r.out.Slide.Nodes)
		switch e.Name.Local {
		case "sp":
			r.shape(e, chain, box, tr, inGroup)
		case "pic":
			r.picture(e, box, part)
		case "graphicFrame":
			r.table(e, box)
		}
		if len(r.out.Slide.Nodes) > start {
			ids := []string{}
			for _, n := range r.out.Slide.Nodes[start:] {
				ids = append(ids, n.ID)
			}
			r.out.Mappings = append(r.out.Mappings, ImportMapping{Part: part, ObjectID: id, NodeIDs: ids})
		}
	}
}

func transformUnsupported(x *Element) bool {
	return number(x.attr("rot")) != 0 || x.attr("flipH") == "1" || x.attr("flipH") == "true" || x.attr("flipV") == "1" || x.attr("flipV") == "true"
}

func (r *pageReader) geometry(e *Element, chain []*Element, tr coordinateTransform) (domain.Box, bool) {
	x := pickProperty(chain, aNS, "xfrm")
	if e.Name.Local == "graphicFrame" {
		x = child(e, pNS, "xfrm")
	}
	if x == nil || transformUnsupported(x) {
		return domain.Box{}, false
	}
	off, ext := child(x, aNS, "off"), child(x, aNS, "ext")
	sx := r.p.Canvas.WidthPx / (r.p.Canvas.WidthIn * 914400)
	sy := r.p.Canvas.HeightPx / (r.p.Canvas.HeightIn * 914400)
	b := domain.Box{X: (tr.tx + number(off.attr("x"))*tr.sx) * sx, Y: (tr.ty + number(off.attr("y"))*tr.sy) * sy, W: number(ext.attr("cx")) * tr.sx * sx, H: number(ext.attr("cy")) * tr.sy * sy}
	return b, b.W > 0 && b.H > 0 && b.X >= 0 && b.Y >= 0 && b.X+b.W <= r.p.Canvas.WidthPx+0.001 && b.Y+b.H <= r.p.Canvas.HeightPx+0.001 && !math.IsInf(b.X+b.Y+b.W+b.H, 0) && !math.IsNaN(b.X+b.Y+b.W+b.H)
}

func (r *pageReader) appendNode(n domain.Node, suffix string) {
	n.ID = stableID("node", r.p.Report.SHA256+r.currentPart+"#"+r.objectID+suffix)
	n.Z = len(r.out.Slide.Nodes)
	n.SourceRefs = []string{"pptx:" + r.p.Report.SHA256 + ":" + r.currentPart + "#" + r.objectID}
	r.out.Slide.Nodes = append(r.out.Slide.Nodes, n)
}

func (r *pageReader) addGroup(key string, nodes []domain.Node) {
	if len(nodes) > 2000 {
		r.issue("GROUP_SIZE", "simplified", "组合成员数量超限，已展开。", "")
		return
	}
	ids := []string{}
	for _, n := range nodes {
		ids = append(ids, n.ID)
	}
	r.out.Slide.Groups = append(r.out.Slide.Groups, domain.NodeGroup{ID: stableID("group", r.p.Report.SHA256+key), NodeIDs: ids})
}

func (r *pageReader) shape(e *Element, chain []*Element, box domain.Box, tr coordinateTransform, inGroup bool) {
	text := objectText(e)
	geom := pickProperty(chain, aNS, "prstGeom")
	fill := effectiveFill(chain)
	col, hasFill := r.color(fill)
	noFill := fill != nil && fill.Name.Local == "noFill"
	if fill == nil {
		for _, shape := range chain {
			if ref := child(child(shape, pNS, "style"), aNS, "fillRef"); ref != nil && ref.attr("idx") != "0" {
				col, hasFill = r.color(ref)
				r.issue("THEME_SHAPE_STYLE", "simplified", "主题形状样式按基础纯色展开。", "")
			}
		}
	}
	start := len(r.out.Slide.Nodes)
	if geom != nil && hasFill && !noFill {
		kind := geom.attr("prst")
		if kind == "rect" || kind == "roundRect" || kind == "ellipse" {
			n := domain.Node{Type: "shape", Role: "decoration", Box: box, Shape: kind, Fill: col, StrokeColor: col}
			if ln := pickProperty(chain, aNS, "ln"); hasVisibleLine(ln) {
				if stroke, ok := r.color(child(ln, aNS, "solidFill")); ok {
					n.StrokeColor = stroke
					n.StrokeWidthPt = 1
					if ln.attr("w") != "" {
						n.StrokeWidthPt = math.Max(0, number(ln.attr("w"))/12700)
					}
				}
			}
			if kind == "roundRect" {
				n.CornerRadiusPx = math.Min(box.W, box.H) * 0.1667
				if descendant(geom, aNS, "gd") != nil {
					r.issue("CORNER_RADIUS", "simplified", "圆角使用基础半径。", "")
				}
			}
			r.appendNode(n, "-shape")
		} else {
			r.issue("SHAPE_GEOMETRY", "unsupported", "此预设形状未导入，文字单独保留。", text)
		}
	} else if geom != nil && (!noFill || text == "") || pickProperty(chain, aNS, "custGeom") != nil {
		r.issue("SHAPE_STYLE", "unsupported", "无填充轮廓或自定义图形未导入。", text)
	}
	if noFill && text != "" {
		if ln := pickProperty(chain, aNS, "ln"); hasVisibleLine(ln) {
			r.issue("SHAPE_OUTLINE", "unsupported", "无填充图形的轮廓未导入，文字保留。", text)
		}
	}
	if text != "" {
		role := "body"
		if ph := placeholder(e); ph.attr("type") == "title" || ph.attr("type") == "ctrTitle" {
			role = "title"
		}
		st := r.textStyle(chain, child(e, pNS, "txBody"), role)
		if tr.sy != 1 {
			st.FontSizePt *= tr.sy
			for i := range st.PaddingPx {
				st.PaddingPx[i] *= tr.sy
			}
		}
		if math.Abs(tr.sx-tr.sy) > 0.001 {
			r.issue("TEXT_SCALE", "simplified", "组合非等比缩放的文字按纵向比例换算。", "")
		}
		r.appendNode(domain.Node{Type: "text", Role: role, Box: box, Text: text, Style: &st}, "-text")
	}
	if !inGroup && len(r.out.Slide.Nodes)-start == 2 {
		r.addGroup(r.currentPart+"#"+r.objectID, r.out.Slide.Nodes[start:])
	}
}

func (r *pageReader) picture(e *Element, box domain.Box, part string) {
	blip := descendant(e, aNS, "blip")
	if relAttr(blip, "link") != "" {
		r.issue("LINKED_IMAGE", "unsupported", "外链图片未下载或导入。", "")
		return
	}
	rels, err := r.p.relationships(part)
	if err != nil {
		r.err = err
		return
	}
	rel, ok := rels[relAttr(blip, "embed")]
	if !ok || rel.External || !strings.HasSuffix(rel.Type, "/image") {
		r.issue("IMAGE_RELATIONSHIP", "unsupported", "图片引用缺失。", "")
		return
	}
	data := r.p.files[rel.Target]
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg") || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 16384 || cfg.Height > 16384 || int64(cfg.Width)*int64(cfg.Height) > 40000000 {
		r.issue("IMAGE_FORMAT", "unsupported", "仅导入有效且尺寸受限的PNG/JPEG图片。", "")
		return
	}
	if _, _, err = image.Decode(bytes.NewReader(data)); err != nil {
		r.issue("IMAGE_FORMAT", "unsupported", "图片数据损坏，未导入。", "")
		return
	}
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	ext, mime := "png", "image/png"
	if format == "jpeg" {
		ext, mime = "jpg", "image/jpeg"
	}
	a := domain.Asset{ID: "asset-" + digest[:24], Path: "assets/sha256/" + digest + "." + ext, Mime: mime, SHA256: digest, WidthPx: cfg.Width, HeightPx: cfg.Height, Provenance: "PPTX " + r.p.Report.SHA256 + " / " + rel.Target}
	n := domain.Node{Type: "image", Role: "image", Box: box, AssetID: a.ID, Fit: "contain", Alt: descendant(e, pNS, "cNvPr").attr("descr")}
	src := descendant(e, aNS, "srcRect")
	if src != nil {
		l, t, rr, b := number(src.attr("l"))/100000, number(src.attr("t"))/100000, number(src.attr("r"))/100000, number(src.attr("b"))/100000
		if l < 0 || t < 0 || rr < 0 || b < 0 || l+rr >= 1 || t+b >= 1 {
			r.issue("IMAGE_CROP", "unsupported", "此图片裁切超出支持范围。", "")
			return
		}
		if l+t+rr+b > 0 {
			n.Crop = &domain.Box{X: l, Y: t, W: 1 - l - rr, H: 1 - t - b}
			n.Fit = "cover"
		}
	}
	if n.Crop == nil && descendant(e, aNS, "stretch") != nil {
		if math.Abs(box.W/box.H-float64(cfg.Width)/float64(cfg.Height)) > 0.01 {
			r.issue("IMAGE_STRETCH", "simplified", "拉伸图片改为等比显示，请检查边缘留白。", "")
		}
	}
	if geom := descendant(e, aNS, "prstGeom"); geom != nil && geom.attr("prst") != "rect" {
		r.issue("IMAGE_MASK", "simplified", "图片形状蒙版改为矩形。", "")
	}
	if ln := child(child(e, pNS, "spPr"), aNS, "ln"); hasVisibleLine(ln) {
		r.issue("IMAGE_OUTLINE", "simplified", "图片描边未保留。", "")
	}
	r.out.Assets = append(r.out.Assets, a)
	r.out.Blobs = append(r.out.Blobs, ImportBlob{Asset: a, Data: data})
	r.appendNode(n, "-image")
}

func (r *pageReader) table(e *Element, box domain.Box) {
	table := descendant(e, aNS, "tbl")
	if table == nil {
		r.issue("GRAPHIC_FRAME", "unsupported", "图表、SmartArt或嵌入对象未导入。", "")
		return
	}
	// Current Scene tables use one shared style and export a bold first row.
	r.issue("TABLE_BASE_STYLE", "simplified", "表格使用统一文字、基础边框与等分行高；导出首行作为表头加粗。单元格文字与列宽保留。", "")
	grid := children(child(table, aNS, "tblGrid"), aNS, "gridCol")
	rows := children(table, aNS, "tr")
	if len(grid) == 0 || len(grid) > 100 || len(rows) == 0 || len(rows) > 500 {
		r.issue("TABLE_SIZE", "unsupported", "表格尺寸超出支持范围。", "")
		return
	}
	width := 0.0
	for _, c := range grid {
		width += number(c.attr("w"))
	}
	if width <= 0 {
		r.issue("TABLE_GRID", "unsupported", "表格列宽无效。", "")
		return
	}
	n := domain.Node{Type: "table", Role: "data", Box: box, Columns: []float64{}, Rows: [][]string{}}
	for _, c := range grid {
		w := number(c.attr("w")) / width * box.W
		if w <= 0 {
			r.issue("TABLE_GRID", "unsupported", "表格列宽无效。", "")
			return
		}
		n.Columns = append(n.Columns, w)
	}
	st := domain.Style{FontFamily: r.theme.BodyFont, FontSizePt: 18, TextColor: "#172033", HeaderFill: "#FFFFFF", BodyFill: "#FFFFFF", BorderColor: "#CBD5E1", CellPaddingPx: 0}
	for i, row := range rows {
		if row.attr("h") != rows[0].attr("h") {
			r.issue("TABLE_ROW_HEIGHT", "simplified", "表格行高改为等分。", "")
		}
		cells := children(row, aNS, "tc")
		if len(cells) != len(grid) {
			r.issue("TABLE_MERGED", "unsupported", "合并或不规则表格未导入。", "")
			return
		}
		texts := []string{}
		for j, cell := range cells {
			for _, name := range []string{"rowSpan", "gridSpan", "hMerge", "vMerge"} {
				if v := cell.attr(name); v != "" && v != "0" && v != "false" && !(name == "rowSpan" || name == "gridSpan") {
					r.issue("TABLE_MERGED", "unsupported", "合并表格未导入。", "")
					return
				}
				if (name == "rowSpan" || name == "gridSpan") && number(cell.attr(name)) > 1 {
					r.issue("TABLE_MERGED", "unsupported", "合并表格未导入。", "")
					return
				}
			}
			body := child(cell, aNS, "txBody")
			texts = append(texts, objectText(cell))
			cs := r.textStyle([]*Element{cell}, body, "body")
			if i == 0 && j == 0 {
				st.FontFamily = cs.FontFamily
				st.FontSizePt = cs.FontSizePt
				st.TextColor = cs.Color
			}
			if cs.FontFamily != st.FontFamily || cs.FontSizePt != st.FontSizePt || cs.Color != st.TextColor {
				r.issue("TABLE_CELL_STYLE", "simplified", "表格单元格文字样式统一为首单元格样式。", "")
			}
			if props := child(cell, aNS, "tcPr"); props != nil {
				r.issue("TABLE_CELL_FORMAT", "simplified", "表格单元格的填充、边框、内边距和对齐采用基础样式。", "")
			}
		}
		n.Rows = append(n.Rows, texts)
	}
	if descendant(table, aNS, "tableStyleId") != nil {
		r.issue("TABLE_THEME", "simplified", "表格主题样式采用基础表格样式；单元格内容与列宽保留。", "")
	}
	n.Style = &st
	r.appendNode(n, "-table")
}
