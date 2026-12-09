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
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func reconstructionParts(body map[string]any, mode string) []any {
	field := "messages"
	if mode == "responses" {
		field = "input"
	}
	return body[field].([]any)[0].(map[string]any)["content"].([]any)
}

func reconstructionURLs(parts []any) []string {
	var urls []string
	for _, entry := range parts {
		p := entry.(map[string]any)
		if p["type"] == "image_url" {
			urls = append(urls, p["image_url"].(map[string]any)["url"].(string))
		}
		if p["type"] == "input_image" {
			urls = append(urls, p["image_url"].(string))
		}
	}
	return urls
}

func reconstructionProbeColor(t *testing.T, u string) string {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(strings.SplitN(u, ",", 2)[1])
	if err != nil {
		t.Fatal(err)
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	c := color.RGBAModel.Convert(img.At(10, 10)).(color.RGBA)
	switch {
	case c.R > 200 && c.G > 150:
		return "yellow"
	case c.R > 200:
		return "red"
	case c.B > 150:
		return "blue"
	default:
		return "green"
	}
}

func TestRecoveredImagesFrozenOrderedAndBudgetedBothProtocols(t *testing.T) {
	for _, mode := range []string{"chat-completions", "responses"} {
		t.Run(mode, func(t *testing.T) {
			s, d, a := recoveryFixture(t)
			raw, _ := json.Marshal(recoveryRequest(d, a))
			out, err := s.recoverAssets(raw, "crops")
			if err != nil {
				t.Fatal(err)
			}
			d = *out.Deck
			// Deliberately reverse registered order: wire order must follow approval.
			approved := []domain.Asset{a, out.Assets[1].Asset, out.Assets[0].Asset}
			urls := []string{}
			for _, asset := range approved {
				b, _, err := s.Store.ReadAsset(d.ID, asset.ID)
				if err != nil {
					t.Fatal(err)
				}
				urls = append(urls, "data:"+asset.Mime+";base64,"+base64.StdEncoding.EncodeToString(b))
			}
			page := PlanPage{ID: d.Slides[0].ID, Title: d.Slides[0].Title, Points: []string{"准确正文。"}}
			slide := d.Slides[0]
			slide.Nodes = append(slide.Nodes, domain.TextNode(page.Points[0], "body", domain.Box{X: 100, Y: 400, W: 600, H: 100}, 24, "#172033"), domain.Node{ID: domain.ID("image"), Type: "image", Role: "illustration", AssetID: approved[1].ID, Box: domain.Box{X: 900, Y: 300, W: 300, H: 150}, Z: 1, Fit: "contain", Alt: "approved asset", Crop: &domain.Box{W: 1, H: 1}})
			var modelCalls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				json.NewDecoder(r.Body).Decode(&body)
				parts := reconstructionParts(body, mode)
				inputs := reconstructionURLs(parts)
				prompt := parts[0].(map[string]any)["text"].(string)
				answer := ""
				if strings.Contains(prompt, "恢复素材补充授权") {
					n := modelCalls.Add(1)
					if len(inputs) != len(urls) {
						t.Errorf("received %d images, want %d", len(inputs), len(urls))
					} else {
						for i, u := range inputs {
							if u != urls[i] {
								t.Errorf("wrong pixels at %d", i)
							}
							label := parts[1+2*i].(map[string]any)["text"].(string)
							if !strings.Contains(label, approved[i].ID) || !strings.Contains(label, approved[i].SHA256) {
								t.Error("detached image identity")
							}
						}
					}
					if !strings.Contains(prompt, "独立素材的完整图片") || strings.Contains(prompt, "不能声称看过其像素") {
						t.Error("incorrect pixel disclosure")
					}
					if n == 1 {
						answer = "{}"
					} else {
						answer = asJSON(slide)
					} // bounded repair must retain all images
				} else if strings.Contains(prompt, "按输入图片顺序") {
					colors := []string{}
					for _, u := range inputs {
						colors = append(colors, reconstructionProbeColor(t, u))
					}
					answer = asJSON(colors)
				} else {
					answer = reconstructionProbeColor(t, inputs[0])
				}
				if mode == "responses" {
					json.NewEncoder(w).Encode(map[string]any{"output": []any{map[string]any{"content": []any{map[string]any{"type": "output_text", "text": answer}}}}})
				} else {
					json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": answer}}}})
				}
			}))
			defer server.Close()
			_, err = s.Providers.Save(providers.Config{ID: "vision", Name: "local mock only", BaseURL: server.URL + "/proxy/v1", Model: "mock", Mode: mode, Timeout: 5}, "", false)
			if err != nil {
				t.Fatal(err)
			}
			if r, _ := s.Providers.Test(context.Background(), "vision", "vision"); r.Status != "passed" {
				t.Fatal(r)
			}
			in := WorkflowInput{BaseRevision: d.Revision, Plan: &Plan{Title: d.Title, Theme: d.Theme, Pages: []PlanPage{page}}, ReferenceAssets: []string{a.ID}, RecoveredAssets: []string{approved[1].ID, approved[2].ID}, SendRecoveredImages: true}
			if _, err = s.prepareWorkflow(d.ID, "reconstruct", in); err == nil || !strings.Contains(err.Error(), "多图视觉") {
				t.Fatalf("single image probe authorized multiple images: %v", err)
			}
			// Legacy requests continue to authorize metadata only.
			legacy := in
			legacy.SendRecoveredImages = false
			prepared, err := s.prepareWorkflow(d.ID, "reconstruct", legacy)
			if err != nil {
				t.Fatal(err)
			}
			b, _, _ := s.Store.ReadAsset(d.ID, a.ID)
			images, _, err := s.reconstructionImages(d.ID, *prepared.Snapshot, a, b, prepared)
			if err != nil || len(images) != 1 {
				t.Fatal("legacy input changed", err)
			}
			if r, _ := s.Providers.Test(context.Background(), "vision", "multi-image"); r.Status != "passed" {
				t.Fatal(r)
			}
			prepared, err = s.prepareWorkflow(d.ID, "reconstruct", in)
			if err != nil {
				t.Fatal(err)
			}
			task, err := s.Runs.Start(d.ID, "reconstruct", prepared, harness.Limits{Requests: 3, Images: 0})
			if err != nil {
				t.Fatal(err)
			}
			task = awaitRun(t, s, task.ID)
			if task.Status != "succeeded" || task.Requests != 2 || task.Images != 0 || modelCalls.Load() != 2 {
				t.Fatalf("budget/repair failed: %+v", task)
			}
			var evidence struct {
				VisualInputs []visionAsset `json:"visualInputs"`
				VisualReview string        `json:"visualReview"`
			}
			if err = json.Unmarshal(task.Steps[0].Output, &evidence); err != nil || len(evidence.VisualInputs) != 3 || evidence.VisualReview != "unchecked" {
				t.Fatal("missing visual input audit", err)
			}
			for i, item := range evidence.VisualInputs {
				if item.Order != i+1 || item.AssetID != approved[i].ID || item.SHA256 != approved[i].SHA256 {
					t.Fatal("audit mismatch")
				}
			}
			if strings.Contains(string(task.Input), "data:image") || strings.Contains(string(task.Steps[0].Output), "data:image") {
				t.Fatal("base64 persisted in task")
			}
			var candidate Candidate
			json.Unmarshal(task.Output, &candidate)
			if candidate.Deck == nil || candidate.ReviewStatus != "unchecked" {
				t.Fatal("invalid candidate")
			}
			if _, err = s.Store.Replace(d.ID, d.Revision, *candidate.Deck, "ai", "mock candidate"); err != nil {
				t.Fatal(err)
			}
			if _, err = s.Store.Replace(d.ID, d.Revision, *candidate.Deck, "ai", "late result"); err == nil {
				t.Fatal("late result overwrote edit")
			}
			// A stopped task retains inputs/counts but must not retry a request whose
			// remote outcome is unknown, even when budget remains.
			current, err := s.Store.Snapshot(d.ID, 0)
			if err != nil {
				t.Fatal(err)
			}
			in.BaseRevision = current.Revision
			prepared, err = s.prepareWorkflow(d.ID, "reconstruct", in)
			if err != nil {
				t.Fatal(err)
			}
			server.Close()
			failed, err := s.Runs.Start(d.ID, "reconstruct", prepared, harness.Limits{Requests: 3, Images: 0})
			if err != nil {
				t.Fatal(err)
			}
			failed = awaitRun(t, s, failed.ID)
			if failed.Status != "failed" || failed.Requests != 1 || len(failed.Steps) != 1 || failed.Steps[0].Status != "outcome_unknown" || failed.Images != 0 {
				t.Fatal("unknown outcome or count lost", failed)
			}
			if err = json.Unmarshal(failed.Steps[0].Output, &evidence); err != nil || len(evidence.VisualInputs) != 3 {
				t.Fatal("failed input evidence lost", err)
			}
			deadline := time.Now().Add(time.Second)
			for {
				_, err = s.Runs.Resume(failed.ID, false)
				if err == nil || !strings.Contains(err.Error(), "RUN_ACTIVE") || time.Now().After(deadline) {
					break
				}
				time.Sleep(time.Millisecond)
			}
			if err == nil || !strings.Contains(err.Error(), "OUTCOME_UNKNOWN") {
				t.Fatal("unknown request retried without confirmation", err)
			}
			after, _ := s.Runs.Get(failed.ID)
			if after.Requests != 1 || modelCalls.Load() != 2 {
				t.Fatal("automatic retry occurred")
			}
		})
	}
}

