package imports

import (
	"ai-ppt-agent/internal/testfixture"
	"context"
	"strings"
	"testing"
)

func TestPresentationUsesFallbackOnceAndLocalFillOverridesInheritance(t *testing.T) {
	f := testfixture.PPTXFiles()
	local := `<p:sp><p:nvSpPr><p:cNvPr id="30"/><p:cNvSpPr/><p:nvPr><p:ph type="title" idx="1"/></p:nvPr></p:nvSpPr><p:spPr><a:noFill/></p:spPr>` + testfixture.Text("只有文字") + `</p:sp>`
	f["ppt/slides/slide7.xml"] = []byte(`<p:sld ` + testfixture.X(`xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006"><p:cSld><p:spTree><mc:AlternateContent><mc:Choice Requires="p">`+local+`</mc:Choice><mc:Fallback>`+local+`</mc:Fallback></mc:AlternateContent></p:spTree></p:cSld></p:sld>`))
	f["ppt/slideLayouts/slideLayout1.xml"] = []byte(strings.Replace(string(f["ppt/slideLayouts/slideLayout1.xml"]), "</p:spPr>", `<a:prstGeom prst="rect"/><a:solidFill><a:srgbClr val="FF0000"/></a:solidFill></p:spPr>`, 1))
	p, err := OpenPresentation(context.Background(), testfixture.Zip(f), "fallback.pptx")
	if err != nil {
		t.Fatal(err)
	}
	out, _, err := p.ReadPage(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, n := range out.Slide.Nodes {
		if n.Text == "只有文字" {
			count++
		}
		if strings.HasSuffix(n.SourceRefs[0], "#30") && n.Type == "shape" {
			t.Fatal("local noFill lost")
		}
	}
	if count != 1 {
		t.Fatalf("compatibility branches duplicated: %d", count)
	}
}

func TestMergedTableAndRotatedGroupExposeSourceTextInReport(t *testing.T) {
	f := testfixture.PPTXFiles()
	f["ppt/slides/slide7.xml"] = []byte(strings.Replace(string(f["ppt/slides/slide7.xml"]), `<a:tc>`, `<a:tc gridSpan="2">`, 1))
	f["ppt/slides/slide7.xml"] = []byte(strings.Replace(string(f["ppt/slides/slide7.xml"]), `<p:grpSpPr><a:xfrm>`, `<p:grpSpPr><a:xfrm rot="60000">`, 1))
	p, err := OpenPresentation(context.Background(), testfixture.Zip(f), "unsupported.pptx")
	if err != nil {
		t.Fatal(err)
	}
	out, _, err := p.ReadPage(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range out.Slide.Nodes {
		if n.Type == "table" {
			t.Fatal("merged table imported as regular table")
		}
	}
	codes := map[string]bool{}
	for _, issue := range out.Issues {
		codes[issue.Code] = true
	}
	if !codes["TABLE_MERGED"] || !codes["GROUP_TRANSFORM"] {
		t.Fatal(out.Issues)
	}
}

func TestParagraphAndScriptFontLossPreservesCompleteText(t *testing.T) {
	f := testfixture.PPTXFiles()
	text := `<p:txBody><a:bodyPr wrap="none"/><a:lstStyle/><a:p><a:pPr algn="l"/><a:r><a:rPr><a:latin typeface="Arial"/><a:ea typeface="Microsoft YaHei"/></a:rPr><a:t>完整中文 123.45%</a:t></a:r></a:p><a:p><a:pPr algn="r"/><a:r><a:t>Original second paragraph</a:t></a:r></a:p></p:txBody>`
	shape := `<p:sp><p:nvSpPr><p:cNvPr id="40"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm><a:off x="914400" y="914400"/><a:ext cx="4572000" cy="914400"/></a:xfrm><a:noFill/></p:spPr>` + text + `</p:sp>`
	f["ppt/slides/slide7.xml"] = []byte(`<p:sld ` + testfixture.X(`><p:cSld><p:spTree>`+shape+`</p:spTree></p:cSld></p:sld>`))
	p, err := OpenPresentation(context.Background(), testfixture.Zip(f), "paragraphs.pptx")
	if err != nil {
		t.Fatal(err)
	}
	out, _, err := p.ReadPage(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, node := range out.Slide.Nodes {
		if node.Text == "完整中文 123.45%\nOriginal second paragraph" {
			found = true
			if node.Style.FontFamily != "Microsoft YaHei" || node.Style.Align != "left" {
				t.Fatal("first paragraph style not used", node.Style)
			}
		}
	}
	codes := map[string]bool{}
	for _, issue := range out.Issues {
		codes[issue.Code] = true
	}
	if !found || !codes["RICH_TEXT"] || !codes["MIXED_SCRIPT_FONTS"] || !codes["TEXT_WRAP"] {
		t.Fatal("text or loss diagnostics missing", out)
	}
}

func TestInvisibleLinesDoNotAddStrokesOrFalseLossReports(t *testing.T) {
	f := testfixture.PPTXFiles()
	line := `<a:ln w="12700"><a:solidFill><a:srgbClr val="FF0000"><a:alpha val="0"/></a:srgbClr></a:solidFill></a:ln>`
	shape := func(id, fill, outline, text string) string {
		return `<p:sp><p:nvSpPr><p:cNvPr id="` + id + `"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm><a:off x="914400" y="914400"/><a:ext cx="4572000" cy="914400"/></a:xfrm><a:prstGeom prst="rect"/>` + fill + outline + `</p:spPr>` + testfixture.Text(text) + `</p:sp>`
	}
	f["ppt/slides/slide7.xml"] = []byte(`<p:sld ` + testfixture.X(`><p:cSld><p:spTree>`+
		shape("40", `<a:noFill/>`, `<a:ln/>`, "普通文字框")+
		shape("41", `<a:solidFill><a:srgbClr val="245FE5"/></a:solidFill>`, line, "透明描边")+
		shape("42", `<a:noFill/>`, `<a:ln><a:solidFill><a:srgbClr val="FF0000"/></a:solidFill></a:ln>`, "可见描边")+`</p:spTree></p:cSld></p:sld>`))
	p, err := OpenPresentation(context.Background(), testfixture.Zip(f), "lines.pptx")
	if err != nil {
		t.Fatal(err)
	}
	out, _, err := p.ReadPage(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range out.Slide.Nodes {
		if node.Type == "shape" && strings.HasSuffix(node.SourceRefs[0], "#41") && node.StrokeWidthPt != 0 {
			t.Fatal("transparent line became visible", node)
		}
	}
	visibleLoss := false
	for _, issue := range out.Issues {
		if (issue.ObjectID == "40" || issue.ObjectID == "41") && (issue.Code == "SHAPE_OUTLINE" || issue.Code == "TRANSPARENCY") {
			t.Fatal("invisible line incorrectly reported as lost", issue)
		}
		visibleLoss = visibleLoss || issue.ObjectID == "42" && issue.Code == "SHAPE_OUTLINE"
	}
	if !visibleLoss {
		t.Fatal("visible outline loss not reported", out.Issues)
	}
}
