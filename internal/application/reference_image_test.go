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
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func referenceTestPNG(t *testing.T, red uint8) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, 160, 90))
	for y := 0; y < 90; y++ {
		for x := 0; x < 160; x++ {
			im.SetRGBA(x, y, color.RGBA{red, 100, 80, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestUploadReferenceOneRevisionTargetScopeUndoAndReopen(t *testing.T) {
	root := t.TempDir()
	s, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	d := domain.Blank("手动参考图")
	second := domain.Clone(d).Slides[0]
	second.ID = domain.ID("slide")
	second.Title = "目标第二页"
	d.Slides = append(d.Slides, second)
	if _, err = s.Store.Create("", d); err != nil {
		t.Fatal(err)
	}
	input := map[string]any{"projectId": d.ID, "baseRevision": d.Revision, "slideId": second.ID, "filename": "手动参考.png", "data": base64.StdEncoding.EncodeToString(referenceTestPNG(t, 100))}
	r := s.Invoke("Reference.Import", asJSON(input))
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	next := r.Result.(domain.Deck)
	if next.Revision != 2 || len(next.Assets) != 1 || next.Slides[1].ReferenceImageAssetID != next.Assets[0].ID || next.Slides[1].Revision != second.Revision+1 {
		t.Fatal("reference registration was not one revision", asJSON(next))
	}
	if asJSON(next.Slides[0]) != asJSON(d.Slides[0]) || asJSON(next.Slides[1].Nodes) != asJSON(second.Nodes) || next.Slides[1].Background != second.Background {
		t.Fatal("upload changed page content or an unrelated page")
	}
	for _, test := range []struct {
		key   string
		value any
	}{{"baseRevision", 1}, {"data", "bm90IGEgcGljdHVyZQ=="}, {"slideId", "missing"}} {
		bad := map[string]any{}
		for k, v := range input {
			bad[k] = v
		}
		bad["baseRevision"] = next.Revision
		bad[test.key] = test.value
		if result := s.Invoke("Reference.Import", asJSON(bad)); result.Error == nil {
			t.Fatalf("invalid upload accepted: %s", test.key)
		}
		current, _ := s.Store.Snapshot(d.ID, 0)
		if asJSON(current) != asJSON(next) {
			t.Fatal("failed upload partially changed scene")
		}
	}
	undo, err := s.Store.Restore(d.ID, 0, "undo")
	if err != nil || len(undo.Assets) != 0 || undo.Slides[1].ReferenceImageAssetID != "" {
		t.Fatal("one undo did not remove registration and binding", err)
	}
	redo, err := s.Store.Restore(d.ID, 0, "redo")
	if err != nil || len(redo.Assets) != 1 || redo.Slides[1].ReferenceImageAssetID != next.Assets[0].ID {
		t.Fatal("redo lost reference", err)
	}
	// Replace only this page's reference, including clearing old region geometry.
	redo.Slides[1].ReferenceRegion = &domain.Box{X: 0, Y: 0, W: 100, H: 100}
	redo, err = s.Store.Replace(d.ID, redo.Revision, redo, "manual", "reference region fixture")
	if err != nil {
		t.Fatal(err)
	}
	input["baseRevision"], input["data"] = redo.Revision, base64.StdEncoding.EncodeToString(referenceTestPNG(t, 190))
	r = s.Invoke("Reference.Import", asJSON(input))
	if r.Error != nil {
		t.Fatal(r.Error)
	}
	replaced := r.Result.(domain.Deck)
	if replaced.Slides[1].ReferenceImageAssetID == next.Assets[0].ID || replaced.Slides[1].ReferenceRegion != nil || len(replaced.Assets) != 2 {
		t.Fatal("replacement reused stale source or region")
	}
	s.Close()
	s, err = New(root)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := s.Store.Snapshot(d.ID, 0)
	if err != nil || asJSON(reopened) != asJSON(replaced) {
		t.Fatal("reference did not survive service restart", err)
	}
	if _, _, err = s.Store.ReadAsset(d.ID, reopened.Slides[1].ReferenceImageAssetID); err != nil {
		t.Fatal(err)
	}
}

func TestReferenceGenerationUsesOnlyImageAndCandidateConflict(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	d := domain.Blank("提示词参考图")
	if _, err = s.Store.Create("", d); err != nil {
		t.Fatal(err)
	}
	pixels := referenceTestPNG(t, 210)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/proxy/v1/images/generations" {
			t.Errorf("unexpected provider endpoint: %s", r.URL.Path)
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		prompt, _ := body["prompt"].(string)
		if !strings.Contains(prompt, "Connection capability test") && (!strings.Contains(prompt, "米白水墨") || strings.Contains(prompt, d.Title)) {
			t.Error("prompt was lost or unapproved page contents were sent")
		}
		json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"b64_json": base64.StdEncoding.EncodeToString(pixels)}}})
	}))
	defer server.Close()
	if _, err = s.Providers.Save(providers.Config{ID: "image", Name: "local mock only", BaseURL: server.URL + "/proxy/v1", Model: "mock", Mode: "images", Timeout: 5}, "", false); err != nil {
		t.Fatal(err)
	}
	input := WorkflowInput{BaseRevision: 1, SlideID: d.Slides[0].ID, Prompt: "米白水墨，16:9 封面"}
	if _, err = s.prepareWorkflow(d.ID, "reference", input); err == nil || !strings.Contains(err.Error(), "CAPABILITY_UNVERIFIED") || calls.Load() != 0 {
		t.Fatal("unverified image connection used", err)
	}
	if result, _ := s.Providers.Test(context.Background(), "image", "image"); result.Status != "passed" {
		t.Fatal(result)
	}
	prepared, err := s.prepareWorkflow(d.ID, "reference", input)
	if err != nil || len(prepared.Connections) != 1 || prepared.Connections[0].ID != "image" {
		t.Fatal("reference required unrelated text/vision connections", err)
	}
	start := func(limits harness.Limits) harness.Task {
		t.Helper()
		r := s.Invoke("Run.Start", asJSON(map[string]any{"projectId": d.ID, "kind": "reference", "input": map[string]any{"baseRevision": 1, "slideId": input.SlideID, "prompt": input.Prompt}, "limits": limits}))
		if r.Error != nil {
			t.Fatal(r.Error)
		}
		return awaitRun(t, s, r.Result.(harness.Task).ID)
	}
	blocked := start(harness.Limits{Requests: 1, Images: 0})
	if blocked.Status != "failed" || calls.Load() != 1 || blocked.Requests != 0 || blocked.Images != 0 {
		t.Fatal("zero image budget called provider", blocked)
	}
	task := start(harness.Limits{Requests: 1, Images: 1})
	if task.Status != "succeeded" || task.Requests != 1 || task.Images != 1 || calls.Load() != 2 || len(task.Steps) != 1 {
		t.Fatal("wrong generation accounting", task)
	}
	var candidate Candidate
	json.Unmarshal(task.Output, &candidate)
	if candidate.Deck == nil || candidate.ReviewStatus != "unchecked" || candidate.Deck.Slides[0].ReferenceImageAssetID == "" || asJSON(candidate.Deck.Slides[0].Nodes) != asJSON(d.Slides[0].Nodes) {
		t.Fatal("generation rebuilt page contents or lost reference")
	}
	current, _ := s.Store.Snapshot(d.ID, 0)
	if asJSON(current) != asJSON(d) {
		t.Fatal("candidate auto-applied before user selection")
	}
	if r := s.Invoke("Run.Preview", asJSON(map[string]string{"id": task.ID})); r.Error != nil || r.Result.(map[string]any)["conflict"] != false {
		t.Fatal("candidate cannot be previewed", r)
	}
	if r := s.Invoke("Run.Apply", asJSON(map[string]string{"id": task.ID})); r.Error != nil {
		t.Fatal(r.Error)
	}
	current, _ = s.Store.Snapshot(d.ID, 0)
	if current.Revision != 2 || current.Slides[0].ReferenceImageAssetID != candidate.Deck.Slides[0].ReferenceImageAssetID {
		t.Fatal("reference candidate did not apply")
	}
	if r := s.Invoke("Run.Apply", asJSON(map[string]string{"id": task.ID})); r.Error == nil || !strings.Contains(r.Error.Message, "REVISION_CONFLICT") {
		t.Fatal("stale candidate overwrote scene", r)
	}
	if r := s.Invoke("Run.Preview", asJSON(map[string]string{"id": task.ID})); r.Error != nil || r.Result.(map[string]any)["conflict"] != true {
		t.Fatal("stale preview did not show conflict", r)
	}
	undo, err := s.Store.Restore(d.ID, 0, "undo")
	if err != nil || len(undo.Assets) != 0 || undo.Slides[0].ReferenceImageAssetID != "" {
		t.Fatal("reference candidate not undoable", err)
	}
}
