package application

import (
	"ai-ppt-agent/internal/domain"
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

func recoveryFixture(t *testing.T) (*Service, domain.Deck, domain.Asset) {
	t.Helper()
	s, e := New(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(s.Close)
	d := domain.Blank("素材恢复测试")
	p, e := s.Store.Create("", d)
	if e != nil {
		t.Fatal(e)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 800, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 800; x++ {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x % 251), uint8(y % 251), 90, 128})
		}
	}
	var b bytes.Buffer
	if e = png.Encode(&b, img); e != nil {
		t.Fatal(e)
	}
	a, e := s.Store.ImportAsset(p.ID, b.Bytes(), "synthetic test card, not generated media")
	if e != nil {
		t.Fatal(e)
	}
	d.Assets = append(d.Assets, a)
	d, e = s.Store.Replace(d.ID, d.Revision, d, "manual", "测试素材")
	if e != nil {
		t.Fatal(e)
	}
	return s, d, a
}

func recoveryRequest(d domain.Deck, a domain.Asset) AssetRecoveryRequest {
	return AssetRecoveryRequest{ProjectID: d.ID, BaseRevision: d.Revision, AssetID: a.ID, SHA256: a.SHA256, SheetSizePx: [2]int{a.WidthPx, a.HeightPx}, Regions: []AssetRegion{{"brush", PixelBox{10, 20, 200, 100}}, {"bowl", PixelBox{300, 200, 100, 100}}}}
}
func TestAssetSheetBatchPixelsAlphaUndoAndProvenance(t *testing.T) {
	s, d, a := recoveryFixture(t)
	r := recoveryRequest(d, a)
	raw, _ := json.Marshal(r)
	response := s.Invoke("Asset.CropSheet", string(raw))
	if response.Error != nil {
		t.Fatal(response.Error)
	}
	out := response.Result.(AssetRecoveryResult)
	if out.Deck == nil || out.Deck.Revision != d.Revision+1 || len(out.Deck.Assets) != 3 || out.ReviewStatus != "unchecked" {
		t.Fatalf("invalid batch: %+v", out)
	}
	for _, entry := range out.Assets {
		b, got, e := s.Store.ReadAsset(d.ID, entry.Asset.ID)
		if e != nil {
			t.Fatal(e)
		}
		img, _, e := image.Decode(bytes.NewReader(b))
		if e != nil {
			t.Fatal(e)
		}
		pixel := color.NRGBAModel.Convert(img.At(0, 0)).(color.NRGBA)
		if pixel.R != uint8(entry.BoxPx[0]%251) || pixel.G != uint8(entry.BoxPx[1]%251) || pixel.A != 128 {
			t.Fatalf("wrong source pixels/alpha: %+v", pixel)
		}
		if !strings.Contains(got.Provenance, a.SHA256) || !strings.Contains(got.Provenance, "boxPx") || entry.SourceSizePx != r.SheetSizePx {
			t.Fatal("provenance missing")
		}
	}
	records, e := s.Store.Records(d.ID, "derived-assets")
	if e != nil || len(records) != 1 {
		t.Fatalf("missing manifest: %v", e)
	}
	undo, e := s.Store.Restore(d.ID, 0, "undo")
	if e != nil || len(undo.Assets) != 1 {
		t.Fatalf("batch undo failed: %v", e)
	}
	redo, e := s.Store.Restore(d.ID, 0, "redo")
	if e != nil || len(redo.Assets) != 3 {
		t.Fatalf("batch redo failed: %v", e)
	}
}

func TestPrepareReferencesBoundedOrderedAndNotCommitted(t *testing.T) {
	s, d, a := recoveryFixture(t)
	r := recoveryRequest(d, a)
	r.Regions[0].BoxPx = PixelBox{0, 0, 700, 300}
	raw, _ := json.Marshal(r)
	response := s.Invoke("Asset.PrepareReferences", string(raw))
	if response.Error != nil {
		t.Fatal(response.Error)
	}
	out := response.Result.(AssetRecoveryResult)
	if out.Deck != nil || out.Assets[0].Key != "brush" || out.Assets[1].Key != "bowl" {
		t.Fatal("order or staging violated")
	}
	for _, entry := range out.Assets {
		if entry.Asset.WidthPx*entry.Asset.HeightPx > 40_000 {
			t.Fatal("upload area exceeded")
		}
	}
	if out.Assets[1].Asset.WidthPx != 100 || out.Assets[1].Asset.HeightPx != 100 {
		t.Fatal("small input was resized")
	}
	current, e := s.Store.Snapshot(d.ID, 0)
	if e != nil || current.Revision != d.Revision || len(current.Assets) != 1 {
		t.Fatal("preparation modified Scene")
	}
}

func TestAssetRecoveryRejectsInvalidBatchBeforeWrites(t *testing.T) {
	s, d, a := recoveryFixture(t)
	cases := []struct {
		name   string
		mode   string
		mutate func(*AssetRecoveryRequest)
	}{
		{"overlap", "crops", func(r *AssetRecoveryRequest) { r.Regions[1].BoxPx = PixelBox{20, 30, 20, 20} }},
		{"edge", "crops", func(r *AssetRecoveryRequest) { r.Regions[1].BoxPx = PixelBox{799, 0, 2, 20} }},
		{"negative", "crops", func(r *AssetRecoveryRequest) { r.Regions[1].BoxPx[0] = -1 }},
		{"duplicate", "crops", func(r *AssetRecoveryRequest) { r.Regions[1].Key = r.Regions[0].Key }},
		{"path", "crops", func(r *AssetRecoveryRequest) { r.Regions[1].Key = "../private" }},
		{"size", "crops", func(r *AssetRecoveryRequest) { r.SheetSizePx[0]-- }},
		{"sha", "crops", func(r *AssetRecoveryRequest) { r.SHA256 = "wrong" }},
		{"stale", "crops", func(r *AssetRecoveryRequest) { r.BaseRevision-- }},
		{"limit", "references", func(r *AssetRecoveryRequest) { r.Regions = append(r.Regions, r.Regions[0], r.Regions[0], r.Regions[0]) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := recoveryRequest(d, a)
			tc.mutate(&r)
			raw, _ := json.Marshal(r)
			if _, e := s.recoverAssets(raw, tc.mode); e == nil {
				t.Fatal("invalid batch accepted")
			}
			current, _ := s.Store.Snapshot(d.ID, 0)
			if current.Revision != d.Revision || len(current.Assets) != 1 {
				t.Fatal("partial Scene update")
			}
			records, _ := s.Store.Records(d.ID, "derived-assets")
			if len(records) != 0 {
				t.Fatal("invalid batch wrote manifest")
			}
		})
	}
}

func TestReferenceDownsamplePreservesColorAndAlpha(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 400, 400))
	drawColor := color.NRGBA{R: 160, G: 80, B: 40, A: 128}
	for y := 0; y < 400; y++ {
		for x := 0; x < 400; x++ {
			src.SetNRGBA(x, y, drawColor)
		}
	}
	got := shrinkReference(src, 40_000)
	if got.Bounds().Dx() != 200 || got.Bounds().Dy() != 200 {
		t.Fatal("unexpected resize")
	}
	pixel := got.NRGBAAt(50, 50)
	if pixel != drawColor {
		t.Fatalf("alpha/color changed: %v", pixel)
	}
}
