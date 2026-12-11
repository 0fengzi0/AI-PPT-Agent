package imports

import (
	"ai-ppt-agent/internal/domain"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"net/url"
	"path"
	"sort"
	"strings"
)

const ImportVersion = "0.1.0"

const (
	pNS = "http://schemas.openxmlformats.org/presentationml/2006/main"
	aNS = "http://schemas.openxmlformats.org/drawingml/2006/main"
	rNS = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
)

// ImportIssue describes loss rather than asserting visual fidelity. Source text
// is retained in diagnostics when an object cannot be represented in Scene.
type ImportIssue struct {
	Page     int    `json:"page"`
	Part     string `json:"part"`
	ObjectID string `json:"objectId,omitempty"`
	Code     string `json:"code"`
	Kind     string `json:"kind"` // simplified, unsupported, information
	Message  string `json:"message"`
	Text     string `json:"text,omitempty"`
}

type ImportMapping struct {
	Part     string   `json:"part"`
	ObjectID string   `json:"objectId"`
	NodeIDs  []string `json:"nodeIds"`
}

type ImportReport struct {
	Version         string          `json:"version"`
	Filename        string          `json:"filename"`
	SHA256          string          `json:"sha256"`
	TotalPages      int             `json:"totalPages"`
	Pages           []int           `json:"pages"`
	Issues          []ImportIssue   `json:"issues"`
	Mappings        []ImportMapping `json:"mappings"`
	NativeNodes     int             `json:"nativeNodes"`
	ImageNodes      int             `json:"imageNodes"`
	RequiresConsent bool            `json:"requiresConsent"`
	AppliedRevision int             `json:"appliedRevision,omitempty"`
	HTMLVisual      string          `json:"htmlVisual"`
	NativeVisual    string          `json:"nativeVisual"`
	OfficeEditing   string          `json:"officeEditing"`
}

func (r *ImportReport) Add(issues ...ImportIssue) {
	for _, issue := range issues {
		r.Issues = append(r.Issues, issue)
		if issue.Kind != "information" {
			r.RequiresConsent = true
		}
	}
}

type ImportBlob struct {
	Asset domain.Asset
	Data  []byte
}

type ImportedPage struct {
	Slide    domain.Slide    `json:"slide"`
	Assets   []domain.Asset  `json:"assets"`
	Issues   []ImportIssue   `json:"issues"`
	Mappings []ImportMapping `json:"mappings"`
	Blobs    []ImportBlob    `json:"-"`
}

type relationship struct {
	ID, Type, Target string
	External         bool
}

type Presentation struct {
	ctx        context.Context
	files      map[string][]byte
	trees      map[string]*Element
	rels       map[string]map[string]relationship
	root       *Element
	slideParts []string
	Canvas     domain.Canvas
	Report     ImportReport
}

// XML helpers use namespaces, not prefixes chosen by a source author. Strict
// OOXML namespace aliases are accepted without accepting arbitrary XML names.
func nsMatch(actual, expected string) bool {
	return actual == expected || actual == strings.Replace(expected, "http://schemas.openxmlformats.org/", "http://purl.oclc.org/ooxml/", 1) ||
		(expected == pNS && actual == "http://purl.oclc.org/ooxml/presentationml/main") ||
		(expected == aNS && actual == "http://purl.oclc.org/ooxml/drawingml/main") ||
		(expected == rNS && actual == "http://purl.oclc.org/ooxml/officeDocument/relationships")
}

func child(e *Element, ns, name string) *Element {
	if e != nil {
		for _, c := range e.Children {
			if c.Name.Local == name && nsMatch(c.Name.Space, ns) {
				return c
			}
		}
	}
	return nil
}

func children(e *Element, ns, name string) []*Element {
	out := []*Element{}
	if e != nil {
		for _, c := range e.Children {
			if c.Name.Local == name && nsMatch(c.Name.Space, ns) {
				out = append(out, c)
			}
		}
	}
	return out
}

