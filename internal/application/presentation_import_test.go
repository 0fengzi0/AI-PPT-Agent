package application

import (
	"ai-ppt-agent/internal/domain"
	"ai-ppt-agent/internal/harness"
	"ai-ppt-agent/internal/storage"
	"ai-ppt-agent/internal/testfixture"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func importFixture(t *testing.T, s *Service, files map[string][]byte, pages ...int) (storage.ProjectInfo, harness.Task, Candidate) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"filename": "中文原稿.PPTX", "data": base64.StdEncoding.EncodeToString(testfixture.Zip(files)), "pages": pages})
	if pages == nil {
		raw, _ = json.Marshal(map[string]any{"filename": "中文原稿.PPTX", "data": base64.StdEncoding.EncodeToString(testfixture.Zip(files))})
	}
	result := s.Invoke("Import.Start", string(raw))
	if result.Error != nil {
		t.Fatal(result.Error)
	}
	b, _ := json.Marshal(result.Result)
	var started struct {
		Project storage.ProjectInfo `json:"project"`
		Task    harness.Task        `json:"task"`
	}
	if err := json.Unmarshal(b, &started); err != nil {
		t.Fatal(err)
	}
	task := awaitRun(t, s, started.Task.ID)
	if task.Status != "succeeded" {
		t.Fatalf("import failed: %s", task.Error)
	}
	var candidate Candidate
	if err := json.Unmarshal(task.Output, &candidate); err != nil {
		t.Fatal(err)
	}
	return started.Project, task, candidate
}

