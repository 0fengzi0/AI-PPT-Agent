package application

import (
	"ai-ppt-agent/internal/domain"
	"ai-ppt-agent/internal/harness"
	"ai-ppt-agent/internal/providers"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type reviewMockRequest struct {
	Prompt string
	Images [][]byte
}

type reviewMockState struct {
	Calls    atomic.Int32
	Requests chan reviewMockRequest
}

func reviewMockAnswer(w http.ResponseWriter, text string) {
	_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": text}}}, "usage": map[string]int{"prompt_tokens": 123, "completion_tokens": 45}})
}

// All connections and credentials are scoped to reviewFixture's temporary
// catalog. Both the capability probe and model call go only to this HTTP mock.
func reviewVisionMock(t *testing.T, s *Service, handler func(http.ResponseWriter, *http.Request, reviewMockRequest)) *reviewMockState {
	t.Helper()
	state := &reviewMockState{Requests: make(chan reviewMockRequest, 16)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/test-prefix/v1/chat/completions" {
			t.Errorf("wrong mock endpoint: %s %s", r.Method, r.URL.Path)
			http.Error(w, "wrong endpoint", http.StatusBadRequest)
			return
		}
		var body struct {
			Messages []struct {
				Content []struct {
					Type     string `json:"type"`
					Text     string `json:"text"`
					ImageURL struct {
						URL string `json:"url"`
					} `json:"image_url"`
				} `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("invalid mock request: %v", err)
			http.Error(w, "invalid body", http.StatusBadRequest)
			return
		}
		input := reviewMockRequest{}
		for _, message := range body.Messages {
			for _, part := range message.Content {
				input.Prompt += part.Text
				if part.Type == "image_url" {
					header, value, ok := strings.Cut(part.ImageURL.URL, ",")
					data, err := base64.StdEncoding.DecodeString(value)
					if !ok || header != "data:image/png;base64" || err != nil {
						t.Error("mock received a URL or malformed image instead of PNG pixels")
						http.Error(w, "invalid image", http.StatusBadRequest)
						return
					}
					input.Images = append(input.Images, data)
				}
			}
		}
		if strings.Contains(input.Prompt, "图片中左上角方块") {
			if len(input.Images) != 1 {
				t.Error("vision probe omitted its pixels")
				return
			}
			img, err := png.Decode(bytes.NewReader(input.Images[0]))
			if err != nil {
				t.Error(err)
				return
			}
			c := color.RGBAModel.Convert(img.At(10, 10)).(color.RGBA)
			answer := "green"
			if c.R > 200 && c.G > 150 {
				answer = "yellow"
			} else if c.R > 200 {
				answer = "red"
			} else if c.B > 150 {
				answer = "blue"
			}
			reviewMockAnswer(w, answer)
			return
		}
		state.Calls.Add(1)
		state.Requests <- input
		handler(w, r, input)
	}))
	t.Cleanup(server.Close)
	_, err := s.Providers.Save(providers.Config{ID: "vision", Name: "REVIEW ISOLATED MOCK", BaseURL: server.URL + "/test-prefix/v1", Model: "mock-vision", Mode: "chat-completions", Timeout: 5}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.Providers.Test(context.Background(), "vision", "vision")
	if err != nil || result.Status != "passed" {
		t.Fatalf("local mock vision probe failed: %+v %v", result, err)
	}
	return state
}

func reviewWaitIdle(t *testing.T, s *Service, project string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if err := s.Runs.WithProjectIdle(project, func() error { return nil }); err == nil {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("review worker did not finish")
}

func TestReviewPreparationPreservesConfirmedProviderRevisionAndRejectsChangedProvider(t *testing.T) {
	s, d, data := reviewFixture(t)
	mock := reviewVisionMock(t, s, func(w http.ResponseWriter, _ *http.Request, _ reviewMockRequest) {
		reviewMockAnswer(w, asJSON(reviewModelReport{"unused mock response", []ReviewIssue{}}))
	})
	config, err := s.Providers.Config("vision")
	if err != nil || config.Revision < 1 {
		t.Fatalf("mock provider has no saved revision: %+v %v", config, err)
	}
	shot := stageTestReview(t, s, d, data)
	input := WorkflowInput{BaseRevision: d.Revision, Review: &ReviewInput{Screenshots: []ReviewScreenshot{shot}, ProviderRevision: config.Revision}}
	prepared, err := s.prepareReview(d.ID, input)
	if err != nil || prepared.Review == nil || prepared.Review.ProviderRevision != config.Revision || prepared.Snapshot == nil || hash(*prepared.Snapshot) != hash(d) {
		t.Fatalf("confirmed provider revision was not preserved: %+v %v", prepared, err)
	}
	config.Model = "mock-vision-changed-after-confirmation"
	changed, err := s.Providers.Save(config, "", false)
	if err != nil || changed.Revision <= config.Revision {
		t.Fatalf("could not change isolated provider revision: %+v %v", changed, err)
	}
	if _, err := s.prepareReview(d.ID, input); err == nil || !strings.HasPrefix(err.Error(), "PROVIDER_CONFIG_CHANGED") {
		t.Fatalf("changed provider accepted after user confirmation: %v", err)
	}
	if _, err := s.prepareWorkflow(d.ID, "review", input); err == nil || !strings.HasPrefix(err.Error(), "PROVIDER_CONFIG_CHANGED") {
		t.Fatalf("workflow accepted a changed provider: %v", err)
	}
	if mock.Calls.Load() != 0 {
		t.Fatal("preparation sent a review request")
	}
}

func TestReviewExecutionRejectsChangedProviderBeforeCountingOrNetwork(t *testing.T) {
	s, d, data := reviewFixture(t)
	mock := reviewVisionMock(t, s, func(w http.ResponseWriter, _ *http.Request, _ reviewMockRequest) {
		reviewMockAnswer(w, asJSON(reviewModelReport{"unused mock response", []ReviewIssue{}}))
	})
	config, err := s.Providers.Config("vision")
	if err != nil {
		t.Fatal(err)
	}
	shot := stageTestReview(t, s, d, data)
	input, err := s.prepareWorkflow(d.ID, "review", WorkflowInput{BaseRevision: d.Revision, Review: &ReviewInput{Screenshots: []ReviewScreenshot{shot}, ProviderRevision: config.Revision}})
	if err != nil {
		t.Fatal(err)
	}
	if input.Review.ProviderRevision != config.Revision {
		t.Fatal("workflow lost the confirmed provider revision")
	}
	config.Model = "mock-vision-changed-after-preparation"
	if _, err := s.Providers.Save(config, "", false); err != nil {
		t.Fatal(err)
	}
	task, err := s.Runs.Start(d.ID, "review", input, harness.Limits{Requests: 1})
	if err != nil {
		t.Fatal(err)
	}
	task = awaitRun(t, s, task.ID)
	if task.Status != "failed" || !strings.HasPrefix(task.Error, "PROVIDER_CONFIG_CHANGED") || task.Requests != 0 || len(task.Steps) != 0 || mock.Calls.Load() != 0 {
		t.Fatalf("changed provider reached charged review step: %+v", task)
	}
}

func TestReviewWorkflowSendsActualPNGAndPreviewIsReadOnlyAndStaleAware(t *testing.T) {
	s, d, data := reviewFixture(t)
	const privateNote = "review-private-notes-sentinel"
	const privateSource = "review-local-source-sentinel"
	d.Slides[0].Notes = []string{privateNote}
	for i := range d.Slides[0].Nodes {
		d.Slides[0].Nodes[i].SourceRefs = []string{privateSource + "/" + d.Slides[0].Nodes[i].ID}
	}
	var err error
	d, err = s.Store.Replace(d.ID, d.Revision, d, "manual", "添加本地备注及来源引用")
	if err != nil {
		t.Fatal(err)
	}
	model := reviewModelReport{"这是AI对HTML截图的检查，仍需人工确认。", []ReviewIssue{{"warning", "READABILITY", "标题可读性需要人工复核", []string{d.Slides[0].Nodes[0].ID}, "在实际演示尺寸下确认文字对比度"}}}
	mock := reviewVisionMock(t, s, func(w http.ResponseWriter, _ *http.Request, _ reviewMockRequest) { reviewMockAnswer(w, asJSON(model)) })
	config, err := s.Providers.Config("vision")
	if err != nil {
		t.Fatal(err)
	}
	stage := s.Invoke("Review.Stage", asJSON(reviewStageRequest(d, data)))
	if stage.Error != nil {
		t.Fatal(stage.Error)
	}
	var shot ReviewScreenshot
	if err := json.Unmarshal([]byte(asJSON(stage.Result)), &shot); err != nil {
		t.Fatal(err)
	}
	scene, err := reviewScene(d, shot.SlideID)
	if err != nil || shot.SceneDigest != hash(scene) {
		t.Fatalf("capture no longer binds the original Scene: %+v %v", shot, err)
	}
	input := WorkflowInput{Prompt: "检查准确文案与标点、对比度", BaseRevision: d.Revision, SlideID: shot.SlideID, Review: &ReviewInput{Screenshots: []ReviewScreenshot{shot}, ProviderRevision: config.Revision}}
	start := s.Invoke("Run.Start", asJSON(map[string]any{"projectId": d.ID, "kind": "review", "input": map[string]any{"prompt": input.Prompt, "baseRevision": input.BaseRevision, "review": input.Review}, "limits": harness.Limits{Requests: 1}}))
	if start.Error != nil {
		t.Fatal(start.Error)
	}
	var started harness.Task
	_ = json.Unmarshal([]byte(asJSON(start.Result)), &started)
	task := awaitRun(t, s, started.ID)
	if task.Status != "succeeded" || task.Requests != 1 || task.Images != 0 || len(task.Steps) != 1 || task.Steps[0].ID != shot.SlideID+".review" || mock.Calls.Load() != 1 {
		t.Fatalf("review failed or made extra calls: %+v", task)
	}
	request := <-mock.Requests
	if len(request.Images) != 1 || !bytes.Equal(request.Images[0], data) {
		t.Fatal("vision model did not receive the exact staged PNG")
	}
	for _, want := range []string{"presentation-review", d.Slides[0].Nodes[0].Text, d.Slides[0].Nodes[0].ID, shot.ScreenshotSHA256, shot.SceneDigest, "不能推断全篇一致性", "不等于人工通过"} {
		if !strings.Contains(request.Prompt, want) {
			t.Errorf("review prompt missing %q", want)
		}
	}
	for _, hidden := range []string{privateNote, privateSource, `"notes":`, `"sourceRefs":`} {
		if strings.Contains(request.Prompt, hidden) {
			t.Errorf("review prompt leaked local-only content %q", hidden)
		}
	}
	if strings.Contains(string(task.Input), base64.StdEncoding.EncodeToString(data)) {
		t.Fatal("task input persisted screenshot bytes")
	}
	var frozen WorkflowInput
	if err := json.Unmarshal(task.Input, &frozen); err != nil || frozen.Snapshot == nil || hash(*frozen.Snapshot) != hash(d) || frozen.Review == nil || frozen.Review.ProviderRevision != config.Revision {
		t.Fatalf("model prompt sanitization changed frozen Scene or provider revision: %+v %v", frozen, err)
	}
	var report ReviewResult
	if err := json.Unmarshal(task.Output, &report); err != nil || report.BaseRevision != d.Revision || len(report.Slides) != 1 || report.Slides[0].ReviewScreenshot != shot || report.HTMLVisual != "ai-reviewed" || report.NativeVisual != "unchecked" || report.OfficeEditing != "unchecked" {
		t.Fatalf("incorrect report: %+v %v", report, err)
	}
	var step reviewStepOutput
	if err := json.Unmarshal(task.Steps[0].Output, &step); err != nil || step.RawResponse != asJSON(model) || step.Usage.Input != 123 || step.Usage.Output != 45 || !validReviewDigest(step.PromptSHA256) || len(step.Screenshots) != 1 || step.Screenshots[0] != shot {
		t.Fatalf("successful checkpoint lost evidence: %+v %v", step, err)
	}
	preview := s.Invoke("Run.Preview", asJSON(map[string]any{"id": task.ID}))
	if preview.Error != nil {
		t.Fatal(preview.Error)
	}
	var got ReviewPreview
	_ = json.Unmarshal([]byte(asJSON(preview.Result)), &got)
	if got.Stale || got.CurrentRevision != d.Revision || got.Report.HTMLVisual != "ai-reviewed" {
		t.Fatalf("fresh report preview wrong: %+v", got)
	}
	if apply := s.Invoke("Run.Apply", asJSON(map[string]any{"id": task.ID})); apply.Error == nil || apply.Error.Code != "RUN_NOT_APPLICABLE" {
		t.Fatalf("read-only report was applicable: %+v", apply)
	}
	if current, err := s.Store.Snapshot(d.ID, 0); err != nil || hash(current) != hash(d) {
		t.Fatalf("review changed Scene or revision: %v", err)
	}
	// Same-revision Scene corruption must be detected independently of the
	// revision number when deciding whether a saved report is stale.
	p, _ := s.Store.Project(d.ID)
	changed := domain.Clone(d)
	changed.Frame.FooterText = "different rendered footer"
	if _, err := p.DB.Exec("UPDATE revisions SET payload=? WHERE revision=?", []byte(asJSON(changed)), d.Revision); err != nil {
		t.Fatal(err)
	}
	value, err := s.previewReview(task)
	if err != nil || !value.(ReviewPreview).Stale {
		t.Fatalf("same-revision Scene change accepted as fresh: %+v %v", value, err)
	}
	if _, err := p.DB.Exec("UPDATE revisions SET payload=? WHERE revision=?", []byte(asJSON(d)), d.Revision); err != nil {
		t.Fatal(err)
	}
	changed = domain.Clone(d)
	changed.Slides[0].Nodes[0].Text = "人工更新后的文案"
	current, err := s.Store.Replace(d.ID, d.Revision, changed, "manual", "测试报告过期")
	if err != nil {
		t.Fatal(err)
	}
	value, err = s.previewReview(task)
	if err != nil || !value.(ReviewPreview).Stale || value.(ReviewPreview).CurrentRevision != current.Revision {
		t.Fatalf("edited Scene report was not stale: %+v %v", value, err)
	}
	if _, err := s.prepareReview(d.ID, input); err == nil || !strings.HasPrefix(err.Error(), "REVISION_CONFLICT") {
		t.Fatalf("old capture accepted for current page: %v", err)
	}
}

func TestReviewInvalidOutputPersistsEvidenceAndOnlyManualRetryCallsAgain(t *testing.T) {
	s, d, data := reviewFixture(t)
	var repaired atomic.Bool
	bad := reviewModelReport{"错误引用另一个页面", []ReviewIssue{{"warning", "OUTSIDE_SCOPE", "不可引用另一页", []string{d.Slides[1].Nodes[0].ID}, "检查当前页"}}}
	good := reviewModelReport{"AI未发现当前截图的问题，仍需人工确认。", []ReviewIssue{}}
	mock := reviewVisionMock(t, s, func(w http.ResponseWriter, _ *http.Request, _ reviewMockRequest) {
		if repaired.Load() {
			reviewMockAnswer(w, asJSON(good))
		} else {
			reviewMockAnswer(w, asJSON(bad))
		}
	})
	shot := stageTestReview(t, s, d, data)
	in, err := s.prepareWorkflow(d.ID, "review", WorkflowInput{BaseRevision: d.Revision, Review: &ReviewInput{Screenshots: []ReviewScreenshot{shot}}})
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.Runs.Start(d.ID, "review", in, harness.Limits{Requests: 1})
	if err != nil {
		t.Fatal(err)
	}
	task = awaitRun(t, s, task.ID)
	if task.Status != "failed" || !strings.HasPrefix(task.Error, "REVIEW_OUTPUT_SCOPE_DENIED") || mock.Calls.Load() != 1 || len(task.Steps) != 1 || task.Steps[0].Status != "failed" || task.Requests != 1 {
		t.Fatalf("invalid output was repaired, cached or lost: %+v", task)
	}
	var evidence struct {
		RawResponse  string             `json:"rawResponse"`
		Usage        providers.Usage    `json:"usage"`
		PromptSHA256 string             `json:"promptSHA256"`
		Screenshots  []ReviewScreenshot `json:"screenshots"`
	}
	if err := json.Unmarshal(task.Steps[0].Output, &evidence); err != nil || evidence.RawResponse != asJSON(bad) || evidence.Usage.Input != 123 || evidence.Usage.Output != 45 || !validReviewDigest(evidence.PromptSHA256) || len(evidence.Screenshots) != 1 || evidence.Screenshots[0] != shot {
		t.Fatalf("invalid model response evidence lost: %+v %v", evidence, err)
	}
	if _, err := s.previewReview(task); err == nil || !strings.HasPrefix(err.Error(), "RUN_NOT_COMPLETE") {
		t.Fatalf("failed report was previewable: %v", err)
	}
	repaired.Store(true)
	reviewWaitIdle(t, s, d.ID)
	work, err := workflowRetryWork(task)
	if err != nil || work.Requests != 1 || work.Images != 0 {
		t.Fatalf("retry planner did not grant one remaining vision call: %+v %v", work, err)
	}
	if _, err = s.Runs.Retry(task.ID, false, nil); err != nil {
		t.Fatal(err)
	}
	task = awaitRun(t, s, task.ID)
	if task.Status != "succeeded" || mock.Calls.Load() != 2 || task.Requests != 2 || task.Images != 0 || task.RetryCount != 1 || task.Steps[0].Attempt != 2 || task.Steps[0].CacheHit {
		t.Fatalf("manual retry failed or reused invalid output: %+v", task)
	}
	if current, err := s.Store.Snapshot(d.ID, 0); err != nil || hash(current) != hash(d) {
		t.Fatalf("report retry modified Scene: %v", err)
	}
}

func TestReviewExecutionRejectsTamperedFrozenInputBeforeCountingOrNetwork(t *testing.T) {
	s, d, data := reviewFixture(t)
	mock := reviewVisionMock(t, s, func(w http.ResponseWriter, _ *http.Request, _ reviewMockRequest) {
		reviewMockAnswer(w, asJSON(reviewModelReport{"unused mock response", []ReviewIssue{}}))
	})
	shot := stageTestReview(t, s, d, data)
	input, err := s.prepareWorkflow(d.ID, "review", WorkflowInput{BaseRevision: d.Revision, Review: &ReviewInput{Screenshots: []ReviewScreenshot{shot}}})
	if err != nil {
		t.Fatal(err)
	}
	input.Snapshot.Slides[0].Nodes[0].Text = "tampered persisted Scene"
	task, err := s.Runs.Start(d.ID, "review", input, harness.Limits{Requests: 1})
	if err != nil {
		t.Fatal(err)
	}
	task = awaitRun(t, s, task.ID)
	if task.Status != "failed" || !strings.HasPrefix(task.Error, "REVIEW_SCENE_CHANGED") || task.Requests != 0 || len(task.Steps) != 0 || mock.Calls.Load() != 0 {
		t.Fatalf("tampered frozen Scene reached charged provider step: %+v", task)
	}
}

func TestReviewCancellationRequiresExplicitUnknownOutcomeRetry(t *testing.T) {
	s, d, data := reviewFixture(t)
	var retryReady atomic.Bool
	release := make(chan struct{})
	mock := reviewVisionMock(t, s, func(w http.ResponseWriter, r *http.Request, _ reviewMockRequest) {
		if retryReady.Load() {
			reviewMockAnswer(w, asJSON(reviewModelReport{"AI检查已返回，仍需人工核对。", []ReviewIssue{}}))
			return
		}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	})
	t.Cleanup(func() { close(release) })
	shot := stageTestReview(t, s, d, data)
	in, err := s.prepareWorkflow(d.ID, "review", WorkflowInput{BaseRevision: d.Revision, Review: &ReviewInput{Screenshots: []ReviewScreenshot{shot}}})
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.Runs.Start(d.ID, "review", in, harness.Limits{Requests: 1})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-mock.Requests:
	case <-time.After(5 * time.Second):
		t.Fatal("review never sent its screenshot")
	}
	if err := s.Runs.Cancel(task.ID); err != nil {
		t.Fatal(err)
	}
	task = awaitRun(t, s, task.ID)
	if task.Status != "cancelled" || task.Requests != 1 || task.Images != 0 || len(task.Steps) != 1 || task.Steps[0].Status != "outcome_unknown" || !strings.Contains(string(task.Steps[0].Output), shot.ScreenshotSHA256) {
		t.Fatalf("cancelled request lost usage or unknown outcome evidence: %+v", task)
	}
	reviewWaitIdle(t, s, d.ID)
	if _, err := s.Runs.Retry(task.ID, false, nil); err == nil || !strings.HasPrefix(err.Error(), "OUTCOME_UNKNOWN") || mock.Calls.Load() != 1 {
		t.Fatalf("unknown outcome retried without confirmation: %v", err)
	}
	retryReady.Store(true)
	if _, err := s.Runs.Retry(task.ID, true, nil); err != nil {
		t.Fatal(err)
	}
	task = awaitRun(t, s, task.ID)
	if task.Status != "succeeded" || task.Requests != 2 || task.RetryCount != 1 || !task.RetryConfirmedUnknown || task.Steps[0].Attempt != 2 || mock.Calls.Load() != 2 {
		t.Fatalf("explicit unknown outcome retry failed: %+v", task)
	}
}

func TestReviewBudgetExhaustionDoesNotSendAnotherRequest(t *testing.T) {
	s, d, data := reviewFixture(t)
	mock := reviewVisionMock(t, s, func(w http.ResponseWriter, _ *http.Request, _ reviewMockRequest) {
		reviewMockAnswer(w, "{\"summary\":\"缺少问题数组\"}")
	})
	shot := stageTestReview(t, s, d, data)
	in, err := s.prepareWorkflow(d.ID, "review", WorkflowInput{BaseRevision: d.Revision, Review: &ReviewInput{Screenshots: []ReviewScreenshot{shot}}})
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.Runs.Start(d.ID, "review", in, harness.Limits{Requests: 1})
	if err != nil {
		t.Fatal(err)
	}
	task = awaitRun(t, s, task.ID)
	if task.Status != "failed" || task.Requests != 1 || mock.Calls.Load() != 1 {
		t.Fatalf("initial invalid response was not bounded to one call: %+v", task)
	}
	reviewWaitIdle(t, s, d.ID)
	if _, err := s.Runs.Resume(task.ID, false); err != nil {
		t.Fatal(err)
	}
	task = awaitRun(t, s, task.ID)
	if task.Status != "failed" || !strings.HasPrefix(task.Error, "BUDGET_EXCEEDED") || task.Requests != 1 || mock.Calls.Load() != 1 {
		t.Fatalf("exhausted budget sent another review request: %+v", task)
	}
}
