package application

import (
	"ai-ppt-agent/internal/domain"
	"ai-ppt-agent/internal/harness"
	"ai-ppt-agent/internal/providers"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReconstructionPromptPreservesReferenceAspectAndDefinesLogicalFrame(t *testing.T) {
	deck := domain.Blank("图片还原")
	page := PlanPage{ID: "slide-reference", Title: "一杯酒，能盛下什么？", Points: []string{"欢聚：与友人共饮、唱歌。", "先提出猜想，读完全诗再修正；不急着用一种情绪定性。"}}
	asset := domain.Asset{ID: "asset-reference", WidthPx: 1672, HeightPx: 941}
	prompt := reconstructionPrompt("reconstruction skill", page, deck, asset)
	for _, want := range []string{"保持相对布局，不重新排版", "crop始终是整张原图的归一化坐标", "pxPerPt=2.000000", "slide-reference", "一杯酒，能盛下什么？", "imageNode", "目标Deck.assets", "text/shape/image/table/chart", "不要在说明前重复标签"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt is missing %q", want)
		}
	}
	if strings.Contains(prompt, "请独立根据逻辑画布重排") {
		t.Fatal("prompt must not instruct the model to redesign the reference layout")
	}
	if !strings.Contains(prompt, "57.3") || !strings.Contains(prompt, "1016") {
		t.Errorf("prompt lacks the letterboxed, aspect-preserving target region: %s", prompt[:min(len(prompt), 1800)])
	}
}

func TestReconstructionAssetAllowlistAndIndependentFullCrop(t *testing.T) {
	s, d, a := recoveryFixture(t)
	r := recoveryRequest(d, a)
	raw, _ := json.Marshal(r)
	out, e := s.recoverAssets(raw, "crops")
	if e != nil {
		t.Fatal(e)
	}
	d = *out.Deck
	recovered := out.Assets[0].Asset
	page := PlanPage{ID: d.Slides[0].ID, Title: d.Slides[0].Title, Points: []string{"准确正文。"}}
	slide := d.Slides[0]
	slide.Nodes = append(slide.Nodes, domain.TextNode(page.Points[0], "body", domain.Box{X: 100, Y: 400, W: 600, H: 100}, 24, "#172033"), domain.Node{ID: domain.ID("image"), Type: "image", Role: "illustration", AssetID: recovered.ID, Box: domain.Box{X: 900, Y: 300, W: 300, H: 150}, Z: 1, Fit: "contain", Alt: "brush", Crop: &domain.Box{X: 0, Y: 0, W: 1, H: 1}})
	if _, e = decodeReconstructedSlide([]byte(asJSON(slide)), page, d, a.ID); e == nil || !strings.Contains(e.Error(), "ASSET_SCOPE_DENIED") {
		t.Fatalf("unapproved asset accepted: %v", e)
	}
	if _, e = decodeReconstructedSlide([]byte(asJSON(slide)), page, d, a.ID, recovered.ID); e != nil {
		t.Fatal(e)
	}
	slide.Nodes[len(slide.Nodes)-1].AssetID = a.ID
	if _, e = decodeReconstructedSlide([]byte(asJSON(slide)), page, d, a.ID, recovered.ID); e == nil {
		t.Fatal("whole reference crop accepted")
	}
	prompt := recoveredAssetPrompt(d, []string{recovered.ID}, false)
	if !strings.Contains(prompt, recovered.SHA256) || !strings.Contains(prompt, "不能声称看过其像素") {
		t.Fatal("missing asset identity or evidence boundary")
	}
}