func descendant(e *Element, ns, name string) *Element {
	if e == nil {
		return nil
	}
	for _, c := range e.Children {
		if c.Name.Local == name && nsMatch(c.Name.Space, ns) {
			return c
		}
		if v := descendant(c, ns, name); v != nil {
			return v
		}
	}
	return nil
}

func relAttr(e *Element, name string) string {
	if e != nil {
		for _, a := range e.Attr {
			if a.Name.Local == name && nsMatch(a.Name.Space, rNS) {
				return a.Value
			}
		}
	}
	return ""
}

func stableID(prefix, value string) string {
	s := sha256.Sum256([]byte(value))
	return prefix + "-" + hex.EncodeToString(s[:12])
}

func OpenPresentation(ctx context.Context, data []byte, filename string) (*Presentation, error) {
	filename = path.Base(strings.ReplaceAll(filename, "\\", "/"))
	if strings.ToLower(path.Ext(filename)) != ".pptx" {
		return nil, fmt.Errorf("IMPORT_FORMAT: 请选择 .pptx；旧 .ppt 请先转换为 PPTX")
	}
	files, err := readPackage(ctx, data, true)
	if err != nil {
		return nil, err
	}
	if strings.Contains(strings.ToLower(string(files["[Content_Types].xml"])), "macroenabled") {
		return nil, fmt.Errorf("PPTX_ACTIVE_CONTENT_DENIED: 不接受宏格式")
	}
	p := &Presentation{ctx: ctx, files: files, trees: map[string]*Element{}, rels: map[string]map[string]relationship{}}
	p.root, err = p.tree("ppt/presentation.xml")
	if err != nil {
		return nil, err
	}
	root := child(p.root, pNS, "presentation")
	if root == nil {
		return nil, fmt.Errorf("PPTX_INVALID: 缺少演示文稿根节点")
	}
	size := child(root, pNS, "sldSz")
	cx, cy := number(size.attr("cx")), number(size.attr("cy"))
	if cx <= 0 || cy <= 0 || math.IsInf(cx+cy, 0) || math.IsNaN(cx+cy) {
		return nil, fmt.Errorf("PPTX_SIZE_INVALID")
	}
	w := 1920.0
	h := math.Round(w * cy / cx)
	if h < 1 || h > 16384 || math.Abs(w/h-cx/cy) > 0.001 {
		return nil, fmt.Errorf("PPTX_SIZE_INVALID: 画布尺寸或比例超出支持范围")
	}
	p.Canvas = domain.Canvas{WidthPx: w, HeightPx: h, WidthIn: cx / 914400, HeightIn: cy / 914400}
	rels, err := p.relationships("ppt/presentation.xml")
	if err != nil {
		return nil, err
	}
	ids := children(child(root, pNS, "sldIdLst"), pNS, "sldId")
	if len(ids) == 0 || len(ids) > 500 {
		return nil, fmt.Errorf("PPTX_SLIDE_LIMIT: 支持1至500页")
	}
	seen := map[string]bool{}
	for _, id := range ids {
		r, ok := rels[relAttr(id, "id")]
		if !ok || r.External || !strings.HasSuffix(r.Type, "/slide") || seen[r.Target] || files[r.Target] == nil {
			return nil, fmt.Errorf("PPTX_SLIDE_MISSING: 页面关系缺失或重复")
		}
		seen[r.Target] = true
		p.slideParts = append(p.slideParts, r.Target)
	}
	s := sha256.Sum256(data)
	p.Report = ImportReport{Version: ImportVersion, Filename: filename, SHA256: hex.EncodeToString(s[:]), TotalPages: len(ids), Pages: []int{}, Issues: []ImportIssue{}, Mappings: []ImportMapping{}, HTMLVisual: "not_checked", NativeVisual: "not_checked", OfficeEditing: "not_checked"}
	// Deterministic diagnostic order even when the ZIP's entry order differs.
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if strings.Contains(strings.ToLower(name), "/embeddings/") {
			p.Report.Add(ImportIssue{Part: name, Code: "EMBEDDED_ATTACHMENT", Kind: "unsupported", Message: "嵌入附件/图表工作簿保留在源文件中，不导入或执行。"})
		}
		if strings.HasSuffix(name, ".rels") {
			t, err := parseXMLContext(ctx, files[name])
			if err != nil {
				return nil, err
			}
			for _, rel := range t.all("Relationship") {
				if strings.EqualFold(rel.attr("TargetMode"), "External") {
					p.Report.Add(ImportIssue{Part: name, ObjectID: rel.attr("Id"), Code: "EXTERNAL_LINK", Kind: "unsupported", Message: "外部链接未访问，链接功能不会进入新文件。"})
				}
			}
		}
	}
	return p, nil
}

