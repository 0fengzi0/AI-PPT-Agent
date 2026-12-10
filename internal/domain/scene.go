package domain

import (
	"ai-ppt-agent/schemas"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
)

type Canvas struct {
	WidthPx  float64 `json:"widthPx"`
	HeightPx float64 `json:"heightPx"`
	WidthIn  float64 `json:"widthIn"`
	HeightIn float64 `json:"heightIn"`
}
type Theme struct {
	ID          string   `json:"id"`
	Revision    int      `json:"revision"`
	Name        string   `json:"name"`
	BodyFont    string   `json:"bodyFont"`
	DisplayFont string   `json:"displayFont"`
	Colors      []string `json:"colors"`
}
type Frame struct {
	HeaderHeightPx float64 `json:"headerHeightPx"`
	FooterHeightPx float64 `json:"footerHeightPx"`
	HeaderText     string  `json:"headerText,omitempty"`
	FooterText     string  `json:"footerText,omitempty"`
	ShowPageNumber bool    `json:"showPageNumber"`
}
type Box struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}
type Style struct {
	FontFamily    string    `json:"fontFamily,omitempty"`
	FontSizePt    float64   `json:"fontSizePt,omitempty"`
	Color         string    `json:"color,omitempty"`
	Bold          bool      `json:"bold,omitempty"`
	Italic        bool      `json:"italic,omitempty"`
	Align         string    `json:"align,omitempty"`
	VerticalAlign string    `json:"verticalAlign,omitempty"`
	PaddingPx     []float64 `json:"paddingPx,omitempty"`
	LineHeight    float64   `json:"lineHeight,omitempty"`
	TextColor     string    `json:"textColor,omitempty"`
	HeaderFill    string    `json:"headerFill,omitempty"`
	BodyFill      string    `json:"bodyFill,omitempty"`
	BorderColor   string    `json:"borderColor,omitempty"`
	CellPaddingPx float64   `json:"cellPaddingPx,omitempty"`
	ShowLegend    bool      `json:"showLegend,omitempty"`
}
type Series struct {
	Name   string    `json:"name"`
	Values []float64 `json:"values"`
	Color  string    `json:"color"`
}
type Node struct {
	ID             string     `json:"id"`
	Type           string     `json:"type"`
	Role           string     `json:"role"`
	Box            Box        `json:"box"`
	Z              int        `json:"z"`
	SourceRefs     []string   `json:"sourceRefs,omitempty"`
	Text           string     `json:"text,omitempty"`
	Style          *Style     `json:"style,omitempty"`
	Shape          string     `json:"shape,omitempty"`
	Fill           string     `json:"fill,omitempty"`
	StrokeColor    string     `json:"strokeColor,omitempty"`
	StrokeWidthPt  float64    `json:"strokeWidthPt,omitempty"`
	CornerRadiusPx float64    `json:"cornerRadiusPx,omitempty"`
	AssetID        string     `json:"assetId,omitempty"`
	Fit            string     `json:"fit,omitempty"`
	Alt            string     `json:"alt,omitempty"`
	Crop           *Box       `json:"crop,omitempty"`
	Columns        []float64  `json:"columns,omitempty"`
	Rows           [][]string `json:"rows,omitempty"`
	ChartType      string     `json:"chartType,omitempty"`
	Categories     []string   `json:"categories,omitempty"`
	Series         []Series   `json:"series,omitempty"`
}
type Asset struct {
	ID         string `json:"id"`
	Path       string `json:"path"`
	Mime       string `json:"mime"`
	SHA256     string `json:"sha256"`
	WidthPx    int    `json:"widthPx"`
	HeightPx   int    `json:"heightPx"`
	Provenance string `json:"provenance,omitempty"`
}
type Slide struct {
	ID                    string      `json:"id"`
	Revision              int         `json:"revision"`
	Title                 string      `json:"title"`
	Background            string      `json:"background"`
	ReferenceImageAssetID string      `json:"referenceImageAssetId,omitempty"`
	ReferenceRegion       *Box        `json:"referenceRegion,omitempty"`
	Notes                 []string    `json:"notes,omitempty"`
	Nodes                 []Node      `json:"nodes"`
	Groups                []NodeGroup `json:"groups,omitempty"`
	Animations            []Animation `json:"animations,omitempty"`
	Transition            *Transition `json:"transition,omitempty"`
}
type Deck struct {
	SchemaVersion string  `json:"schemaVersion"`
	ID            string  `json:"id"`
	Revision      int     `json:"revision"`
	Title         string  `json:"title"`
	Canvas        Canvas  `json:"canvas"`
	Theme         Theme   `json:"theme"`
	Frame         Frame   `json:"frame"`
	Assets        []Asset `json:"assets"`
	Slides        []Slide `json:"slides"`
}
type Problem struct {
	Code     string `json:"code"`
	Message  string `json:"message"`
	SlideID  string `json:"slideId,omitempty"`
	NodeID   string `json:"nodeId,omitempty"`
	Severity string `json:"severity"`
}

