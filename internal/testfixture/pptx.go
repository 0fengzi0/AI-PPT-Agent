// Package testfixture builds synthetic, non-sensitive OOXML inputs for tests.
package testfixture

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"sort"
	"strings"
)

const P = "http://schemas.openxmlformats.org/presentationml/2006/main"
const A = "http://schemas.openxmlformats.org/drawingml/2006/main"
const R = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
const Rel = "http://schemas.openxmlformats.org/package/2006/relationships"

func X(body string) string {
	return `xmlns:p="` + P + `" xmlns:a="` + A + `" xmlns:r="` + R + `" ` + body
}
func Relation(id, kind, target string) string {
	return `<Relationship Id="` + id + `" Type="` + R + `/` + kind + `" Target="` + target + `"/>`
}
func Relationships(body string) []byte {
	return []byte(`<Relationships xmlns="` + Rel + `">` + body + `</Relationships>`)
}
func Box(x, y, w, h string) string {
	return `<a:xfrm><a:off x="` + x + `" y="` + y + `"/><a:ext cx="` + w + `" cy="` + h + `"/></a:xfrm>`
}
func Text(value string) string {
	return `<p:txBody><a:bodyPr lIns="0" rIns="0" tIns="0" bIns="0"/><a:lstStyle/><a:p><a:r><a:rPr lang="zh-CN" sz="2400"/><a:t>` + value + `</a:t></a:r></a:p></p:txBody>`
}

