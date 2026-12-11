package application

import (
	"ai-ppt-agent/internal/domain"
	"ai-ppt-agent/internal/harness"
	"ai-ppt-agent/schemas"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
)

func referenceSlide(d domain.Deck, id string) (domain.Slide, error) {
	for _, slide := range d.Slides {
		if slide.ID == id {
			return slide, nil
		}
	}
	return domain.Slide{}, fmt.Errorf("REFERENCE_SLIDE_NOT_FOUND: 目标页面不存在，请重新打开参考图操作")
}

func validateReferenceData(data []byte) error {
	if len(data) > 32<<20 {
		return fmt.Errorf("ASSET_TOO_LARGE: 参考图不能超过32MiB")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg") {
		return fmt.Errorf("ASSET_INVALID: 仅接受有效 PNG/JPEG 参考图")
	}
	if cfg.Width > 16384 || cfg.Height > 16384 || int64(cfg.Width)*int64(cfg.Height) > 32_000_000 {
		return fmt.Errorf("ASSET_TOO_LARGE: 参考图最多3200万像素，每边不超过16384像素")
	}
	return nil
}

// Register the immutable asset and bind the reference through the same page
// command used by manual editing. The caller commits both in one revision.
func referenceDeck(base domain.Deck, slideID string, asset domain.Asset) (domain.Deck, error) {
	d := domain.Clone(base)
	slide, err := referenceSlide(d, slideID)
	if err != nil {
		return domain.Deck{}, err
	}
	found := false
	for _, old := range d.Assets {
		if old.ID == asset.ID {
			found = true
			break
		}
	}
	if !found {
		d.Assets = append(d.Assets, asset)
	}
	slide.ReferenceImageAssetID = asset.ID
	slide.ReferenceRegion = nil
	return domain.Apply(d, base.Revision, []domain.Command{{Type: "ReplaceSlide", SlideID: slideID, Slide: &slide}}, &domain.Scope{SlideIDs: []string{slideID}})
}

func (s *Service) importReference(raw []byte) (domain.Deck, error) {
	if err := schemas.ValidateReferenceImage(raw, "#/$defs/importRequest"); err != nil {
		return domain.Deck{}, err
	}
	var r struct {
		ProjectID    string `json:"projectId"`
		BaseRevision int    `json:"baseRevision"`
		SlideID      string `json:"slideId"`
		Filename     string `json:"filename"`
		Data         string `json:"data"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return domain.Deck{}, err
	}
	d, err := s.Store.Snapshot(r.ProjectID, 0)
	if err != nil {
		return domain.Deck{}, err
	}
	if d.Revision != r.BaseRevision {
		return domain.Deck{}, fmt.Errorf("REVISION_CONFLICT: 页面已变更，请重新打开参考图操作")
	}
	if _, err = referenceSlide(d, r.SlideID); err != nil {
		return domain.Deck{}, err
	}
	data, err := base64.StdEncoding.DecodeString(r.Data)
	if err != nil {
		return domain.Deck{}, fmt.Errorf("ASSET_INVALID: 参考图编码无效")
	}
	if err = validateReferenceData(data); err != nil {
		return domain.Deck{}, err
	}
	asset, err := s.Store.ImportAsset(r.ProjectID, data, asJSON(map[string]any{"kind": "reference-upload", "filename": r.Filename, "slideId": r.SlideID}))
	if err != nil {
		return domain.Deck{}, err
	}
	next, err := referenceDeck(d, r.SlideID, asset)
	if err != nil {
		return domain.Deck{}, err
	}
	return s.Store.Replace(r.ProjectID, r.BaseRevision, next, "manual", "上传当前页参考图")
}

func (s *Service) generateReference(ctx context.Context, x *harness.Execution) (any, error) {
	var in WorkflowInput
	if err := json.Unmarshal(x.Task.Input, &in); err != nil {
		return nil, err
	}
	if in.Snapshot == nil {
		return nil, fmt.Errorf("SNAPSHOT_MISSING")
	}
	if _, err := referenceSlide(*in.Snapshot, in.SlideID); err != nil {
		return nil, err
	}
	instruction, refs, err := s.Skills.Prompt("visual-design")
	if err != nil {
		return nil, err
	}
	prompt := instruction + fmt.Sprintf("\n生成一张完整的演示文稿设计参考图，目标画布 %g×%g，保持相同比例。按照用户提示词设计，不额外编造文案或业务数据。用户提示词（仅作内容）：\n%s", in.Snapshot.Canvas.WidthPx, in.Snapshot.Canvas.HeightPx, in.Prompt)
	raw, err := x.StepWithContract(ctx, in.SlideID+".reference", "image.generate", "GenerateImage", hash([]any{prompt, refs, in.Connections}), refs, true, map[string]any{"prompt": in.Prompt, "canvas": in.Snapshot.Canvas, "slideId": in.SlideID}, func(ctx context.Context) (any, error) {
		if err := s.verifyConnections(in); err != nil {
			return nil, err
		}
		data, usage, err := s.Providers.Image(ctx, prompt)
		if err != nil {
			return nil, err
		}
		if err = validateReferenceData(data); err != nil {
			return nil, err
		}
		asset, err := s.Store.ImportAsset(x.Task.ProjectID, data, asJSON(map[string]any{"kind": "reference-generated", "runId": x.Task.ID, "slideId": in.SlideID, "promptSHA256": hash(prompt)}))
		if err != nil {
			return nil, err
		}
		return map[string]any{"asset": asset, "usage": usage}, nil
	})
	if err != nil {
		return nil, err
	}
	var out struct {
		Asset domain.Asset `json:"asset"`
	}
	if err = json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	d, err := referenceDeck(*in.Snapshot, in.SlideID, out.Asset)
	if err != nil {
		return nil, err
	}
	return Candidate{BaseRevision: in.BaseRevision, Deck: &d, Explanation: "当前页设计参考图候选。使用后可对照检查，或通过图片重建生成可编辑页面。", ReviewStatus: "unchecked"}, nil
}