func TestPPTXImportCandidateEditUndoRestartAndExportDiagnostics(t *testing.T) {
	root := t.TempDir()
	s, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	files := testfixture.PPTXFiles()
	project, task, c := importFixture(t, s, files)
	if !task.Local || task.Requests != 0 || task.Images != 0 || task.EstimatedUSD != 0 || task.CostBasis != "local-no-model" {
		t.Fatalf("not a local task: %+v", task)
	}
	if c.Deck == nil || len(c.Deck.Slides) != 2 || c.ImportReport == nil || c.ImportReport.NativeNodes < 5 || len(c.Deck.Assets) != 1 {
		t.Fatalf("incomplete candidate: %+v", c)
	}
	initial, _ := s.Store.Snapshot(project.ID, 0)
	if initial.Revision != 1 || len(initial.Slides[0].Nodes) != 0 {
		t.Fatal("import applied without preview")
	}
	sources, err := s.Store.Records(project.ID, "source")
	if err != nil || len(sources) != 1 {
		t.Fatal(sources, err)
	}
	var source storage.SourceFile
	_ = json.Unmarshal(sources[0], &source)
	stored, _, err := s.Store.ReadSource(project.ID, source.ID)
	if err != nil || !bytes.Equal(stored, testfixture.Zip(files)) {
		t.Fatal("source copy differs", err)
	}
	for _, asset := range c.Deck.Assets {
		if _, _, err = s.Store.ReadAsset(project.ID, asset.ID); err != nil {
			t.Fatal(err)
		}
	}
	applied, err := s.applyPPTXImport(task, true)
	if err != nil {
		t.Fatal(err)
	}
	deck := applied.(domain.Deck)
	if deck.Revision != 2 {
		t.Fatal(deck.Revision)
	}
	var title domain.Node
	for _, n := range deck.Slides[0].Nodes {
		if n.Role == "title" {
			title = n
		}
	}
	text := "导入后修改：保留中文与数据 123.45%"
	deck, err = s.Store.Apply(project.ID, 2, []domain.Command{{Type: "SetText", SlideID: deck.Slides[0].ID, NodeID: title.ID, Text: &text}}, nil, "manual", "导入后改字")
	if err != nil {
		t.Fatal(err)
	}
	if deck.Slides[0].Nodes[1].ID != title.ID {
		t.Fatal("source order changed")
	}
	deck, err = s.Store.Restore(project.ID, 0, "undo")
	if err != nil {
		t.Fatal(err)
	}
	if deck.Slides[0].Nodes[1].Text != title.Text {
		t.Fatal("undo lost original content")
	}
	deck, err = s.Store.Restore(project.ID, 0, "redo")
	if err != nil || deck.Slides[0].Nodes[1].Text != text {
		t.Fatal("redo lost edit", err)
	}
	s.Close()
	s, err = New(root)
	if err != nil {
		t.Fatal(err)
	}
	deck, err = s.Store.Snapshot(project.ID, 0)
	if err != nil || deck.Slides[0].Nodes[1].Text != text {
		t.Fatal("restart lost imported text", err)
	}
	if _, _, err = s.Store.ReadSource(project.ID, source.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.Store.ReadAsset(project.ID, c.Deck.Assets[0].ID); err != nil {
		t.Fatal(err)
	}
	reports, err := s.Store.Records(project.ID, "pptx-import")
	if err != nil || len(reports) != 1 {
		t.Fatal("report did not persist", err)
	}
	preflight := s.Invoke("Export.Preflight", `{"projectId":"`+project.ID+`"}`)
	if preflight.Error != nil {
		t.Fatal(preflight.Error)
	}
	b, _ := json.Marshal(preflight.Result)
	if !bytes.Contains(b, []byte(`"importReports"`)) || !bytes.Contains(b, []byte(c.ImportReport.SHA256)) {
		t.Fatal("export omitted source report", string(b))
	}
}

func TestPPTXImportConsentConflictAndMissingAsset(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	files := testfixture.PPTXFiles()
	files["ppt/slides/slide7.xml"] = []byte(strings.Replace(string(files["ppt/slides/slide7.xml"]), "</p:sld>", "<p:timing/></p:sld>", 1))
	project, task, c := importFixture(t, s, files, 1)
	if !c.ImportReport.RequiresConsent {
		t.Fatal("loss not detected")
	}
	if _, err = s.applyPPTXImport(task, false); err == nil || !strings.Contains(err.Error(), "CONFIRMATION_REQUIRED") {
		t.Fatal("loss accepted without consent", err)
	}
	before, _ := s.Store.Snapshot(project.ID, 0)
	changed := domain.Clone(before)
	changed.Title = "等待时的用户修改"
	if _, err = s.Store.Replace(project.ID, 1, changed, "manual", "并发编辑"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.applyPPTXImport(task, true); err == nil || !strings.Contains(err.Error(), "REVISION_CONFLICT") {
		t.Fatal("late import replaced user edits", err)
	}
	current, _ := s.Store.Snapshot(project.ID, 0)
	if current.Title != changed.Title {
		t.Fatal("user edit overwritten")
	}
	project2, task2, c2 := importFixture(t, s, testfixture.PPTXFiles(), 1)
	asset := c2.Deck.Assets[0]
	if err = os.Remove(filepath.Join(project2.Directory, filepath.FromSlash(asset.Path))); err != nil {
		t.Fatal(err)
	}
	if _, err = s.applyPPTXImport(task2, true); err == nil || !strings.Contains(err.Error(), "ASSET_MISSING") {
		t.Fatal("missing image accepted", err)
	}
	initial, _ := s.Store.Snapshot(project2.ID, 0)
	if initial.Revision != 1 {
		t.Fatal("failed import changed revision")
	}
}

func TestInvalidImportCreatesNoProjectAndDoesNotAlterTemplatePolicy(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	files := testfixture.PPTXFiles()
	for _, params := range []map[string]any{
		{"filename": "旧.ppt", "data": base64.StdEncoding.EncodeToString(testfixture.Zip(files))},
		{"filename": "损坏.pptx", "data": base64.StdEncoding.EncodeToString([]byte("invalid"))},
		{"filename": "越界.pptx", "data": base64.StdEncoding.EncodeToString(testfixture.Zip(files)), "pages": []int{3}},
		{"filename": "重复.pptx", "data": base64.StdEncoding.EncodeToString(testfixture.Zip(files)), "pages": []int{1, 1}},
		{"filename": "参数.pptx", "data": "QQ==", "unexpected": true},
	} {
		raw, _ := json.Marshal(params)
		if reply := s.Invoke("Import.Start", string(raw)); reply.Error == nil {
			t.Fatal("invalid input accepted", params["filename"])
		}
	}
	projects, err := s.Store.List()
	if err != nil || len(projects) != 0 {
		t.Fatal("invalid import created project", projects, err)
	}
}