func PPTXFiles() map[string][]byte {
	f := map[string][]byte{}
	f["[Content_Types].xml"] = []byte(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="xml" ContentType="application/xml"/></Types>`)
	f["ppt/presentation.xml"] = []byte(`<p:presentation ` + X(`><p:sldSz cx="9144000" cy="5143500"/><p:sldIdLst><p:sldId id="256" r:id="page-first"/><p:sldId id="257" r:id="page-last"/></p:sldIdLst></p:presentation>`))
	f["ppt/_rels/presentation.xml.rels"] = Relationships(Relation("page-first", "slide", "/ppt/slides/slide7.xml") + Relation("page-last", "slide", "slides/slide2.xml"))
	title := `<p:sp><p:nvSpPr><p:cNvPr id="2" name="标题"/><p:cNvSpPr/><p:nvPr><p:ph type="title" idx="1"/></p:nvPr></p:nvSpPr><p:spPr/>` + Text("导入原文：中文与数据 123.45%") + `</p:sp>`
	shape := `<p:sp><p:nvSpPr><p:cNvPr id="3"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr><p:spPr>` + Box("457200", "1371600", "3657600", "914400") + `<a:prstGeom prst="roundRect"/><a:solidFill><a:schemeClr val="accent1"/></a:solidFill><a:ln w="12700"><a:solidFill><a:srgbClr val="336699"/></a:solidFill></a:ln></p:spPr>` + Text("形状内可编辑文字") + `</p:sp>`
	imageNode := `<p:pic><p:nvPicPr><p:cNvPr id="4" descr="精确图片"/><p:cNvPicPr/><p:nvPr/></p:nvPicPr><p:blipFill><a:blip r:embed="img"/><a:stretch><a:fillRect/></a:stretch></p:blipFill><p:spPr>` + Box("5943600", "1371600", "1828800", "914400") + `<a:prstGeom prst="rect"/></p:spPr></p:pic>`
	table := `<p:graphicFrame><p:nvGraphicFramePr><p:cNvPr id="5"/><p:cNvGraphicFramePr/><p:nvPr/></p:nvGraphicFramePr><p:xfrm><a:off x="457200" y="3200400"/><a:ext cx="3657600" cy="914400"/></p:xfrm><a:graphic><a:graphicData><a:tbl><a:tblPr/><a:tblGrid><a:gridCol w="1828800"/><a:gridCol w="1828800"/></a:tblGrid><a:tr h="457200"><a:tc><a:txBody><a:bodyPr/><a:p><a:r><a:t>分类</a:t></a:r></a:p></a:txBody></a:tc><a:tc><a:txBody><a:bodyPr/><a:p><a:r><a:t>数值</a:t></a:r></a:p></a:txBody></a:tc></a:tr><a:tr h="457200"><a:tc><a:txBody><a:bodyPr/><a:p><a:r><a:t>年度</a:t></a:r></a:p></a:txBody></a:tc><a:tc><a:txBody><a:bodyPr/><a:p><a:r><a:t>123.45</a:t></a:r></a:p></a:txBody></a:tc></a:tr></a:tbl></a:graphicData></a:graphic></p:graphicFrame>`
	group := `<p:grpSp><p:nvGrpSpPr><p:cNvPr id="6"/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="5486400" y="3200400"/><a:ext cx="1828800" cy="914400"/><a:chOff x="0" y="0"/><a:chExt cx="914400" cy="457200"/></a:xfrm></p:grpSpPr><p:sp><p:nvSpPr><p:cNvPr id="7"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr><p:spPr>` + Box("0", "0", "457200", "457200") + `<a:prstGeom prst="rect"/><a:solidFill><a:srgbClr val="AABBCC"/></a:solidFill></p:spPr></p:sp><p:sp><p:nvSpPr><p:cNvPr id="8"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr><p:spPr>` + Box("457200", "0", "457200", "457200") + `<a:prstGeom prst="ellipse"/><a:solidFill><a:srgbClr val="DDCCBB"/></a:solidFill></p:spPr></p:sp></p:grpSp>`
	f["ppt/slides/slide7.xml"] = []byte(`<p:sld ` + X(`><p:cSld><p:bg><p:bgPr><a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill></p:bgPr></p:bg><p:spTree>`+title+shape+imageNode+table+group+`</p:spTree></p:cSld></p:sld>`))
	f["ppt/slides/slide2.xml"] = []byte(`<p:sld ` + X(`><p:cSld><p:spTree>`+strings.ReplaceAll(shape, "形状内可编辑文字", "第二页原文")+`</p:spTree></p:cSld></p:sld>`))
	f["ppt/slides/_rels/slide7.xml.rels"] = Relationships(Relation("layout", "slideLayout", "../slideLayouts/slideLayout1.xml") + Relation("img", "image", "../media/sample.png"))
	f["ppt/slides/_rels/slide2.xml.rels"] = Relationships(Relation("layout", "slideLayout", "../slideLayouts/slideLayout1.xml"))
	layoutShape := `<p:sp><p:nvSpPr><p:cNvPr id="12"/><p:cNvSpPr/><p:nvPr><p:ph type="title" idx="1"/></p:nvPr></p:nvSpPr><p:spPr>` + Box("457200", "457200", "8229600", "685800") + `</p:spPr><p:txBody><a:bodyPr/><a:lstStyle/><a:p><a:pPr><a:defRPr sz="3600" b="1"><a:solidFill><a:schemeClr val="accent1"/></a:solidFill></a:defRPr></a:pPr></a:p></p:txBody></p:sp>`
	f["ppt/slideLayouts/slideLayout1.xml"] = []byte(`<p:sldLayout ` + X(`><p:cSld><p:spTree>`+layoutShape+`</p:spTree></p:cSld></p:sldLayout>`))
	f["ppt/slideLayouts/_rels/slideLayout1.xml.rels"] = Relationships(Relation("master", "slideMaster", "../slideMasters/slideMaster1.xml"))
	masterShape := `<p:sp><p:nvSpPr><p:cNvPr id="20"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr><p:spPr>` + Box("0", "0", "9144000", "100000") + `<a:prstGeom prst="rect"/><a:solidFill><a:schemeClr val="accent1"/></a:solidFill></p:spPr></p:sp>`
	f["ppt/slideMasters/slideMaster1.xml"] = []byte(`<p:sldMaster ` + X(`><p:cSld><p:spTree>`+masterShape+`</p:spTree></p:cSld><p:clrMap bg1="lt1" tx1="dk1"/><p:txStyles><p:titleStyle><a:lvl1pPr><a:defRPr sz="3200"/></a:lvl1pPr></p:titleStyle></p:txStyles></p:sldMaster>`))
	f["ppt/slideMasters/_rels/slideMaster1.xml.rels"] = Relationships(Relation("theme", "theme", "../theme/theme1.xml"))
	f["ppt/theme/theme1.xml"] = []byte(`<a:theme xmlns:a="` + A + `"><a:themeElements><a:clrScheme><a:dk1><a:srgbClr val="172033"/></a:dk1><a:lt1><a:srgbClr val="FFFFFF"/></a:lt1><a:accent1><a:srgbClr val="245FE5"/></a:accent1></a:clrScheme><a:fontScheme><a:majorFont><a:ea typeface="Microsoft YaHei"/></a:majorFont><a:minorFont><a:ea typeface="Microsoft YaHei"/></a:minorFont></a:fontScheme></a:themeElements></a:theme>`)
	img := image.NewRGBA(image.Rect(0, 0, 80, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 80; x++ {
			img.Set(x, y, color.RGBA{R: 36, G: 95, B: 229, A: 255})
		}
	}
	var data bytes.Buffer
	_ = png.Encode(&data, img)
	f["ppt/media/sample.png"] = data.Bytes()
	return f
}

func Zip(files map[string][]byte) []byte {
	var data bytes.Buffer
	z := zip.NewWriter(&data)
	keys := []string{}
	for key := range files {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, name := range keys {
		w, _ := z.Create(name)
		_, _ = w.Write(files[name])
	}
	_ = z.Close()
	return data.Bytes()
}