func ID(prefix string) string {
	b := make([]byte, 10)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return prefix + "-" + hex.EncodeToString(b)
}
func Clone[T any](v T) T { b, _ := json.Marshal(v); var c T; _ = json.Unmarshal(b, &c); return c }

var validID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,95}$`)
var validColor = regexp.MustCompile(`^#[a-fA-F0-9]{6}$`)
var validAsset = regexp.MustCompile(`^assets/sha256/[a-f0-9]{64}[.](png|jpg|jpeg|webp)$`)

func positive(v float64) bool  { return v > 0 && !math.IsNaN(v) && !math.IsInf(v, 0) }
func ValidColor(v string) bool { return validColor.MatchString(v) }
func (d Deck) Validate() error {
	if e := schemas.ValidateValue(d); e != nil {
		return e
	}
	fail := func(s string) error { return fmt.Errorf("SCHEMA_INVALID: %s", s) }
	if !one(d.SchemaVersion, "0.1.0", "0.2.0", SceneVersion) || !validID.MatchString(d.ID) || d.Revision < 1 || strings.TrimSpace(d.Title) == "" {
		return fail("项目元数据无效")
	}
	c := d.Canvas
	if !positive(c.WidthPx) || !positive(c.HeightPx) || !positive(c.WidthIn) || !positive(c.HeightIn) || math.Abs(c.WidthPx/c.HeightPx-c.WidthIn/c.HeightIn) > 0.001 {
		return fail("画布比例无效")
	}
	if c.WidthPx > 16384 || c.HeightPx > 16384 || len(d.Slides) == 0 || len(d.Slides) > 500 {
		return fail("页面数量或画布超出范围")
	}
	if !validID.MatchString(d.Theme.ID) || d.Theme.Revision < 1 || d.Theme.BodyFont == "" || d.Theme.DisplayFont == "" || len(d.Theme.Colors) == 0 {
		return fail("主题无效")
	}
	for _, col := range d.Theme.Colors {
		if !ValidColor(col) {
			return fail("主题颜色无效")
		}
	}
	f := d.Frame
	if f.HeaderHeightPx < 0 || f.FooterHeightPx < 0 || f.HeaderHeightPx+f.FooterHeightPx >= c.HeightPx {
		return fail("页眉页脚无效")
	}
	assets := map[string]bool{}
	for _, a := range d.Assets {
		if assets[a.ID] || !validID.MatchString(a.ID) || !validAsset.MatchString(a.Path) || !strings.Contains(a.Path, a.SHA256) || len(a.SHA256) != 64 || a.WidthPx < 1 || a.HeightPx < 1 {
			return fail("素材无效")
		}
		assets[a.ID] = true
	}
	slides := map[string]bool{}
	for _, s := range d.Slides {
		if slides[s.ID] || !validID.MatchString(s.ID) || s.Revision < 1 || !ValidColor(s.Background) {
			return fail("页面元数据无效")
		}
		slides[s.ID] = true
		if s.ReferenceImageAssetID != "" && !assets[s.ReferenceImageAssetID] {
			return fail("参考图不存在")
		}
		nodes := map[string]bool{}
		for _, n := range s.Nodes {
			if nodes[n.ID] || !validID.MatchString(n.ID) || n.Role == "" {
				return fail("节点标识无效")
			}
			nodes[n.ID] = true
			b := n.Box
			if !positive(b.W) || !positive(b.H) || b.X < 0 || b.Y < f.HeaderHeightPx || b.X+b.W > c.WidthPx+0.01 || b.Y+b.H > c.HeightPx-f.FooterHeightPx+0.01 {
				return fail("节点越界: " + n.ID)
			}
			switch n.Type {
			case "text":
				if n.Style == nil || !positive(n.Style.FontSizePt) || n.Style.FontFamily == "" || !ValidColor(n.Style.Color) || len(n.Style.PaddingPx) != 4 {
					return fail("文字样式无效: " + n.ID)
				}
				if !one(n.Style.Align, "left", "center", "right") || !one(n.Style.VerticalAlign, "top", "middle", "bottom") {
					return fail("对齐无效")
				}
			case "shape":
				if !one(n.Shape, "rect", "roundRect", "ellipse") || !ValidColor(n.Fill) || !ValidColor(n.StrokeColor) || n.StrokeWidthPt < 0 {
					return fail("形状无效")
				}
			case "image":
				if !assets[n.AssetID] || !one(n.Fit, "contain", "cover") {
					return fail("图片引用无效")
				}
				if n.Crop != nil {
					r := n.Crop
					if r.X < 0 || r.Y < 0 || !positive(r.W) || !positive(r.H) || r.X+r.W > 1.00001 || r.Y+r.H > 1.00001 {
						return fail("裁切无效")
					}
				}
			case "table":
				if n.Style == nil || len(n.Columns) == 0 || len(n.Rows) == 0 {
					return fail("表格无效")
				}
				sum := 0.0
				for _, v := range n.Columns {
					if !positive(v) {
						return fail("列宽无效")
					}
					sum += v
				}
				if math.Abs(sum-b.W) > .1 {
					return fail("列宽总和无效")
				}
				for _, r := range n.Rows {
					if len(r) != len(n.Columns) {
						return fail("表格列数不一致")
					}
				}
			case "chart":
				if !one(n.ChartType, "column", "line") || n.Style == nil || len(n.Series) == 0 || len(n.Categories) == 0 {
					return fail("图表无效")
				}
				for _, r := range n.Series {
					if len(r.Values) != len(n.Categories) || !ValidColor(r.Color) {
						return fail("图表数据不一致")
					}
				}
			default:
				return fail("不支持节点类型")
			}
		}
		if err := validateGroups(s, nodes); err != nil {
			return err
		}
		if err := validateAnimations(s, nodes); err != nil {
			return err
		}
	}
	return nil
}
func one(v string, values ...string) bool {
	for _, x := range values {
		if v == x {
			return true
		}
	}
	return false
}
func Blank(title string) Deck {
	return Deck{SchemaVersion: SceneVersion, ID: ID("deck"), Revision: 1, Title: title, Canvas: Canvas{1920, 1080, 13.333333333333334, 7.5}, Theme: Theme{ID("theme"), 1, "简约商务", "Microsoft YaHei", "Microsoft YaHei", []string{"#172033", "#245FE5", "#F4F6FA", "#FFFFFF"}}, Frame: Frame{FooterHeightPx: 64, ShowPageNumber: true}, Assets: []Asset{}, Slides: []Slide{{ID: ID("slide"), Revision: 1, Title: "新页面", Background: "#FFFFFF", Nodes: []Node{TextNode("新页面", "title", Box{120, 120, 1680, 180}, 36, "#172033")}}}}
}
func TextNode(text, role string, box Box, size float64, color string) Node {
	return Node{ID: ID("node"), Type: "text", Role: role, Box: box, Z: 10, Text: text, Style: &Style{FontFamily: "Microsoft YaHei", FontSizePt: size, Color: color, Bold: role == "title", Align: "left", VerticalAlign: "top", PaddingPx: []float64{0, 0, 0, 0}, LineHeight: 1.25}}
}
