package application

import (
	"ai-ppt-agent/internal/domain"
	"ai-ppt-agent/schemas"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"regexp"
)

// PixelBox uses source pixels: x, y, width, height, with exclusive right/bottom.
type PixelBox [4]int

func (b *PixelBox) UnmarshalJSON(raw []byte) error {
	var values []int
	if err := json.Unmarshal(raw, &values); err != nil {
		return err
	}
	if len(values) != 4 {
		return fmt.Errorf("ASSET_REGION_BOUNDS: boxPx 必须为4个整数")
	}
	copy(b[:], values)
	return nil
}

type AssetRegion struct {
	Key   string   `json:"key"`
	BoxPx PixelBox `json:"boxPx"`
}
type AssetRecoveryRequest struct {
	ProjectID    string        `json:"projectId"`
	BaseRevision int           `json:"baseRevision"`
	AssetID      string        `json:"assetId"`
	SHA256       string        `json:"sha256"`
	SheetSizePx  [2]int        `json:"sheetSizePx"`
	Regions      []AssetRegion `json:"regions"`
}
type DerivedAsset struct {
	Key           string       `json:"key"`
	SourceAssetID string       `json:"sourceAssetId"`
	SourceSHA256  string       `json:"sourceSHA256"`
	SourceSizePx  [2]int       `json:"sourceSizePx"`
	BoxPx         PixelBox     `json:"boxPx"`
	Asset         domain.Asset `json:"asset"`
}
type AssetRecoveryResult struct {
	ID           string         `json:"id"`
	Mode         string         `json:"mode"`
	BaseRevision int            `json:"baseRevision"`
	Assets       []DerivedAsset `json:"assets"`
	ReviewStatus string         `json:"reviewStatus"`
	Deck         *domain.Deck   `json:"deck,omitempty"`
}

var regionKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

func validateAssetRegions(r AssetRecoveryRequest, mode string, width, height int) error {
	limit := 16
	if mode == "references" {
		limit = 4
	}
	if len(r.Regions) < 1 || len(r.Regions) > limit {
		return fmt.Errorf("ASSET_REGIONS_INVALID: 请选择1至%d个区域", limit)
	}
	if r.SheetSizePx != [2]int{width, height} {
		return fmt.Errorf("ASSET_SIZE_MISMATCH: 必须使用实际图片像素尺寸")
	}
	seen := map[string]bool{}
	for i, v := range r.Regions {
		if !regionKey.MatchString(v.Key) || seen[v.Key] {
			return fmt.Errorf("ASSET_REGION_KEY_INVALID: 区域标识须唯一")
		}
		seen[v.Key] = true
		b := v.BoxPx
		if b[0] < 0 || b[1] < 0 || b[2] < 1 || b[3] < 1 || b[0] > width || b[1] > height || b[2] > width-b[0] || b[3] > height-b[1] {
			return fmt.Errorf("ASSET_REGION_BOUNDS: %s", v.Key)
		}
		if mode == "crops" {
			for _, old := range r.Regions[:i] {
				a := old.BoxPx
				if b[0] < a[0]+a[2] && a[0] < b[0]+b[2] && b[1] < a[1]+a[3] && a[1] < b[1]+b[3] {
					return fmt.Errorf("ASSET_REGION_OVERLAP: %s / %s", old.Key, v.Key)
				}
			}
		}
	}
	return nil
}