func TestReconstructionRecoveredAssetThroughPersistentHarness(t *testing.T) {
	s, d, a := recoveryFixture(t)
	r := recoveryRequest(d, a)
	raw, _ := json.Marshal(r)
	out, e := s.recoverAssets(raw, "crops")
	if e != nil {
		t.Fatal(e)
	}
	d = *out.Deck
	recovered := out.Assets[0].Asset
	page := PlanPage{ID: d.Slides[0].ID, Title: d.Slides[0].Title, Points: []string{"准确正文。"}}
	slide := d.Slides[0]
	slide.Nodes = append(slide.Nodes, domain.TextNode(page.Points[0], "body", domain.Box{X: 100, Y: 400, W: 600, H: 100}, 24, "#172033"), domain.Node{ID: domain.ID("image"), Type: "image", Role: "illustration", AssetID: recovered.ID, Box: domain.Box{X: 900, Y: 300, W: 300, H: 150}, Z: 1, Fit: "contain", Alt: "brush", Crop: &domain.Box{W: 1, H: 1}})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "chat/completions") {
			t.Errorf("unexpected endpoint %s", r.URL.Path)
			http.Error(w, "denied", 400)
			return
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		prompt := asJSON(body)
		answer := "mock capability passed"
		if strings.Contains(prompt, "左上角方块") {
			for _, message := range body["messages"].([]any) {
				parts, ok := message.(map[string]any)["content"].([]any)
				if !ok {
					continue
				}
				for _, value := range parts {
					part := value.(map[string]any)
					if part["type"] != "image_url" {
						continue
					}
					u := part["image_url"].(map[string]any)["url"].(string)
					b, _ := base64.StdEncoding.DecodeString(strings.SplitN(u, ",", 2)[1])
					img, _, _ := image.Decode(bytes.NewReader(b))
					c := color.RGBAModel.Convert(img.At(10, 10)).(color.RGBA)
					if c.R > 200 && c.G > 150 {
						answer = "yellow"
					} else if c.R > 200 {
						answer = "red"
					} else if c.B > 150 {
						answer = "blue"
					} else {
						answer = "green"
					}
				}
			}
		}
		if strings.Contains(prompt, "恢复素材补充授权") {
			if !strings.Contains(prompt, recovered.SHA256) {
				t.Error("missing frozen asset hash")
			}
			answer = asJSON(slide)
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": answer}}}})
	}))
	defer server.Close()
	_, e = s.Providers.Save(providers.Config{ID: "vision", Name: "LOCAL MOCK ONLY", BaseURL: server.URL + "/v1", Model: "mock", Mode: "chat-completions", Timeout: 5}, "", false)
	if e != nil {
		t.Fatal(e)
	}
	if result, err := s.Providers.Test(context.Background(), "vision", "vision"); err != nil || result.Status != "passed" {
		t.Fatalf("probe failed: %+v %v", result, err)
	}
	plan := &Plan{Title: d.Title, Theme: d.Theme, Pages: []PlanPage{page}}
	in := WorkflowInput{BaseRevision: d.Revision, Plan: plan, ReferenceAssets: []string{a.ID}, RecoveredAssets: []string{recovered.ID}}
	prepared, e := s.prepareWorkflow(d.ID, "reconstruct", in)
	if e != nil {
		t.Fatal(e)
	}
	task, e := s.Runs.Start(d.ID, "reconstruct", prepared, harness.Limits{Requests: 3, Images: 0})
	if e != nil {
		t.Fatal(e)
	}
	task = awaitRun(t, s, task.ID)
	if task.Status != "succeeded" {
		t.Fatal(task.Error)
	}
	var c Candidate
	if e = json.Unmarshal(task.Output, &c); e != nil {
		t.Fatal(e)
	}
	if c.Deck == nil || c.ReviewStatus != "unchecked" {
		t.Fatal("invalid candidate")
	}
	if _, e = s.Store.Replace(d.ID, d.Revision, *c.Deck, "ai", "mock candidate"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Store.Replace(d.ID, d.Revision, *c.Deck, "ai", "late candidate"); e == nil {
		t.Fatal("late result overwrote current revision")
	}
	in.BaseRevision = c.Deck.Revision + 1
	in.RecoveredAssets = []string{"asset-unregistered"}
	if _, e = s.prepareWorkflow(d.ID, "reconstruct", in); e == nil || !strings.Contains(e.Error(), "UNREGISTERED") {
		t.Fatalf("unregistered asset accepted: %v", e)
	}
}

func TestReconstructionAcceptsSeparatedLabelWithoutDuplicatingCopy(t *testing.T) {
	d := domain.Blank("情绪")
	page := PlanPage{Title: "情绪", Points: []string{"欢聚：与友人共饮、唱歌。"}}
	slide := domain.Slide{Nodes: []domain.Node{
		{Type: "text", Text: "情绪"},
		{Type: "text", Text: "欢聚"},
		{Type: "shape"},
		{Type: "text", Text: "与友人共饮、唱歌。"},
	}}
	if err := validateReconstruction(slide, page, d); err != nil {
		t.Fatal(err)
	}
	for _, wrong := range []string{"与友人共饮、唱歌", "与友人共饮唱歌。", "与友人共饮、唱歌！"} {
		slide.Nodes[3].Text = wrong
		if err := validateReconstruction(slide, page, d); err == nil {
			t.Fatalf("accepted altered punctuation: %s", wrong)
		}
	}
	slide.Nodes[3].Text = "与友人共饮、唱歌。"
	slide.Nodes[2] = domain.Node{Type: "text", Text: "失意"}
	if err := validateReconstruction(slide, page, d); err == nil {
		t.Fatal("accepted label and body separated by a different text region")
	}
}