func TestReconstructionFrozenAssetsRejectMutationBeforeNetwork(t *testing.T) {
	s, d, a := recoveryFixture(t)
	raw, _ := json.Marshal(recoveryRequest(d, a))
	out, err := s.recoverAssets(raw, "crops")
	if err != nil {
		t.Fatal(err)
	}
	d = *out.Deck
	data, _, _ := s.Store.ReadAsset(d.ID, a.ID)
	in := WorkflowInput{RecoveredAssets: []string{out.Assets[0].Asset.ID}, SendRecoveredImages: true}
	frozen := domain.Clone(d)
	frozen.Assets[1].SHA256 = strings.Repeat("0", 64)
	if _, _, err = s.reconstructionImages(d.ID, frozen, a, data, in); err == nil || !strings.Contains(err.Error(), "SNAPSHOT_MISMATCH") {
		t.Fatal(err)
	}
	p, _ := s.Store.Project(d.ID)
	asset := out.Assets[0].Asset
	if err = os.WriteFile(filepath.Join(p.Info.Directory, filepath.FromSlash(asset.Path)), []byte("tampered local asset"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.reconstructionImages(d.ID, d, a, data, in); err == nil || !strings.Contains(err.Error(), "HASH_MISMATCH") {
		t.Fatal(err)
	}
}