// Local image processing only. No provider request, background removal or OCR.
// Reference images remain staged; confirmed sheet crops enter one undoable revision.
func (s *Service) recoverAssets(raw []byte, mode string) (AssetRecoveryResult, error) {
	var r AssetRecoveryRequest
	var out AssetRecoveryResult
	if err := schemas.ValidateAssetRecovery(raw); err != nil {
		return out, err
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return out, err
	}
	d, err := s.Store.Snapshot(r.ProjectID, 0)
	if err != nil {
		return out, err
	}
	if d.Revision != r.BaseRevision {
		return out, fmt.Errorf("REVISION_CONFLICT: 页面已变更")
	}
	data, source, err := s.Store.ReadAsset(r.ProjectID, r.AssetID)
	if err != nil {
		return out, err
	}
	if r.SHA256 == "" || source.SHA256 != r.SHA256 {
		return out, fmt.Errorf("ASSET_HASH_MISMATCH")
	}
	if err = validateAssetRegions(r, mode, source.WidthPx, source.HeightPx); err != nil {
		return out, err
	}
	// Bound decoded memory, including highly compressed images.
	if int64(source.WidthPx)*int64(source.HeightPx) > 32_000_000 {
		return out, fmt.Errorf("ASSET_TOO_LARGE: 本地处理最多3200万像素")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return out, err
	}
	out = AssetRecoveryResult{ID: "derived-" + hash([]any{mode, r})[:24], Mode: mode, BaseRevision: r.BaseRevision, Assets: []DerivedAsset{}, ReviewStatus: "unchecked"}
	// Validate and encode the complete batch before registering any outputs.
	encoded := make([][]byte, len(r.Regions))
	for i, v := range r.Regions {
		b := v.BoxPx
		crop := image.NewNRGBA(image.Rect(0, 0, b[2], b[3]))
		draw.Draw(crop, crop.Bounds(), img, image.Pt(b[0], b[1]), draw.Src)
		if mode == "references" {
			crop = shrinkReference(crop, 40_000)
		}
		var buffer bytes.Buffer
		if err = png.Encode(&buffer, crop); err != nil {
			return out, err
		}
		encoded[i] = buffer.Bytes()
	}
	for i, v := range r.Regions {
		provenance := asJSON(map[string]any{"kind": mode, "key": v.Key, "sourceAssetId": source.ID, "sourceSHA256": source.SHA256, "sourceSizePx": [2]int{source.WidthPx, source.HeightPx}, "boxPx": v.BoxPx, "visualReview": "unchecked"})
		a, e := s.Store.ImportAsset(r.ProjectID, encoded[i], provenance)
		if e != nil {
			return out, e
		}
		out.Assets = append(out.Assets, DerivedAsset{v.Key, source.ID, source.SHA256, [2]int{source.WidthPx, source.HeightPx}, v.BoxPx, a})
		if mode == "crops" {
			found := false
			for _, old := range d.Assets {
				if old.ID == a.ID {
					found = true
					break
				}
			}
			if !found {
				d.Assets = append(d.Assets, a)
			}
		}
	}
	// This record describes staged files, never claims a successful Scene commit.
	if err = s.Store.PutRecord(r.ProjectID, "derived-assets", out.ID, out); err != nil {
		return out, err
	}
	if mode == "crops" {
		next, e := s.Store.Replace(r.ProjectID, r.BaseRevision, d, "manual", "登记素材卡裁片 "+out.ID)
		if e != nil {
			return out, e
		}
		out.Deck = &next
	}
	return out, nil
}

// Area averaging preserves premultiplied colors and alpha; never enlarge inputs.
func shrinkReference(src *image.NRGBA, maxPixels int) *image.NRGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if w*h <= maxPixels {
		return src
	}
	scale := math.Sqrt(float64(maxPixels) / float64(w*h))
	nw, nh := max(1, int(float64(w)*scale)), max(1, int(float64(h)*scale))
	// Extremely narrow inputs need a second bound after clamping one dimension.
	if nw*nh > maxPixels {
		if nw > nh {
			nw = maxPixels / nh
		} else {
			nh = maxPixels / nw
		}
	}
	dst := image.NewNRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		for x := 0; x < nw; x++ {
			x0, x1 := float64(x*w)/float64(nw), float64((x+1)*w)/float64(nw)
			y0, y1 := float64(y*h)/float64(nh), float64((y+1)*h)/float64(nh)
			var sums [4]float64
			var weight float64
			for sy := int(y0); sy < int(math.Ceil(y1)); sy++ {
				for sx := int(x0); sx < int(math.Ceil(x1)); sx++ {
					q := (math.Min(x1, float64(sx+1)) - math.Max(x0, float64(sx))) * (math.Min(y1, float64(sy+1)) - math.Max(y0, float64(sy)))
					rr, gg, bb, aa := src.At(sx, sy).RGBA()
					vals := [4]uint32{rr, gg, bb, aa}
					for k, v := range vals {
						sums[k] += float64(v) * q
					}
					weight += q
				}
			}
			idx := dst.PixOffset(x, y)
			if sums[3] > 0 {
				for k := 0; k < 3; k++ {
					dst.Pix[idx+k] = uint8(math.Round(math.Min(255, sums[k]*255/sums[3])))
				}
			}
			dst.Pix[idx+3] = uint8(math.Round(sums[3] / weight / 257))
		}
	}
	return dst
}
