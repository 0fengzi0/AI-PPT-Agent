package imports

import (
	"ai-ppt-agent/internal/domain"
	"ai-ppt-agent/internal/testfixture"
	"context"
	"strings"
	"testing"
)

func TestPresentationPreservesTextImagesTableInheritanceAndGroupCoordinates(t *testing.T) {
	p, err := OpenPresentation(context.Background(), testfixture.Zip(testfixture.PPTXFiles()), "中文原稿.pptx")
	if err != nil {
		t.Fatal(err)
	}
	pages, err := p.SelectPages([]int{2, 1})
	if err != nil || pages[0] != 1 {
		t.Fatal(pages, err)
	}
	first, theme, err := p.ReadPage(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	d := domain.Blank("import")
	d.Canvas = p.Canvas
	d.Theme = theme
	d.Frame = domain.Frame{}
	d.Slides = []domain.Slide{first.Slide}
	d.Assets = first.Assets
	if err = d.Validate(); err != nil {
		t.Fatal(err)
	}
	var title, table, image, groupShape *domain.Node
	for i := range first.Slide.Nodes {
		n := &first.Slide.Nodes[i]
		if n.Role == "title" {
			title = n
		}
		if n.Type == "table" {
			table = n
		}
		if n.Type == "image" {
			image = n
		}
		if len(n.SourceRefs) > 0 && strings.HasSuffix(n.SourceRefs[0], "#7") {
			groupShape = n
		}
	}
	if title == nil || title.Text != "导入原文：中文与数据 123.45%" || title.Box.X != 96 || title.Style.Color != "#245FE5" || !title.Style.Bold {
		t.Fatalf("inherited title lost: %+v", title)
	}
	if table == nil || table.Rows[1][1] != "123.45" || len(table.Columns) != 2 {
		t.Fatalf("table lost: %+v", table)
	}
	if image == nil || len(first.Blobs) != 1 || len(first.Assets) != 1 {
		t.Fatal("image missing")
	}
	if groupShape == nil || groupShape.Box.X != 1152 || groupShape.Box.W != 192 {
		t.Fatalf("group transform wrong: %+v", groupShape)
	}
	if len(first.Slide.Groups) != 2 {
		t.Fatalf("expected shape/text pair and source group: %+v", first.Slide.Groups)
	}
	if len(first.Issues) != 1 || first.Issues[0].Code != "TABLE_BASE_STYLE" {
		t.Fatalf("unexpected basic fixture losses: %+v", first.Issues)
	}
	second, _, err := p.ReadPage(context.Background(), 2)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(objectTexts(second.Slide), "第二页原文") {
		t.Fatal("slide relationship order changed")
	}
	if _, err = p.SelectPages([]int{1, 1}); err == nil {
		t.Fatal("duplicate selection accepted")
	}
}

func objectTexts(s domain.Slide) string {
	text := ""
	for _, n := range s.Nodes {
		text += n.Text
	}
	return text
}

func TestPresentationReportsUnsupportedInsteadOfSilentlyDropping(t *testing.T) {
	f := testfixture.PPTXFiles()
	f["ppt/slides/slide7.xml"] = []byte(strings.Replace(string(f["ppt/slides/slide7.xml"]), "</p:cSld>", `</p:cSld><p:timing/><p:transition/>`, 1))
	f["ppt/slides/slide7.xml"] = []byte(strings.Replace(string(f["ppt/slides/slide7.xml"]), `<a:xfrm><a:off x="457200" y="1371600"`, `<a:xfrm rot="60000"><a:off x="457200" y="1371600"`, 1))
	f["ppt/embeddings/data.xlsx"] = []byte("inert-workbook")
	f["ppt/slides/_rels/slide7.xml.rels"] = []byte(strings.Replace(string(f["ppt/slides/_rels/slide7.xml.rels"]), "</Relationships>", `<Relationship Id="url" Type="`+testfixture.R+`/hyperlink" TargetMode="External" Target="https://example.invalid"/></Relationships>`, 1))
	p, err := OpenPresentation(context.Background(), testfixture.Zip(f), "limitations.pptx")
	if err != nil {
		t.Fatal(err)
	}
	out, _, err := p.ReadPage(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	report := p.Report
	report.Add(out.Issues...)
	codes := map[string]bool{}
	retained := ""
	for _, issue := range report.Issues {
		codes[issue.Code] = true
		retained += issue.Text
	}
	for _, code := range []string{"SOURCE_ANIMATION", "SOURCE_TRANSITION", "GEOMETRY", "EMBEDDED_ATTACHMENT", "EXTERNAL_LINK"} {
		if !codes[code] {
			t.Fatalf("missing diagnostic %s: %+v", code, report.Issues)
		}
	}
	if !report.RequiresConsent || !strings.Contains(retained, "形状内可编辑文字") {
		t.Fatal("loss not surfaced with source text")
	}
}

func TestPresentationRejectsTraversalAndHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := OpenPresentation(ctx, testfixture.Zip(testfixture.PPTXFiles()), "a.pptx"); err == nil {
		t.Fatal("cancelled read continued")
	}
	for _, target := range []string{"../../../escape.xml", "https://example.invalid/x", "..%2f..%2f..%2fx", "..\\x"} {
		if _, err := resolvePart("ppt/slides/slide1.xml", target); err == nil {
			t.Fatalf("accepted %s", target)
		}
	}
	if got, err := resolvePart("ppt/slides/slide1.xml", "/ppt/media/a.png"); err != nil || got != "ppt/media/a.png" {
		t.Fatal(got, err)
	}
}
