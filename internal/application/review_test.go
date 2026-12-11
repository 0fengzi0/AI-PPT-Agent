package application

import (
	"ai-ppt-agent/internal/domain"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func reviewTestPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x % 251), uint8(y % 251), 90, 255})
		}
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, img); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func reviewFixture(t *testing.T) (*Service, domain.Deck, []byte) {
	t.Helper()
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	d := domain.Blank("截图AI质检隔离测试")
	d.Canvas.WidthPx, d.Canvas.HeightPx = 320, 180
	d.Frame.FooterHeightPx = 16
	d.Slides[0].Nodes[0].Box = domain.Box{X: 20, Y: 20, W: 280, H: 60}
	d.Slides[0].Nodes[0].Text = "准确文案与标点。"
	second := domain.Clone(d.Slides[0])
	second.ID, second.Nodes[0].ID = domain.ID("slide"), domain.ID("text")
	d.Slides = append(d.Slides, second)
	p, err := s.Store.Create("", d)
	if err != nil {
		t.Fatal(err)
	}
	d, err = s.Store.Snapshot(p.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	return s, d, reviewTestPNG(t, 320, 180)
}

func reviewStageRequest(d domain.Deck, data []byte) map[string]any {
	return map[string]any{"projectId": d.ID, "baseRevision": d.Revision, "slideId": d.Slides[0].ID, "data": base64.StdEncoding.EncodeToString(data), "sha256": reviewBytesDigest(data)}
}

func stageTestReview(t *testing.T, s *Service, d domain.Deck, data []byte) ReviewScreenshot {
	t.Helper()
	value, err := s.stageReview([]byte(asJSON(reviewStageRequest(d, data))))
	if err != nil {
		t.Fatal(err)
	}
	return value.(ReviewScreenshot)
}

func TestReviewStageRejectsBadCapturesAndKeepsSceneUnchanged(t *testing.T) {
	s, d, data := reviewFixture(t)
	badCRC := bytes.Clone(data)
	badCRC[len(badCRC)-1] ^= 0xff
	for _, tc := range []struct {
		name string
		edit func(map[string]any)
		code string
	}{
		{"old revision", func(r map[string]any) { r["baseRevision"] = d.Revision + 1 }, "REVISION_CONFLICT"},
		{"missing slide", func(r map[string]any) { r["slideId"] = "slide-unknown" }, "REVIEW_SLIDE_NOT_FOUND"},
		{"wrong SHA", func(r map[string]any) { r["sha256"] = strings.Repeat("0", 64) }, "REVIEW_CAPTURE_HASH_MISMATCH"},
		{"wrong dimensions", func(r map[string]any) { r["data"] = base64.StdEncoding.EncodeToString(reviewTestPNG(t, 321, 180)) }, "REVIEW_CAPTURE_DIMENSIONS"},
		{"data URL denied", func(r map[string]any) { r["data"] = "data:image/png;base64," + r["data"].(string) }, "REVIEW_CAPTURE_INVALID"},
		{"base64 line breaks denied", func(r map[string]any) { r["data"] = r["data"].(string) + "\n" }, "REVIEW_CAPTURE_INVALID"},
		{"not PNG", func(r map[string]any) { r["data"] = base64.StdEncoding.EncodeToString([]byte("not an image")) }, "REVIEW_CAPTURE_INVALID"},
		{"truncated pixel data", func(r map[string]any) { r["data"] = base64.StdEncoding.EncodeToString(data[:40]) }, "REVIEW_CAPTURE_INVALID"},
		{"bad CRC", func(r map[string]any) { r["data"] = base64.StdEncoding.EncodeToString(badCRC) }, "REVIEW_CAPTURE_INVALID"},
		{"over 8MiB", func(r map[string]any) {
			r["data"] = strings.Repeat("A", base64.StdEncoding.EncodedLen(maxReviewScreenshotBytes)+4)
		}, "REVIEW_CAPTURE_TOO_LARGE"},
		{"untrusted binding field", func(r map[string]any) { r["sceneDigest"] = strings.Repeat("0", 64) }, "REVIEW_CAPTURE_INVALID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := reviewStageRequest(d, data)
			tc.edit(r)
			if _, err := s.stageReview([]byte(asJSON(r))); err == nil || !strings.HasPrefix(err.Error(), tc.code) {
				t.Fatalf("invalid capture accepted, wanted %s: %v", tc.code, err)
			}
		})
	}
	if _, err := s.stageReview([]byte(asJSON(reviewStageRequest(d, data)) + " null")); err == nil {
		t.Fatal("trailing JSON value accepted")
	}
	if records, err := s.Store.Records(d.ID, "review-capture"); err != nil || len(records) != 0 {
		t.Fatalf("invalid input created binding records: %v %v", records, err)
	}
	shot := stageTestReview(t, s, d, data)
	stored, asset, err := s.Store.ReadAsset(d.ID, shot.AssetID)
	if err != nil || !bytes.Equal(stored, data) || asset.Mime != "image/png" || shot.ScreenshotSHA256 != reviewBytesDigest(data) {
		t.Fatalf("wrong persisted screenshot: %+v %v", asset, err)
	}
	if current, err := s.Store.Snapshot(d.ID, 0); err != nil || hash(current) != hash(d) {
		t.Fatalf("staging changed Scene or revision: %v", err)
	}
	var record reviewCapture
	if err := s.Store.GetRecord(d.ID, "review-capture", reviewCaptureID(reviewCapture{d.ID, d.Revision, shot}), &record); err != nil || record.Screenshot != shot {
		t.Fatalf("internal capture binding missing: %+v %v", record, err)
	}
	if allowedRecord("review-capture") {
		t.Fatal("frontend may forge review-capture records")
	}
}

