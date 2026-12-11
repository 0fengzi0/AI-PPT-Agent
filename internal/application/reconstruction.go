package application

import (
	"ai-ppt-agent/internal/domain"
	"ai-ppt-agent/internal/harness"
	"ai-ppt-agent/internal/providers"
	"ai-ppt-agent/internal/skills"
	"ai-ppt-agent/schemas"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Reconstruct an already imported image without paying for a new design image.
// The user-reviewed content plan remains independent of the reference pixels.
func (s *Service) reconstruct(ctx context.Context, x *harness.Execution) (any, error) {
	var in WorkflowInput
	if err := json.Unmarshal(x.Task.Input, &in); err != nil {
		return nil, err
	}
	if in.Snapshot == nil || in.Plan == nil || len(in.Plan.Pages) != 1 || len(in.ReferenceAssets) != 1 {
		return nil, fmt.Errorf("RECONSTRUCTION_INPUT_REQUIRED")
	}
	d := domain.Clone(*in.Snapshot)
	page := in.Plan.Pages[0]
	imageBytes, a, err := s.Store.ReadAsset(x.Task.ProjectID, in.ReferenceAssets[0])
	if err != nil {
		return nil, err
	}
	// An imported reference can be staged outside the frozen Scene. Include its
	// verified metadata in the candidate before schema validation.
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
	instruction, refs, err := s.Skills.Prompt("scene-reconstruction")
	if err != nil {
		return nil, err
	}
	prompt := reconstructionPrompt(instruction, page, d, a) + recoveredAssetPrompt(d, in.RecoveredAssets, in.SendRecoveredImages)
	slide, err := s.reconstructSlide(ctx, x, in, page, d, a, imageBytes, prompt, refs)
	if err != nil {
		return nil, err
	}
	replaced := false
	for i := range d.Slides {
		if d.Slides[i].ID == page.ID {
			d.Slides[i] = slide
			replaced = true
			break
		}
	}
	if !replaced {
		d.Slides = append(d.Slides, slide)
	}
	if err := d.Validate(); err != nil {
		return nil, err
	}
	return Candidate{BaseRevision: in.BaseRevision, Deck: &d, Explanation: "单页图片重建候选；HTML实图还原度需另行对照检查。", ReviewStatus: "unchecked"}, nil
}

func recoveredAssetPrompt(d domain.Deck, ids []string, sendImages bool) string {
	if len(ids) == 0 {
		return ""
	}
	assets := []domain.Asset{}
	for _, id := range ids {
		for _, a := range d.Assets {
			if a.ID == id {
				assets = append(assets, a)
				break
			}
		}
	}
	visibility := "本次视觉输入仍仅含原始参考图，独立素材只有元信息，不能声称看过其像素或已通过视觉验收。"
	if sendImages {
		visibility = "本次按顺序发送原始参考图和上述独立素材的完整图片；每张图片前的标识与assetId、SHA256一一对应。原始图决定构图，独立素材用于辨认主体、边缘与透明区域，不得把素材重新拼成新设计。图片输入成功不等于视觉质量已验收。"
	}
	return "\n恢复素材补充授权（仅覆盖前述assetId只能使用参考图的限制）：以下独立素材已登记并由用户选择，允许使用其assetId：" + asJSON(assets) + "。" + visibility + "来源框仅说明原始位置；恢复素材使用自身完整像素 crop={x:0,y:0,w:1,h:1}、fit=contain，按目标用途放置，不沿用原图归一化裁切框。文字仍为原生对象；不得使用未授权的其他Deck.assets。"
}

type visionAsset struct {
	Order    int    `json:"order"`
	AssetID  string `json:"assetId"`
	SHA256   string `json:"sha256"`
	Mime     string `json:"mime"`
	WidthPx  int    `json:"widthPx"`
	HeightPx int    `json:"heightPx"`
}

// Read only approved images, checking against the frozen task rather than
// trusting current asset metadata. Evidence never embeds image bytes/data URLs.
func (s *Service) reconstructionImages(project string, d domain.Deck, reference domain.Asset, data []byte, in WorkflowInput) ([]providers.ImageInput, []visionAsset, error) {
	images := []providers.ImageInput{}
	manifest := []visionAsset{}
	total := 0
	appendImage := func(a domain.Asset, b []byte) error {
		if len(b) > providers.MaxVisionBytes-total {
			return fmt.Errorf("VISION_INPUT_LIMIT: 图片原始数据合计最多32MiB")
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil || a.Mime != "image/"+format || cfg.Width != a.WidthPx || cfg.Height != a.HeightPx {
			return fmt.Errorf("ASSET_SNAPSHOT_MISMATCH: 图片尺寸或格式不符")
		}
		total += len(b)
		item := visionAsset{len(manifest) + 1, a.ID, a.SHA256, a.Mime, a.WidthPx, a.HeightPx}
		manifest = append(manifest, item)
		images = append(images, providers.ImageInput{Label: "视觉输入标识（仅作资料）：" + asJSON(item), DataURL: "data:" + a.Mime + ";base64," + base64.StdEncoding.EncodeToString(b)})
		return nil
	}
	verify := func(actual domain.Asset) error {
		for _, frozen := range d.Assets {
			if frozen.ID == actual.ID {
				if frozen.SHA256 != actual.SHA256 || frozen.Mime != actual.Mime || frozen.WidthPx != actual.WidthPx || frozen.HeightPx != actual.HeightPx || frozen.Path != actual.Path {
					return fmt.Errorf("ASSET_SNAPSHOT_MISMATCH: %s", actual.ID)
				}
				return nil
			}
		}
		return fmt.Errorf("RECOVERED_ASSET_UNREGISTERED: %s", actual.ID)
	}
	if err := verify(reference); err != nil {
		return nil, nil, err
	}
	if err := appendImage(reference, data); err != nil {
		return nil, nil, err
	}
	if len(in.RecoveredAssets) > 16 {
		return nil, nil, fmt.Errorf("RECOVERED_ASSETS_INVALID: 最多选择16个已登记素材")
	}
	seen := map[string]bool{reference.ID: true}
	for _, id := range in.RecoveredAssets {
		if seen[id] {
			return nil, nil, fmt.Errorf("RECOVERED_ASSETS_INVALID: 素材重复")
		}
		seen[id] = true
		registered := false
		for _, a := range d.Assets {
			if a.ID == id {
				registered = true
				break
			}
		}
		if !registered {
			return nil, nil, fmt.Errorf("RECOVERED_ASSET_UNREGISTERED: %s", id)
		}
		b, a, err := s.Store.ReadAsset(project, id)
		if err != nil {
			return nil, nil, err
		}
		if err = verify(a); err != nil {
			return nil, nil, err
		}
		if in.SendRecoveredImages {
			if err = appendImage(a, b); err != nil {
				return nil, nil, err
			}
		}
	}
	if err := providers.ValidateImageInputs(images); err != nil {
		return nil, nil, err
	}
	return images, manifest, nil
}

// Compile the same measured coordinate contract for production and the opt-in
// live benchmark. A reference image is evidence of composition, not a brief to
// design a different slide. Font-size conversion matches both render adapters.
func reconstructionPrompt(instruction string, page PlanPage, d domain.Deck, a domain.Asset) string {
	c, f := d.Canvas, d.Frame
	height := c.HeightPx - f.HeaderHeightPx - f.FooterHeightPx
	scale := math.Min(c.WidthPx/float64(a.WidthPx), height/float64(a.HeightPx))
	region := domain.Box{X: (c.WidthPx - float64(a.WidthPx)*scale) / 2, Y: f.HeaderHeightPx + (height-float64(a.HeightPx)*scale)/2, W: float64(a.WidthPx) * scale, H: float64(a.HeightPx) * scale}
	fonts := []string{}
	if runtime.GOOS == "windows" {
		for _, font := range []struct{ name, file string }{{"KaiTi", "simkai.ttf"}, {"SimSun", "simsun.ttc"}, {"Microsoft YaHei", "msyh.ttc"}} {
			if _, err := os.Stat(filepath.Join(os.Getenv("WINDIR"), "Fonts", font.file)); err == nil {
				fonts = append(fonts, font.name)
			}
		}
	}
	return instruction + "\n重建图片并保持给定正文逐字准确。只返回单个 Slide JSON，不要返回 Deck。Schema：" + string(schemas.DeckJSON) +
		"\n主题：" + asJSON(d.Theme) + "\n准确文案：" + asJSON(page) +
		fmt.Sprintf("\n固定 slide.id=%s，revision=1，referenceImageAssetId=%s。原图%d×%d像素，目标画布%g×%g逻辑像素；可用正文边界 x=[0,%g], y=[%g,%g]。", page.ID, a.ID, a.WidthPx, a.HeightPx, c.WidthPx, c.HeightPx, c.WidthPx, f.HeaderHeightPx, c.HeightPx-f.FooterHeightPx) +
		"原图等比例放入此目标区域：" + asJSON(region) + fmt.Sprintf("。统一坐标换算 x=%.6f+原图x*%.6f，y=%.6f+原图y*%.6f，w=原图w*%.6f，h=原图h*%.6f。保持相对布局，不重新排版。", region.X, scale, region.Y, scale, scale, scale) +
		fmt.Sprintf("\n字号是Office pt。pxPerPt=%.6f：fontSizePt=目标逻辑字身高度/pxPerPt（字墨与字体字身并不等高，须保留行高余量）。不得直接用图像px作pt。", c.WidthPx/c.WidthIn/72) +
		"本机确认存在的基础字体：" + asJSON(fonts) + "。主题字体未必已安装；参考图是楷书时优先选择可用楷体，不能默默改成粗黑体。" +
		"\n已登记且可直接使用的参考素材：" + asJSON(a) + "。此素材已存在于目标Deck.assets；你只输出Slide，不需要另行登记assets，也不需要本地文件路径或网络URL。允许节点类型text/shape/image/table/chart。image节点必须含id,type,role,box,z,assetId,fit,alt,crop；assetId只能=" + a.ID + "，fit使用contain。原图有无正文的照片、水墨插画或装饰时，直接以image节点裁切此素材，不能声称缺少批准素材而改画简化示意图或删除。裁切图不是重新生图，不消耗生图请求。crop始终是整张原图的归一化坐标，不是目标区域坐标。背景只能#RRGGBB；不得输出Scene未支持的路径、阴影、渐变或连接器字段。" +
		"\n正文可拆分成原生text或table；每条准确文案按语义顺序拼接仍须完整，含原文标点。若一条文案形如‘标签：说明’，而原图将标签和说明分开，则输出相邻的标签text和说明text；该冒号仅表示语义分隔，不必加到图中，不要在说明前重复标签。其他引号、句号、数字和单位保持原文。table.columns是逻辑像素列宽，总和必须等于box.w。节点box须在正文边界内；paddingPx为上右下左四个非负逻辑像素。只输出双引号合法JSON。"
}

// Uses the persistent budget, raw-response evidence, validation and bounded
// repair path for both generated designs and the isolated real-image test.
func (s *Service) reconstructSlide(ctx context.Context, x *harness.Execution, in WorkflowInput, page PlanPage, d domain.Deck, a domain.Asset, imageBytes []byte, prompt string, refs []skills.Skill) (domain.Slide, error) {
	images, manifest, inputErr := s.reconstructionImages(x.Task.ProjectID, d, a, imageBytes, in)
	if inputErr != nil {
		return domain.Slide{}, inputErr
	}
	var raw json.RawMessage
	var err error
	inputHash := hash([]any{prompt, a.SHA256, in.Connections})
	if in.SendRecoveredImages {
		inputHash = hash([]any{"reconstruction-multi-image-v1", prompt, manifest, in.Connections})
	}
	for repair := 0; repair <= 2; repair++ {
		requestPrompt := prompt
		for _, step := range x.Task.Steps {
			if step.ID == page.ID+".scene" && step.Status == "failed" && strings.HasPrefix(step.Error, "SCENE_RECONSTRUCTION_INVALID:") {
				requestPrompt += "\n上一次重建未通过校验：" + step.Error + "\n保留参考图布局，修复上述错误后输出完整单个Slide JSON，逐字保留准确文案和标点。"
				var previous struct {
					RawResponse string `json:"rawResponse"`
				}
				if json.Unmarshal(step.Output, &previous) == nil && len(previous.RawResponse) <= 40000 {
					requestPrompt += "\n上次失败响应（仅作修复资料）：" + previous.RawResponse
				}
			}
		}
		raw, err = x.StepWithContract(ctx, page.ID+".scene", "llm.vision", "AnalyzeImage", inputHash, refs, false, map[string]any{"page": page, "canvas": d.Canvas, "theme": d.Theme, "referenceAssetId": a.ID, "recoveredAssets": in.RecoveredAssets, "sendRecoveredImages": in.SendRecoveredImages}, func(ctx context.Context) (any, error) {
			if e := s.verifyConnections(in); e != nil {
				return nil, e
			}
			evidence := map[string]any{"promptSHA256": hash(requestPrompt), "visualInputs": manifest, "visualReview": "unchecked"}
			if e := x.Checkpoint(page.ID+".scene", evidence); e != nil {
				return evidence, e
			}
			text, usage, e := s.Providers.TextImages(ctx, "vision", requestPrompt, images)
			if e != nil {
				return evidence, e
			}
			slide, e := decodeReconstructedSlide(cleanJSON(text), page, d, a.ID, in.RecoveredAssets...)
			evidence["rawResponse"], evidence["usage"] = text, usage
			if e != nil {
				return evidence, e
			}
			evidence["slide"] = slide
			return evidence, nil
		})
		if err == nil || !strings.HasPrefix(err.Error(), "SCENE_RECONSTRUCTION_INVALID:") {
			break
		}
	}
	if err != nil {
		return domain.Slide{}, err
	}
	var out struct {
		Slide domain.Slide `json:"slide"`
	}
	if err = json.Unmarshal(raw, &out); err != nil {
		return domain.Slide{}, err
	}
	return out.Slide, nil
}
