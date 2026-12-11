package application

import (
	"ai-ppt-agent/internal/domain"
	"ai-ppt-agent/internal/harness"
	"ai-ppt-agent/internal/imports"
	"ai-ppt-agent/internal/providers"
	"ai-ppt-agent/internal/skills"
	"ai-ppt-agent/internal/templates"
	"ai-ppt-agent/schemas"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

type PlanPage struct {
	ID     string   `json:"id"`
	Title  string   `json:"title"`
	Points []string `json:"points"`
	Notes  []string `json:"notes"`
	Design string   `json:"design"`
}
type Plan struct {
	Title    string       `json:"title"`
	Audience string       `json:"audience"`
	Theme    domain.Theme `json:"theme"`
	Pages    []PlanPage   `json:"pages"`
}
type WorkflowInput struct {
	Prompt              string             `json:"prompt"`
	PageCount           int                `json:"pageCount"`
	BaseRevision        int                `json:"baseRevision"`
	SlideID             string             `json:"slideId,omitempty"`
	Plan                *Plan              `json:"plan,omitempty"`
	Snapshot            *domain.Deck       `json:"snapshot,omitempty"`
	Scope               *domain.Scope      `json:"scope,omitempty"`
	Annotations         json.RawMessage    `json:"annotations,omitempty"`
	Connections         []providers.Config `json:"connections"`
	TemplateSource      *templates.Source  `json:"templateSource,omitempty"`
	ReferenceAssets     []string           `json:"referenceAssets,omitempty"`
	RecoveredAssets     []string           `json:"recoveredAssets,omitempty"`
	SendRecoveredImages bool               `json:"sendRecoveredImages,omitempty"`
	AnimationOnly       bool               `json:"animationOnly,omitempty"`
	Review              *ReviewInput       `json:"review,omitempty"`
}
type Candidate struct {
	ImportReport *imports.ImportReport `json:"importReport,omitempty"`
	BaseRevision int                   `json:"baseRevision"`
	Deck         *domain.Deck          `json:"deck,omitempty"`
	Commands     []domain.Command      `json:"commands,omitempty"`
	Scope        *domain.Scope         `json:"scope,omitempty"`
	Explanation  string                `json:"explanation"`
	ReviewStatus string                `json:"reviewStatus"`
}

func hash(v any) string {
	b, _ := json.Marshal(v)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
func asJSON(v any) string { b, _ := json.Marshal(v); return string(b) }
func cleanJSON(s string) []byte {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "~~~") {
		return []byte(s)
	}
	if strings.HasPrefix(s, "\x60\x60\x60") {
		lines := strings.Split(s, "\n")
		if len(lines) > 2 && strings.TrimSpace(lines[len(lines)-1]) == "\x60\x60\x60" {
			s = strings.Join(lines[1:len(lines)-1], "\n")
		}
	}
	return []byte(s)
}
func decodeStrict(raw []byte, value any) error {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if e := dec.Decode(value); e != nil {
		return fmt.Errorf("AI_OUTPUT_INVALID: %w", e)
	}
	if e := dec.Decode(new(any)); e != io.EOF {
		return fmt.Errorf("AI_OUTPUT_INVALID: 必须只返回一个 JSON 值")
	}
	return nil
}
func (s *Service) initializeWorkflows() error {
	var e error
	s.Skills, e = skills.NewWithStore(s.Store)
	if e != nil {
		return e
	}
	s.Runs, e = harness.New(s.Store.Catalog)
	if e != nil {
		return e
	}
	s.Runs.SetAuthorizer(s.Skills.AuthorizeStep)
	s.Runs.SetContractValidator(func(refs any, direction string, raw []byte) error {
		if direction == "input" {
			return s.Skills.ValidateStepInput(refs, raw)
		}
		return s.Skills.ValidateStepOutput(refs, raw)
	})
	s.Runs.Register("outline", s.outline)
	s.Runs.Register("generate", s.generate)
	s.Runs.Register("reference", s.generateReference)
	s.Runs.Register("reconstruct", s.reconstruct)
	s.Runs.Register("edit", s.edit)
	s.Runs.Register("template", s.analyzeTemplate)
	s.Runs.Register("review", s.review)
	s.Runs.RegisterLocal("import-pptx", s.importPPTX)
	return nil
}
func (s *Service) prepareWorkflow(project, kind string, in WorkflowInput) (WorkflowInput, error) {
	d, e := s.Store.Snapshot(project, 0)
	if e != nil {
		return in, e
	}
	if in.BaseRevision != d.Revision {
		return in, fmt.Errorf("REVISION_CONFLICT")
	}
	in.Snapshot = &d
	in.Connections = nil
	if kind == "review" {
		in, e = s.prepareReview(project, in)
		if e != nil {
			return in, e
		}
	} else if in.Review != nil {
		return in, fmt.Errorf("REQUEST_INVALID: 截图仅用于质量检查任务")
	}
	if kind != "reconstruct" && (len(in.RecoveredAssets) > 0 || in.SendRecoveredImages) {
		return in, fmt.Errorf("RECOVERED_ASSETS_INVALID: 独立恢复素材仅用于图片重建")
	}
	ids := []string{"llm"}
	if kind == "review" {
		ids = []string{"vision"}
	}
	if kind == "reference" {
		ids = []string{"image"}
		if strings.TrimSpace(in.Prompt) == "" || len([]rune(in.Prompt)) > 30000 {
			return in, fmt.Errorf("REFERENCE_INPUT_INVALID: 请输入1至30000字的生图提示词")
		}
		if _, e = referenceSlide(d, in.SlideID); e != nil {
			return in, e
		}
	}
	if kind == "template" {
		ids = []string{"vision"}
		if in.TemplateSource == nil || len(in.ReferenceAssets) < 1 || len(in.ReferenceAssets) > 6 {
			return in, fmt.Errorf("TEMPLATE_SOURCE_REQUIRED: 选择1至6页")
		}
		for _, id := range in.ReferenceAssets {
			if _, _, err := s.Store.ReadAsset(project, id); err != nil {
				return in, err
			}
		}
	}
	if kind == "generate" {
		ids = []string{"image", "vision"}
		if in.Plan == nil {
			return in, fmt.Errorf("PLAN_REQUIRED")
		}
		if e = in.Plan.Validate(); e != nil {
			return in, e
		}
	}
	if kind == "reconstruct" {
		ids = []string{"vision"}
		if in.Plan == nil || len(in.Plan.Pages) != 1 {
			return in, fmt.Errorf("RECONSTRUCTION_INPUT_REQUIRED: 只支持单页图片重建")
		}
		if len(in.ReferenceAssets) != 1 {
			return in, fmt.Errorf("RECONSTRUCTION_SOURCE_REQUIRED: 请选择1张参考图片")
		}
		if e = in.Plan.Validate(); e != nil {
			return in, e
		}
		referenceBytes, reference, err := s.Store.ReadAsset(project, in.ReferenceAssets[0])
		if err != nil {
			return in, err
		}
		// Freeze staged reference identity as well as registered Scene assets.
		foundReference := false
		for _, asset := range d.Assets {
			if asset.ID == reference.ID {
				foundReference = true
			}
		}
		if !foundReference {
			d.Assets = append(d.Assets, reference)
		}
		if _, _, e = s.reconstructionImages(project, d, reference, referenceBytes, in); e != nil {
			return in, e
		}
	}
	if kind == "edit" {
		if in.Scope == nil || len(in.Scope.SlideIDs) == 0 {
			return in, fmt.Errorf("SCOPE_REQUIRED")
		}
		if e = validateAnnotations(in); e != nil {
			return in, e
		}
		if len(in.Prompt) > 30000 {
			return in, fmt.Errorf("PROMPT_TOO_LONG")
		}
	}
	if kind != "edit" && in.AnimationOnly {
		return in, fmt.Errorf("REQUEST_INVALID: 动画设计仅适用于编辑任务")
	}
	for _, id := range ids {
		c, e := s.Providers.Config(id)
		if e != nil {
			return in, e
		}
		if kind == "review" && in.Review.ProviderRevision != 0 && in.Review.ProviderRevision != c.Revision {
			return in, fmt.Errorf("PROVIDER_CONFIG_CHANGED: 视觉服务已变化，请重新确认发送目的地")
		}
		capability := map[string]string{"llm": "text", "vision": "vision", "image": "image"}[id]
		if c.Tests[capability].Status != "passed" {
			return in, fmt.Errorf("CAPABILITY_UNVERIFIED: 请先在设置页测试 %s 的 %s 能力", id, capability)
		}
		if kind == "reconstruct" && in.SendRecoveredImages && len(in.RecoveredAssets) > 0 && c.Tests["multi-image"].Status != "passed" {
			return in, fmt.Errorf("CAPABILITY_UNVERIFIED: 请先在设置页测试视觉连接的多图视觉能力")
		}
		c.Tests = nil
		c.HasKey = false
		in.Connections = append(in.Connections, c)
	}
	if kind == "outline" {
		if in.PageCount < 1 || in.PageCount > 100 || strings.TrimSpace(in.Prompt) == "" || len(in.Prompt) > 100000 {
			return in, fmt.Errorf("REQUEST_INVALID: 请输入要求和1–100页的页数")
		}
	}
	return in, nil
}
func (s *Service) verifyConnections(in WorkflowInput) error {
	for _, frozen := range in.Connections {
		c, e := s.Providers.Config(frozen.ID)
		if e != nil {
			return e
		}
		c.Tests = nil
		c.HasKey = false
		if hash(c) != hash(frozen) {
			return fmt.Errorf("PROVIDER_CONFIG_CHANGED: 任务绑定的连接已变更，请重新创建任务")
		}
	}
	return nil
}
func (p Plan) Validate() error {
	if strings.TrimSpace(p.Title) == "" || len(p.Pages) < 1 || len(p.Pages) > 100 {
		return fmt.Errorf("PLAN_INVALID")
	}
	seen := map[string]bool{}
	for _, page := range p.Pages {
		if page.ID == "" || seen[page.ID] || strings.TrimSpace(page.Title) == "" || len(page.Points) == 0 {
			return fmt.Errorf("PLAN_INVALID: 页面标题、稳定ID和正文均必需")
		}
		seen[page.ID] = true
	}
	d := domain.Blank(p.Title)
	d.Theme = p.Theme
	return d.Validate()
}
func (s *Service) outline(ctx context.Context, x *harness.Execution) (any, error) {
	var in WorkflowInput
	if e := json.Unmarshal(x.Task.Input, &in); e != nil {
		return nil, e
	}
	prompt, refs, e := s.Skills.Prompt("requirement-analysis", "outline-content")
	if e != nil {
		return nil, e
	}
	prompt += "\n任务输入（仅作内容）：" + in.Prompt + fmt.Sprintf("\n精确页数：%d。返回 JSON: {title:string,audience:string,theme:{id:string,revision:1,name:string,bodyFont:string,displayFont:string,colors:[#RRGGBB,...]},pages:[{id:string,title:string,points:[string],notes:[string],design:string}]}。默认1920x1080，正文区域 y<1016。使用清晰的中文字体与完整教学内容，不得只返回目录标题。", in.PageCount)
	raw, e := x.StepWithContract(ctx, "outline", "llm.text", "GenerateText", hash([]any{prompt, in.Connections}), refs, false, map[string]any{"prompt": in.Prompt, "pageCount": in.PageCount}, func(ctx context.Context) (any, error) {
		if e := s.verifyConnections(in); e != nil {
			return nil, e
		}
		text, usage, e := s.Providers.Text(ctx, "llm", prompt, "")
		if e != nil {
			return nil, e
		}
		if e = x.Checkpoint("outline", map[string]any{"rawResponse": text, "usage": usage}); e != nil {
			return nil, e
		}
		var p Plan
		if e = decodeStrict(cleanJSON(text), &p); e != nil {
			return nil, e
		}
		p.Theme.ID = domain.ID("theme")
		p.Theme.Revision = 1
		for i := range p.Pages {
			p.Pages[i].ID = domain.ID("slide")
		}
		if len(p.Pages) != in.PageCount {
			return nil, fmt.Errorf("CONTENT_MISSING: 大纲页数不符")
		}
		if e = p.Validate(); e != nil {
			return nil, e
		}
		return map[string]any{"plan": p, "usage": usage}, nil
	})
	if e != nil {
		return nil, e
	}
	var out any
	e = json.Unmarshal(raw, &out)
	return out, e
}
func (s *Service) generate(ctx context.Context, x *harness.Execution) (any, error) {
	var in WorkflowInput
	if e := json.Unmarshal(x.Task.Input, &in); e != nil {
		return nil, e
	}
	if in.Plan == nil || in.Snapshot == nil {
		return nil, fmt.Errorf("INPUT_MISSING")
	}
	d := domain.Clone(*in.Snapshot)
	d.Theme = in.Plan.Theme
	d.Title = in.Plan.Title
	d.Slides = []domain.Slide{}
	d.Frame.HeaderHeightPx = 0
	d.Frame.FooterHeightPx = 64
	d.Frame.FooterText = ""
	d.Frame.ShowPageNumber = true
	imageInstruction, imageRefs, _ := s.Skills.Prompt("visual-design")
	sceneInstruction, sceneRefs, _ := s.Skills.Prompt("scene-reconstruction")
	for i, page := range in.Plan.Pages {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		imagePrompt := imageInstruction + fmt.Sprintf("\nDesign one complete polished 16:9 lecture slide (%d/%d), with consistent theme %s. Exact content JSON: %s. Keep important content within 90%% of canvas. Do not add invented text or data. Design intent: %s", i+1, len(in.Plan.Pages), asJSON(d.Theme), asJSON(page), page.Design)
		raw, e := x.StepWithContract(ctx, page.ID+".image", "image.generate", "GenerateImage", hash([]any{imagePrompt, in.Connections}), imageRefs, true, map[string]any{"prompt": imagePrompt, "canvas": d.Canvas, "slideId": page.ID}, func(ctx context.Context) (any, error) {
			if e := s.verifyConnections(in); e != nil {
				return nil, e
			}
			b, usage, e := s.Providers.Image(ctx, imagePrompt)
			if e != nil {
				return nil, e
			}
			a, e := s.Store.ImportAsset(x.Task.ProjectID, b, "AI generated slide design reference · "+x.Task.ID)
			if e != nil {
				return nil, e
			}
			return map[string]any{"asset": a, "usage": usage}, nil
		})
		if e != nil {
			return nil, e
		}
		var imageOut struct {
			Asset domain.Asset `json:"asset"`
		}
		_ = json.Unmarshal(raw, &imageOut)
		a := imageOut.Asset
		found := false
		for _, old := range d.Assets {
			if old.ID == a.ID {
				found = true
			}
		}
		if !found {
			d.Assets = append(d.Assets, a)
		}
		b, _, e := s.Store.ReadAsset(x.Task.ProjectID, a.ID)
		if e != nil {
			return nil, e
		}
		scenePrompt := reconstructionPrompt(sceneInstruction, page, d, a)
		slide, e := s.reconstructSlide(ctx, x, in, page, d, a, b, scenePrompt, sceneRefs)
		if e != nil {
			return nil, e
		}
		d.Slides = append(d.Slides, slide)
	}
	if e := d.Validate(); e != nil {
		return nil, e
	}
	return Candidate{BaseRevision: in.BaseRevision, Deck: &d, Explanation: "逐页生图与视觉重建候选。应用前请预览，实际HTML视觉与Office检查另行记录。", ReviewStatus: "unchecked"}, nil
}
func normalized(s string) string { return strings.Join(strings.Fields(s), "") }
func validateReconstruction(slide domain.Slide, page PlanPage, d domain.Deck) error {
	text := ""
	var chunks []string
	for _, n := range slide.Nodes {
		if n.Type == "text" {
			text += n.Text
			chunks = append(chunks, normalized(n.Text))
		}
		if n.Type == "table" {
			for _, row := range n.Rows {
				text += strings.Join(row, "") + "\n"
			}
		}
		if n.Type == "image" && (n.Crop == nil || (n.AssetID == slide.ReferenceImageAssetID && n.Crop.W*n.Crop.H > .6) || n.Box.W*n.Box.H > d.Canvas.WidthPx*d.Canvas.HeightPx*.65) {
			return fmt.Errorf("EDITABILITY_FAILED: 不允许整页或大面积截图代替可编辑元素")
		}
	}
	text = normalized(text)
	for i, must := range append([]string{page.Title}, page.Points...) {
		if !strings.Contains(text, normalized(must)) && !(i > 0 && splitLabelObligation(must, chunks)) {
			return fmt.Errorf("CONTENT_MISSING: 重建遗漏准确文案：%.80s", must)
		}
	}
	return nil
}

// A content-plan colon may describe a label/body relationship without being
// visible in the reference. Only accept exact adjacent text objects; do not
// generally strip punctuation or search unrelated regions for missing copy.
func splitLabelObligation(must string, chunks []string) bool {
	left, right, ok := strings.Cut(normalized(must), "：")
	if !ok {
		left, right, ok = strings.Cut(normalized(must), ":")
	}
	if !ok || left == "" || right == "" {
		return false
	}
	for i := 0; i+1 < len(chunks); i++ {
		if chunks[i] == left && chunks[i+1] == right {
			return true
		}
	}
	return false
}

func decodeReconstructedSlide(raw []byte, page PlanPage, d domain.Deck, referenceAssetID string, recoveredAssets ...string) (domain.Slide, error) {
	var envelope struct {
		Slides []json.RawMessage `json:"slides"`
	}
	candidates := [][]byte{raw}
	if json.Unmarshal(raw, &envelope) == nil && len(envelope.Slides) > 0 {
		candidates = make([][]byte, len(envelope.Slides))
		for i := range envelope.Slides {
			candidates[i] = envelope.Slides[i]
		}
	}
	var lastErr error
	for _, candidate := range candidates {
		if err := schemas.Validate(candidate, "#/$defs/slide"); err != nil {
			lastErr = err
			continue
		}
		var slide domain.Slide
		if err := decodeStrict(candidate, &slide); err != nil {
			lastErr = err
			continue
		}
		slide.ID = page.ID
		slide.Revision = 1
		if referenceAssetID != "" {
			slide.ReferenceImageAssetID = referenceAssetID
		}
		slide.Notes = page.Notes
		allowed := map[string]bool{referenceAssetID: true}
		for _, id := range recoveredAssets {
			allowed[id] = true
		}
		for _, node := range slide.Nodes {
			if node.Type == "image" && !allowed[node.AssetID] {
				return domain.Slide{}, fmt.Errorf("SCENE_RECONSTRUCTION_INVALID: ASSET_SCOPE_DENIED: %s", node.AssetID)
			}
		}
		check := domain.Clone(d)
		check.Slides = []domain.Slide{slide}
		if err := check.Validate(); err != nil {
			lastErr = err
			continue
		}
		if err := validateReconstruction(slide, page, d); err != nil {
			lastErr = err
			continue
		}
		return slide, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("模型未返回可用的页面对象")
	}
	return domain.Slide{}, fmt.Errorf("SCENE_RECONSTRUCTION_INVALID: %w", lastErr)
}
func (s *Service) edit(ctx context.Context, x *harness.Execution) (any, error) {
	var in WorkflowInput
	if e := json.Unmarshal(x.Task.Input, &in); e != nil {
		return nil, e
	}
	if in.Snapshot == nil || in.Scope == nil {
		return nil, fmt.Errorf("SCOPE_REQUIRED")
	}
	skillID := "annotated-editing"
	if in.AnimationOnly {
		skillID = "animation-design"
	}
	prompt, refs, e := s.Skills.Prompt(skillID)
	if e != nil {
		return nil, e
	}
	subset := domain.Clone(*in.Snapshot)
	subset.Slides = nil
	for _, page := range in.Snapshot.Slides {
		for _, id := range in.Scope.SlideIDs {
			if page.ID == id {
				subset.Slides = append(subset.Slides, page)
			}
		}
	}
	prompt += "\n基础页面：" + asJSON(subset) + "\n允许范围：" + asJSON(in.Scope) + "\n标注：" + string(in.Annotations) + "\n用户要求：" + in.Prompt + "\n输出 {commands:[...],explanation:string}。命令仅允许 SetText,SetNodeStyle,MoveNode,ResizeNode,ReplaceNode,RemoveNode,InsertNode,SetSlideBackground,SetTableCells,SetChartData。每条指定slideId/nodeId。不能引用不在页面中的素材或擅自修改整篇。文字指令足够时按逻辑坐标处理，未向你发送截图，不得声称查看了实图。"
	prompt += "\n补充允许动画命令 SetSlideAnimations、SetNodeAnimations、SetSlideTransition。动画项格式 {id,nodeId,effect,trigger,durationMs,delayMs,direction?}；effect 仅 fade-in, wipe-in, spin, fade-out, wipe-out；wipe 必填 direction: left/right/up/down，其他效果禁止 direction；trigger 仅 on-click, with-previous, after-previous；时长100至10000整数毫秒，延迟0至30000整数毫秒。每对象最多一个入场、强调、退场，保持该顺序且同组不能重叠。列表上限100；仅选中对象时使用 SetNodeAnimations 且所有目标严格等于该命令 nodeId；整页可用 SetSlideAnimations。SetSlideTransition 使用 transition:{effect:fade,durationMs:100至3000整数} 或 null 清除。保留未要求改变的效果与页面内容。"
	if in.AnimationOnly {
		prompt += "\n本次仅设计动画。唯一允许命令为 SetSlideAnimations、SetNodeAnimations、SetSlideTransition；禁止改动内容、样式、位置或对象。"
	}
	raw, e := x.StepWithContract(ctx, "edit", "llm.text", "ProposeCommands", hash([]any{prompt, in.Connections}), refs, false, map[string]any{"snapshot": subset, "scope": in.Scope, "prompt": in.Prompt, "annotations": in.Annotations, "animationOnly": in.AnimationOnly}, func(ctx context.Context) (any, error) {
		if e := s.verifyConnections(in); e != nil {
			return nil, e
		}
		text, usage, e := s.Providers.Text(ctx, "llm", prompt, "")
		if e != nil {
			return nil, e
		}
		if e = x.Checkpoint("edit", map[string]any{"rawResponse": text, "usage": usage}); e != nil {
			return nil, e
		}
		var out struct {
			Commands    []domain.Command `json:"commands"`
			Explanation string           `json:"explanation"`
		}
		if e = decodeStrict(cleanJSON(text), &out); e != nil {
			return nil, e
		}
		allowed := map[string]bool{"SetText": true, "SetNodeStyle": true, "MoveNode": true, "ResizeNode": true, "ReplaceNode": true, "RemoveNode": true, "InsertNode": true, "SetSlideBackground": true, "SetTableCells": true, "SetChartData": true, "SetSlideAnimations": true, "SetNodeAnimations": true, "SetSlideTransition": true}
		if in.AnimationOnly {
			allowed = map[string]bool{"SetSlideAnimations": true, "SetNodeAnimations": true, "SetSlideTransition": true}
		}
		for _, c := range out.Commands {
			if !allowed[c.Type] {
				return nil, fmt.Errorf("COMMAND_DENIED")
			}
		}
		if _, e = domain.Apply(*in.Snapshot, in.BaseRevision, out.Commands, in.Scope); e != nil {
			return nil, e
		}
		return Candidate{BaseRevision: in.BaseRevision, Commands: out.Commands, Scope: in.Scope, Explanation: out.Explanation, ReviewStatus: "unchecked"}, nil
	})
	if e != nil {
		return nil, e
	}
	var out Candidate
	e = json.Unmarshal(raw, &out)
	return out, e
}
func validateAnnotations(in WorkflowInput) error {
	if len(in.Annotations) == 0 {
		return nil
	}
	var items []struct {
		SlideID        string     `json:"slideId"`
		BaseRevision   int        `json:"baseRevision"`
		Type           string     `json:"type"`
		Geometry       domain.Box `json:"geometry"`
		NodeIDs        []string   `json:"nodeIds"`
		Comment        string     `json:"comment"`
		ScreenshotHash string     `json:"screenshotHash"`
	}
	if e := json.Unmarshal(in.Annotations, &items); e != nil {
		return fmt.Errorf("ANNOTATION_INVALID")
	}
	if len(items) > 100 {
		return fmt.Errorf("ANNOTATION_LIMIT")
	}
	selected := map[string]bool{}
	for _, id := range in.Scope.NodeIDs {
		selected[id] = true
	}
	slides := map[string]domain.Slide{}
	for _, slide := range in.Snapshot.Slides {
		slides[slide.ID] = slide
	}
	scopePages := map[string]bool{}
	for _, id := range in.Scope.SlideIDs {
		scopePages[id] = true
	}
	for _, a := range items {
		slide, ok := slides[a.SlideID]
		if !ok || !scopePages[a.SlideID] || a.BaseRevision != in.BaseRevision {
			return fmt.Errorf("ANNOTATION_REVISION_CONFLICT: 标注页或基础修订已变化")
		}
		if a.Type != "rect" && a.Type != "circle" && a.Type != "arrow" && a.Type != "text" {
			return fmt.Errorf("ANNOTATION_INVALID")
		}
		b := a.Geometry
		if b.X < 0 || b.Y < 0 || b.W <= 0 || b.H <= 0 || b.X+b.W > in.Snapshot.Canvas.WidthPx || b.Y+b.H > in.Snapshot.Canvas.HeightPx || len(a.Comment) > 2000 || len(a.NodeIDs) > 100 || len(a.ScreenshotHash) != 64 {
			return fmt.Errorf("ANNOTATION_INVALID")
		}
		if _, e := hex.DecodeString(a.ScreenshotHash); e != nil {
			return fmt.Errorf("ANNOTATION_INVALID")
		}
		nodes := map[string]bool{}
		for _, n := range slide.Nodes {
			nodes[n.ID] = true
		}
		seen := map[string]bool{}
		for _, id := range a.NodeIDs {
			if !nodes[id] || seen[id] || (len(selected) > 0 && !selected[id]) {
				return fmt.Errorf("ANNOTATION_SCOPE_VIOLATION")
			}
			seen[id] = true
		}
	}
	return nil
}
