package application

import (
	"ai-ppt-agent/internal/domain"
	"ai-ppt-agent/internal/harness"
	"ai-ppt-agent/internal/providers"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func awaitRun(t *testing.T, s *Service, id string) harness.Task {
	t.Helper()
	deadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(deadline) {
		task, e := s.Runs.Get(id)
		if e != nil {
			t.Fatal(e)
		}
		if task.Status != "running" && task.Status != "queued" {
			return task
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("run timeout")
	return harness.Task{}
}
func Test18PageWorkflowWithExplicitMockProvider(t *testing.T) {
	fixture := LessonDeck()
	var buffer bytes.Buffer
	png.Encode(&buffer, image.NewRGBA(image.Rect(0, 0, 64, 36)))
	var requests atomic.Int32
	var firstScene atomic.Bool
	var alwaysInvalid atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		var body map[string]json.RawMessage
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			http.Error(w, "bad", 400)
			return
		}
		if strings.HasSuffix(r.URL.Path, "images/generations") {
			json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"b64_json": base64.StdEncoding.EncodeToString(buffer.Bytes())}}})
			return
		}
		var messages []struct {
			Content json.RawMessage `json:"content"`
		}
		_ = json.Unmarshal(body["messages"], &messages)
		prompt := ""
		data := ""
		if len(messages) > 0 {
			if json.Unmarshal(messages[0].Content, &prompt) != nil {
				var parts []struct {
					Type     string `json:"type"`
					Text     string `json:"text"`
					ImageURL struct {
						URL string `json:"url"`
					} `json:"image_url"`
				}
				_ = json.Unmarshal(messages[0].Content, &parts)
				for _, p := range parts {
					prompt += p.Text
					if p.Type == "image_url" {
						data = p.ImageURL.URL
					}
				}
			}
		}
		answer := ""
		if strings.Contains(prompt, "只输出此字符串") {
			answer = strings.Split(prompt, "：")[1]
		} else if strings.Contains(prompt, "左上角方块") {
			raw, _ := base64.StdEncoding.DecodeString(strings.Split(data, ",")[1])
			im, _, _ := image.Decode(bytes.NewReader(raw))
			c := color.RGBAModel.Convert(im.At(10, 10)).(color.RGBA)
			if c.R > 200 && c.G > 150 {
				answer = "yellow"
			} else if c.R > 200 {
				answer = "red"
			} else if c.B > 150 {
				answer = "blue"
			} else {
				answer = "green"
			}
		} else if strings.Contains(prompt, "精确页数") {
			p := Plan{Title: fixture.Title, Audience: "高中", Theme: fixture.Theme, Pages: []PlanPage{}}
			for _, slide := range fixture.Slides {
				points := []string{}
				for _, n := range slide.Nodes {
					if n.Type == "text" && n.Role == "body" {
						points = append(points, n.Text)
					}
				}
				p.Pages = append(p.Pages, PlanPage{ID: slide.ID, Title: slide.Title, Points: points, Notes: slide.Notes, Design: "mock-only"})
			}
			answer = asJSON(p)
		} else if strings.Contains(prompt, "准确文案：") {
			var page PlanPage
			json.NewDecoder(strings.NewReader(strings.Split(prompt, "准确文案：")[1])).Decode(&page)
			for _, slide := range fixture.Slides {
				if slide.Title == page.Title {
					slide.ID = page.ID
					answer = asJSON(slide)
					break
				}
			}
			if !firstScene.Swap(true) || alwaysInvalid.Load() {
				answer = "{invalid JSON"
			}
		} else if strings.Contains(prompt, "基础页面：") {
			var d domain.Deck
			json.NewDecoder(strings.NewReader(strings.Split(prompt, "基础页面：")[1])).Decode(&d)
			var n domain.Node
			for _, node := range d.Slides[0].Nodes {
				if node.Role == "title" {
					n = node
				}
			}
			text := "AI修改候选"
			answer = asJSON(map[string]any{"commands": []domain.Command{{Type: "SetText", SlideID: d.Slides[0].ID, NodeID: n.ID, Text: &text}}, "explanation": "mock-only"})
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": answer}}}, "usage": map[string]int{"prompt_tokens": 5, "completion_tokens": 5}})
	}))
	defer server.Close()
	s, e := New(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	p, e := s.Store.Create("", fixture)
	if e != nil {
		t.Fatal(e)
	}
	for _, id := range []string{"llm", "vision", "image"} {
		mode := "chat-completions"
		cap := "text"
		if id == "vision" {
			cap = "vision"
		}
		if id == "image" {
			mode = "images"
			cap = "image"
		}
		if _, e = s.Providers.Save(providers.Config{ID: id, Name: "MOCK TEST ONLY", BaseURL: server.URL + "/proxy/v1", Model: "mock", Mode: mode, Timeout: 5}, "", false); e != nil {
			t.Fatal(e)
		}
		result, e := s.Providers.Test(context.Background(), id, cap)
		if e != nil || result.Status != "passed" {
			t.Fatalf("capability %s: %+v %v", id, result, e)
		}
	}
	input, e := s.prepareWorkflow(p.ID, "outline", WorkflowInput{Prompt: "将进酒18页授课PPT", PageCount: 18, BaseRevision: 1})
	if e != nil {
		t.Fatal(e)
	}
	task, e := s.Runs.Start(p.ID, "outline", input, harness.Limits{Requests: 3})
	if e != nil {
		t.Fatal(e)
	}
	task = awaitRun(t, s, task.ID)
	if task.Status != "succeeded" {
		t.Fatal(task.Error)
	}
	var outline struct {
		Plan Plan `json:"plan"`
	}
	json.Unmarshal(task.Output, &outline)
	if len(outline.Plan.Pages) != 18 {
		t.Fatal("wrong page count")
	}
	input, e = s.prepareWorkflow(p.ID, "generate", WorkflowInput{BaseRevision: 1, Plan: &outline.Plan})
	if e != nil {
		t.Fatal(e)
	}
	task, e = s.Runs.Start(p.ID, "generate", input, harness.Limits{Requests: 40, Images: 18})
	if e != nil {
		t.Fatal(e)
	}
	task = awaitRun(t, s, task.ID)
	if task.Status != "succeeded" {
		t.Fatal(task.Error)
	}
	if task.Requests != 37 || task.Images != 18 || len(task.Steps) != 36 {
		t.Fatalf("bad stage accounting: %d %d %d", task.Requests, task.Images, len(task.Steps))
	}
	var c Candidate
	json.Unmarshal(task.Output, &c)
	if c.Deck == nil || len(c.Deck.Slides) != 18 || c.Deck.Validate() != nil {
		t.Fatal("invalid candidate")
	}
	before, _ := s.Store.Snapshot(p.ID, 0)
	if before.Revision != 1 {
		t.Fatal("candidate overwrote project before apply")
	}
	reply := s.Invoke("Run.Apply", asJSON(map[string]string{"id": task.ID}))
	if reply.Error != nil {
		t.Fatal(reply.Error)
	}
	current, _ := s.Store.Snapshot(p.ID, 0)
	if current.Revision != 2 || len(current.Slides) != 18 {
		t.Fatal("apply failed")
	}
	input, e = s.prepareWorkflow(p.ID, "edit", WorkflowInput{Prompt: "修改当前页标题", BaseRevision: 2, Scope: &domain.Scope{SlideIDs: []string{current.Slides[0].ID}}})
	if e != nil {
		t.Fatal(e)
	}
	edit, e := s.Runs.Start(p.ID, "edit", input, harness.Limits{Requests: 3})
	if e != nil {
		t.Fatal(e)
	}
	edit = awaitRun(t, s, edit.ID)
	if edit.Status != "succeeded" {
		t.Fatal(edit.Error)
	}
	text := "用户刚刚修改"
	if _, e = s.Store.Apply(p.ID, 2, []domain.Command{{Type: "SetText", SlideID: current.Slides[0].ID, NodeID: current.Slides[0].Nodes[1].ID, Text: &text}}, nil, "manual", "concurrent"); e != nil {
		t.Fatal(e)
	}
	reply = s.Invoke("Run.Apply", asJSON(map[string]string{"id": edit.ID}))
	if reply.Error == nil || !strings.Contains(reply.Error.Message, "REVISION_CONFLICT") {
		t.Fatal("AI overwrote concurrent changes", reply)
	}
	// Unlimited budgets must not turn malformed output into unlimited retries
	// or a fabricated local success. One image plus three scene attempts.
	alwaysInvalid.Store(true)
	current, _ = s.Store.Snapshot(p.ID, 0)
	plan := outline.Plan
	plan.Pages = plan.Pages[:1]
	input, e = s.prepareWorkflow(p.ID, "generate", WorkflowInput{Plan: &plan, BaseRevision: current.Revision})
	if e != nil {
		t.Fatal(e)
	}
	broken, e := s.Runs.Start(p.ID, "generate", input, harness.Limits{RequestsUnlimited: true, ImagesUnlimited: true})
	if e != nil {
		t.Fatal(e)
	}
	broken = awaitRun(t, s, broken.ID)
	if broken.Status != "failed" || broken.Requests != 4 || broken.Images != 1 || len(broken.Steps) != 2 || broken.Steps[1].Status != "failed" || !strings.Contains(string(broken.Steps[1].Output), "rawResponse") {
		t.Fatalf("repair did not stop or preserve failure: %+v", broken)
	}
	t.Logf("MOCK ONLY: 18-page pipeline, %d HTTP requests, 36 persisted generation stages; real service quality NOT proven", requests.Load())
}
func TestAuthoredLessonFixtureIsValid(t *testing.T) {
	d := LessonDeck()
	if len(d.Slides) != 18 {
		t.Fatal("fixture page count")
	}
	if e := d.Validate(); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(fmt.Sprint(d.Slides[0].Notes), "人工") {
		t.Fatal("fixture must disclose authorship")
	}
}
func TestReconstructionAcceptsSlideAndDeckEnvelopes(t *testing.T) {
	d := LessonDeck()
	page := PlanPage{ID: "requested-slide", Title: d.Slides[0].Title}
	for _, node := range d.Slides[0].Nodes {
		if node.Type == "text" && node.Role == "body" {
			page.Points = append(page.Points, node.Text)
		}
	}
	for _, input := range []struct {
		name  string
		value any
	}{{"slide", d.Slides[0]}, {"deck envelope", d}} {
		t.Run(input.name, func(t *testing.T) {
			slide, err := decodeReconstructedSlide([]byte(asJSON(input.value)), page, d, "")
			if err != nil {
				t.Fatal(err)
			}
			if slide.ID != page.ID || slide.Title != page.Title {
				t.Fatalf("unexpected reconstructed slide identity: %+v", slide)
			}
		})
	}
}
func TestReconstructionCountsNativeTableTextAndPreservesPunctuation(t *testing.T) {
	d := domain.Blank("词义")
	page := PlanPage{Title: "词义", Points: []string{"“会须”：应当、定要。"}}
	slide := domain.Slide{Nodes: []domain.Node{
		{Type: "text", Text: "词义"},
		{Type: "table", Rows: [][]string{{"“会须”：", "应当、定要。"}}},
	}}
	if err := validateReconstruction(slide, page, d); err != nil {
		t.Fatal(err)
	}
	slide.Nodes[1].Rows[0][0] = "会须："
	if err := validateReconstruction(slide, page, d); err == nil {
		t.Fatal("exact quotation marks were silently dropped")
	}
}
func TestAnnotationsMustMatchPageRevisionGeometryAndScope(t *testing.T) {
	d := LessonDeck()
	slide := d.Slides[0]
	node := slide.Nodes[0].ID
	good := map[string]any{"slideId": slide.ID, "baseRevision": d.Revision, "type": "rect", "geometry": domain.Box{X: 10, Y: 10, W: 80, H: 60}, "nodeIds": []string{node}, "comment": "把这里改短", "screenshotHash": strings.Repeat("a", 64)}
	encode := func(v any) json.RawMessage { b, _ := json.Marshal([]any{v}); return b }
	in := WorkflowInput{Snapshot: &d, BaseRevision: d.Revision, Scope: &domain.Scope{SlideIDs: []string{slide.ID}, NodeIDs: []string{node}}, Annotations: encode(good)}
	if e := validateAnnotations(in); e != nil {
		t.Fatalf("valid annotation rejected: %v", e)
	}
	stale := map[string]any{}
	for k, v := range good {
		stale[k] = v
	}
	stale["baseRevision"] = d.Revision + 1
	in.Annotations = encode(stale)
	if e := validateAnnotations(in); e == nil || !strings.Contains(e.Error(), "ANNOTATION_REVISION_CONFLICT") {
		t.Fatalf("stale annotation not rejected: %v", e)
	}
	outside := map[string]any{}
	for k, v := range good {
		outside[k] = v
	}
	outside["nodeIds"] = []string{slide.Nodes[1].ID}
	in.Annotations = encode(outside)
	if e := validateAnnotations(in); e == nil || !strings.Contains(e.Error(), "ANNOTATION_SCOPE_VIOLATION") {
		t.Fatalf("out of scope node not rejected: %v", e)
	}
}
