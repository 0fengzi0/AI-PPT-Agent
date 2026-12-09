package imports

import (
	"ai-ppt-agent/internal/templates"
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func samplePPTX(external bool) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	files := map[string]string{"[Content_Types].xml": `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="xml" ContentType="application/xml"/></Types>`, "ppt/presentation.xml": `<p:presentation xmlns:p="p" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><p:sldSz cx="9144000" cy="5143500"/><p:sldIdLst><p:sldId id="1" r:id="rId1"/></p:sldIdLst></p:presentation>`, "ppt/_rels/presentation.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="slide" Target="slides/slide1.xml"/></Relationships>`, "ppt/slides/slide1.xml": `<p:sld xmlns:p="p" xmlns:a="a"><p:cSld><p:spTree><p:sp><p:nvSpPr><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr><p:spPr><a:xfrm><a:off x="457200" y="457200"/><a:ext cx="8229600" cy="914400"/></a:xfrm></p:spPr><p:txBody><a:p><a:r><a:rPr sz="3200" b="1"/><a:t>旧业务标题</a:t></a:r></a:p></p:txBody></p:sp><p:sp><p:spPr><a:xfrm><a:off x="457200" y="1828800"/><a:ext cx="8229600" cy="2743200"/></a:xfrm></p:spPr><p:txBody><a:p><a:r><a:t>旧客户数字 123</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:sld>`}
	if external {
		files["ppt/slides/_rels/slide1.xml.rels"] = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="r1" Target="https://example.invalid" TargetMode="External"/></Relationships>`
	}
	for name, body := range files {
		w, _ := z.Create(name)
		_, _ = w.Write([]byte(body))
	}
	_ = z.Close()
	return b.Bytes()
}
func TestAnalyzePPTXExtractsSlotsWithoutSourceText(t *testing.T) {
	template, e := AnalyzePPTX(samplePPTX(false), "reference.pptx", []int{1})
	if e != nil {
		t.Fatal(e)
	}
	if len(template.Layouts) != 1 || len(template.Layouts[0].Slots) != 2 {
		t.Fatalf("unexpected extracted layout: %+v", template.Layouts)
	}
	deck, e := template.Instantiate("New course", []templates.Content{{Title: "New title", Body: []string{"New body"}}})
	if e != nil {
		t.Fatal(e)
	}
	for _, n := range deck.Slides[0].Nodes {
		if strings.Contains(n.Text, "旧业务") || strings.Contains(n.Text, "旧客户") {
			t.Fatal("source text leaked into new content")
		}
	}
}
func TestPPTXRejectsExternalRelationships(t *testing.T) {
	if _, e := ReadPackage(samplePPTX(true)); e == nil || !strings.Contains(e.Error(), "EXTERNAL_RELATIONSHIP_DENIED") {
		t.Fatalf("expected external relationship rejection, got %v", e)
	}
}