func (p *Presentation) SelectPages(selected []int) ([]int, error) {
	if len(selected) == 0 {
		selected = make([]int, len(p.slideParts))
		for i := range selected {
			selected[i] = i + 1
		}
	}
	if len(selected) > 500 {
		return nil, fmt.Errorf("PPTX_PAGE_INVALID")
	}
	seen := map[int]bool{}
	for _, i := range selected {
		if i < 1 || i > len(p.slideParts) || seen[i] {
			return nil, fmt.Errorf("PPTX_PAGE_INVALID: 页码越界或重复")
		}
		seen[i] = true
	}
	selected = append([]int{}, selected...)
	sort.Ints(selected)
	return selected, nil
}

func (p *Presentation) tree(part string) (*Element, error) {
	if t := p.trees[part]; t != nil {
		return t, nil
	}
	b := p.files[part]
	if b == nil {
		return nil, fmt.Errorf("PPTX_PART_MISSING: %s", part)
	}
	t, err := parseXMLContext(p.ctx, b)
	if err == nil {
		p.trees[part] = t
	}
	return t, err
}

func resolvePart(part, target string) (string, error) {
	u, err := url.Parse(target)
	if err != nil || u.IsAbs() || u.Host != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("PPTX_RELATIONSHIP_INVALID")
	}
	target, err = url.PathUnescape(u.EscapedPath())
	if err != nil || strings.ContainsAny(target, "\\:\x00") || target == "" {
		return "", fmt.Errorf("PPTX_RELATIONSHIP_INVALID")
	}
	var resolved string
	if strings.HasPrefix(target, "/") {
		resolved = path.Clean(strings.TrimPrefix(target, "/"))
	} else {
		resolved = path.Clean(path.Join(path.Dir(part), target))
	}
	if resolved == "." || resolved == ".." || strings.HasPrefix(resolved, "../") {
		return "", fmt.Errorf("PPTX_RELATIONSHIP_INVALID")
	}
	return resolved, nil
}

func (p *Presentation) relationships(part string) (map[string]relationship, error) {
	if r, ok := p.rels[part]; ok {
		return r, nil
	}
	r := map[string]relationship{}
	relPart := path.Join(path.Dir(part), "_rels", path.Base(part)+".rels")
	if p.files[relPart] != nil {
		t, err := p.tree(relPart)
		if err != nil {
			return nil, err
		}
		for _, e := range t.all("Relationship") {
			item := relationship{ID: e.attr("Id"), Type: e.attr("Type"), Target: e.attr("Target"), External: strings.EqualFold(e.attr("TargetMode"), "External")}
			if item.ID == "" || r[item.ID].ID != "" {
				return nil, fmt.Errorf("PPTX_RELATIONSHIP_INVALID: 重复关系")
			}
			if !item.External {
				item.Target, err = resolvePart(part, item.Target)
				if err != nil {
					return nil, err
				}
			}
			r[item.ID] = item
		}
	}
	p.rels[part] = r
	return r, nil
}

func (p *Presentation) related(part, kind string) (string, error) {
	rels, err := p.relationships(part)
	if err != nil {
		return "", err
	}
	target := ""
	for _, r := range rels {
		if !r.External && strings.HasSuffix(r.Type, "/"+kind) {
			if target != "" {
				return "", fmt.Errorf("PPTX_RELATIONSHIP_INVALID: 重复%s", kind)
			}
			target = r.Target
		}
	}
	return target, nil
}