func TestReviewPreparationRequiresStagedExactRevisionBytesAndScene(t *testing.T) {
	s, d, data := reviewFixture(t)
	asset, err := s.Store.ImportAsset(d.ID, data, "unstaged test capture")
	if err != nil {
		t.Fatal(err)
	}
	scene, _ := reviewScene(d, d.Slides[0].ID)
	forged := ReviewScreenshot{d.Slides[0].ID, asset.ID, asset.SHA256, hash(scene)}
	input := WorkflowInput{BaseRevision: d.Revision, Review: &ReviewInput{Screenshots: []ReviewScreenshot{forged}}}
	if _, err := s.prepareReview(d.ID, input); err == nil || !strings.HasPrefix(err.Error(), "REVIEW_CAPTURE_UNSTAGED") {
		t.Fatalf("unstaged binding accepted: %v", err)
	}
	shot := stageTestReview(t, s, d, data)
	for _, tc := range []struct {
		name string
		edit func(*WorkflowInput)
	}{
		{"none", func(in *WorkflowInput) { in.Review = nil }},
		{"two", func(in *WorkflowInput) { in.Review.Screenshots = append(in.Review.Screenshots, shot) }},
		{"wrong slide", func(in *WorkflowInput) { in.SlideID = d.Slides[1].ID }},
		{"wrong digest", func(in *WorkflowInput) { in.Review.Screenshots[0].SceneDigest = strings.Repeat("0", 64) }},
		{"wrong asset", func(in *WorkflowInput) { in.Review.Screenshots[0].AssetID = "asset-spoof" }},
		{"prompt limit", func(in *WorkflowInput) { in.Prompt = strings.Repeat("字", 30001) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := WorkflowInput{BaseRevision: d.Revision, Review: &ReviewInput{Screenshots: []ReviewScreenshot{shot}}}
			tc.edit(&in)
			if _, err := s.prepareReview(d.ID, in); err == nil {
				t.Fatal("forged or unsupported input accepted")
			}
		})
	}
	input.Review.Screenshots[0] = shot
	input.Annotations = json.RawMessage("{\"untrusted\":\"base64-payload\"}")
	input.Snapshot = &domain.Deck{Title: "forged snapshot"}
	prepared, err := s.prepareReview(d.ID, input)
	if err != nil || prepared.Snapshot == nil || hash(*prepared.Snapshot) != hash(d) || prepared.Annotations != nil || prepared.Review == nil || prepared.Review.ProviderRevision != 0 {
		t.Fatalf("input was not frozen from owning project: %+v %v", prepared, err)
	}
	persisted := asJSON(prepared)
	if strings.Contains(persisted, base64.StdEncoding.EncodeToString(data)) || strings.Contains(persisted, "base64-payload") {
		t.Fatal("task input persisted image bytes")
	}
	p, _ := s.Store.Project(d.ID)
	if err := os.WriteFile(filepath.Join(p.Info.Directory, filepath.FromSlash(asset.Path)), []byte("corrupted immutable PNG"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.prepareReview(d.ID, input); err == nil || !strings.HasPrefix(err.Error(), "ASSET_HASH_MISMATCH") {
		t.Fatalf("tampered screenshot accepted: %v", err)
	}
}

func TestReviewSceneDigestTracksVisibleFrameThemeSlideAndAssetIdentity(t *testing.T) {
	s, d, data := reviewFixture(t)
	a, err := s.Store.ImportAsset(d.ID, data, "scene test resource")
	if err != nil {
		t.Fatal(err)
	}
	d.Assets = append(d.Assets, a)
	d.Slides[0].Nodes = append(d.Slides[0].Nodes, domain.Node{ID: "image-review", Type: "image", Role: "illustration", AssetID: a.ID, Box: domain.Box{X: 10, Y: 100, W: 80, H: 40}, Fit: "contain"})
	base, err := reviewScene(d, d.Slides[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*domain.Deck){
		"canvas":      func(d *domain.Deck) { d.Canvas.WidthPx++ },
		"theme":       func(d *domain.Deck) { d.Theme.BodyFont = "another font" },
		"frame":       func(d *domain.Deck) { d.Frame.FooterText = "new footer" },
		"text":        func(d *domain.Deck) { d.Slides[0].Nodes[0].Text = "different" },
		"notes":       func(d *domain.Deck) { d.Slides[0].Notes = []string{"local speaker note"} },
		"source refs": func(d *domain.Deck) { d.Slides[0].Nodes[0].SourceRefs = []string{"local-source"} },
		"asset":       func(d *domain.Deck) { d.Assets[0].SHA256 = strings.Repeat("0", 64) },
		"page number": func(d *domain.Deck) { d.Slides[0], d.Slides[1] = d.Slides[1], d.Slides[0] },
	} {
		t.Run(name, func(t *testing.T) {
			changed := domain.Clone(d)
			edit(&changed)
			scene, err := reviewScene(changed, base.Slide.ID)
			if err != nil || hash(scene) == hash(base) {
				t.Fatalf("visual identity change was lost: %v", err)
			}
		})
	}
	d.Assets[0].Provenance = "backend path must not be included"
	unchanged, _ := reviewScene(d, base.Slide.ID)
	if hash(unchanged) != hash(base) || strings.Contains(asJSON(unchanged), a.Path) {
		t.Fatal("model input leaked paths or included nonvisual provenance")
	}
}

func TestReviewReportRejectsShapeCommandsAndOutOfSlideNodeIDs(t *testing.T) {
	d := domain.Blank("质检报告")
	good := reviewModelReport{"已核对实际HTML截图，尚需人工检查。", []ReviewIssue{{"warning", "TEXT_SIZE", "正文较小", []string{d.Slides[0].Nodes[0].ID}, "增大正文字号"}}}
	for name, text := range map[string]string{
		"missing issues":     "{\"summary\":\"ok\"}",
		"null issues":        "{\"summary\":\"ok\",\"issues\":null}",
		"empty summary":      "{\"summary\":\" \",\"issues\":[]}",
		"scope":              strings.ReplaceAll(asJSON(good), d.Slides[0].Nodes[0].ID, "node-another-slide"),
		"severity":           strings.Replace(asJSON(good), "warning", "passed", 1),
		"trailing":           asJSON(good) + " null",
		"commands":           "{\"summary\":\"ok\",\"issues\":[],\"commands\":[]}",
		"null nodes":         strings.Replace(asJSON(good), "[\""+d.Slides[0].Nodes[0].ID+"\"]", "null", 1),
		"missing suggestion": strings.Replace(asJSON(good), "增大正文字号", "", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeReviewReport(text, d.Slides[0]); err == nil {
				t.Fatalf("invalid review accepted: %s", text)
			}
		})
	}
	if got, err := decodeReviewReport(asJSON(good), d.Slides[0]); err != nil || len(got.Issues) != 1 {
		t.Fatalf("valid report rejected: %+v %v", got, err)
	}
	if _, err := decodeReviewReport("{\"summary\":\"AI未发现问题，不等于人工通过。\",\"issues\":[]}", d.Slides[0]); err != nil {
		t.Fatalf("empty issue report rejected: %v", err)
	}
}
