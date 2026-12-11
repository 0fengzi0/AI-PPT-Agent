package application

import (
	"ai-ppt-agent/internal/domain"
	"ai-ppt-agent/internal/harness"
	"ai-ppt-agent/internal/providers"
	"ai-ppt-agent/internal/skills"
	"ai-ppt-agent/internal/storage"
	"ai-ppt-agent/schemas"
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Dialogs interface {
	Directory(string) (string, error)
	OpenProject() (string, error)
	Save(string, string) (string, error)
}
type Service struct {
	Store     *storage.Store
	Providers *providers.Manager
	Runs      *harness.Runner
	Skills    *skills.Registry
	Dialogs   Dialogs
	mu        sync.Mutex
	projectMu sync.RWMutex
	uploads   map[string]*Upload
}
type Upload struct {
	ImportReports []json.RawMessage
	Project       string
	Revision      int
	Format        string
	Path          string
	Bytes         []byte
	Next          int
	SHA           string
	Size          int
	Created       time.Time
}
type Response struct {
	Result any       `json:"result,omitempty"`
	Error  *APIError `json:"error,omitempty"`
}
type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func New(root string) (*Service, error) {
	s, e := storage.New(root)
	if e != nil {
		return nil, e
	}
	service := &Service{Store: s, Providers: providers.New(s), uploads: map[string]*Upload{}}
	if e = service.initializeWorkflows(); e != nil {
		s.Close()
		return nil, e
	}
	service.Runs.SetRetryPlanner(workflowRetryWork)
	return service, nil
}
func (s *Service) Close() { s.Runs.Close(); s.Store.Close() }
func (s *Service) Invoke(method string, raw string) Response {
	// Deletion excludes foreground project mutations; the runner separately
	// guards background work and holds its launch lock until deletion finishes.
	switch strings.SplitN(method, ".", 2)[0] {
	case "Project", "Scene", "Asset", "Reference", "Review", "Record", "Export", "Run", "Template", "Import":
		if method == "Project.Delete" {
			s.projectMu.Lock()
			defer s.projectMu.Unlock()
		} else {
			s.projectMu.RLock()
			defer s.projectMu.RUnlock()
		}
	}
	v, e := s.invoke(method, []byte(raw))
	if e != nil {
		message := e.Error()
		code := strings.SplitN(message, ":", 2)[0]
		if len(code) > 60 || strings.Contains(code, " ") {
			code = "APPLICATION_ERROR"
		}
		return Response{Error: &APIError{code, message}}
	}
	return Response{Result: v}
}

type request struct {
	ID           string           `json:"id"`
	ProjectID    string           `json:"projectId"`
	Title        string           `json:"title"`
	Directory    string           `json:"directory"`
	Mode         string           `json:"mode"`
	BaseRevision int              `json:"baseRevision"`
	Revision     int              `json:"revision"`
	Commands     []domain.Command `json:"commands"`
	Deck         *domain.Deck     `json:"deck"`
	Data         string           `json:"data"`
	Filename     string           `json:"filename"`
	Kind         string           `json:"kind"`
	Value        json.RawMessage  `json:"value"`
	Format       string           `json:"format"`
	Size         int              `json:"size"`
	SHA          string           `json:"sha256"`
	Sequence     int              `json:"sequence"`
	ExportID     string           `json:"exportId"`
	DeleteFiles  bool             `json:"deleteFiles"`
	AllowLossy   bool             `json:"allowLossy"`
}

func (s *Service) invoke(method string, raw []byte) (any, error) {
	var r request
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	if e := json.Unmarshal(raw, &r); e != nil {
		return nil, e
	}
	if strings.HasPrefix(method, "Template.") {
		return s.templateInvoke(method, raw)
	}
	if strings.HasPrefix(method, "Skill.") {
		return s.skillInvoke(method, raw)
	}
	if (method == "Project.Create" || method == "Scene.Replace") && r.Deck != nil {
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(raw, &fields)
		if e := schemas.Validate(fields["deck"], ""); e != nil {
			return nil, e
		}
	}
	switch method {
	case "Import.Start":
		return s.startPPTXImport(raw)
	case "Review.Stage":
		if e := schemas.ValidatePresentationReview(raw, "#/$defs/captureRequest"); e != nil {
			return nil, e
		}
		return s.stageReview(raw)
	case "Reference.Import":
		return s.importReference(raw)
	case "Asset.PrepareReferences":
		return s.recoverAssets(raw, "references")
	case "Asset.CropSheet":
		return s.recoverAssets(raw, "crops")
	case "Run.List":
		if r.ProjectID == "" {
			return nil, fmt.Errorf("PROJECT_REQUIRED: 请先打开一个 PPT 项目查看任务")
		}
		if _, e := s.Store.Project(r.ProjectID); e != nil {
			return nil, e
		}
		return s.Runs.List(r.ProjectID)
	case "Run.Get":
		return s.Runs.Get(r.ID)
	case "Run.Preview":
		task, e := s.Runs.Get(r.ID)
		if e != nil {
			return nil, e
		}
		if task.Status != "succeeded" {
			return nil, fmt.Errorf("RUN_NOT_COMPLETE")
		}
		if task.Kind == "review" {
			return s.previewReview(task)
		}
		if task.Kind == "import-pptx" {
			return s.previewPPTXImport(task)
		}
		var c Candidate
		if e = json.Unmarshal(task.Output, &c); e != nil {
			return nil, e
		}
		var in WorkflowInput
		_ = json.Unmarshal(task.Input, &in)
		if in.Snapshot == nil {
			return nil, fmt.Errorf("SNAPSHOT_MISSING")
		}
		d := c.Deck
		if task.Kind == "edit" {
			next, e := domain.Apply(*in.Snapshot, c.BaseRevision, c.Commands, c.Scope)
			if e != nil {
				return nil, e
			}
			d = &next
		}
		if d == nil {
			return nil, fmt.Errorf("RUN_NOT_APPLICABLE")
		}
		current, e := s.Store.Snapshot(task.ProjectID, 0)
		if e != nil {
			return nil, e
		}
		return map[string]any{"deck": d, "currentRevision": current.Revision, "conflict": current.Revision != c.BaseRevision}, nil
	case "Run.Cancel":
		return true, s.Runs.Cancel(r.ID)
	case "Run.UpdateLimits":
		var v struct {
			ID     string         `json:"id"`
			Limits harness.Limits `json:"limits"`
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		return s.Runs.UpdateLimits(v.ID, v.Limits)
	case "Run.Resume", "Run.Retry":
		var v struct {
			ID                 string `json:"id"`
			Confirm            bool   `json:"confirmUnknown"`
			MaxRetries         *int   `json:"maxRetries"`
			ExpectedRetryCount *int   `json:"expectedRetryCount"`
		}
		if e := json.Unmarshal(raw, &v); e != nil {
			return nil, e
		}
		task, e := s.Runs.Get(v.ID)
		if e != nil {
			return nil, e
		}
		if _, e = s.Store.Project(task.ProjectID); e != nil {
			return nil, e
		}
		if method == "Run.Retry" {
			if v.ExpectedRetryCount != nil {
				return s.Runs.Retry(v.ID, v.Confirm, v.MaxRetries, *v.ExpectedRetryCount)
			}
			return s.Runs.Retry(v.ID, v.Confirm, v.MaxRetries)
		}
		return s.Runs.Resume(v.ID, v.Confirm)
	case "Run.Start":
		var envelope struct {
			Kind  string          `json:"kind"`
			Input json.RawMessage `json:"input"`
		}
		if e := json.Unmarshal(raw, &envelope); e != nil {
			return nil, e
		}
		if envelope.Kind == "reconstruct" {
			if e := schemas.ValidateReconstructionInput(envelope.Input); e != nil {
				return nil, e
			}
		}
		if envelope.Kind == "reference" {
			if e := schemas.ValidateReferenceImage(envelope.Input, "#/$defs/generationInput"); e != nil {
				return nil, e
			}
		}
		if envelope.Kind == "review" {
			if e := schemas.ValidatePresentationReview(envelope.Input, "#/$defs/runInput"); e != nil {
				return nil, e
			}
		}
		var v struct {
			ProjectID string         `json:"projectId"`
			Kind      string         `json:"kind"`
			Input     WorkflowInput  `json:"input"`
			Limits    harness.Limits `json:"limits"`
		}
		if e := json.Unmarshal(raw, &v); e != nil {
			return nil, e
		}
		input, e := s.prepareWorkflow(v.ProjectID, v.Kind, v.Input)
		if e != nil {
			return nil, e
		}
		return s.Runs.Start(v.ProjectID, v.Kind, input, v.Limits)
	case "Run.Apply":
		task, e := s.Runs.Get(r.ID)
		if e != nil {
			return nil, e
		}
		if task.Status != "succeeded" {
			return nil, fmt.Errorf("RUN_NOT_COMPLETE")
		}
		if task.Kind == "import-pptx" {
			return s.applyPPTXImport(task, r.AllowLossy)
		}
		var candidate Candidate
		if e = json.Unmarshal(task.Output, &candidate); e != nil {
			return nil, e
		}
		if (task.Kind == "generate" || task.Kind == "reconstruct" || task.Kind == "reference") && candidate.Deck != nil {
			return s.Store.Replace(task.ProjectID, candidate.BaseRevision, *candidate.Deck, "ai", "应用生成候选 "+task.ID)
		}
		if task.Kind == "edit" && len(candidate.Commands) > 0 {
			return s.Store.Apply(task.ProjectID, candidate.BaseRevision, candidate.Commands, candidate.Scope, "ai", "应用AI修改 "+task.ID)
		}
		return nil, fmt.Errorf("RUN_NOT_APPLICABLE")
	case "Provider.List":
		return s.Providers.List(), nil
	case "Provider.CopyTextToVision":
		return s.Providers.CopyTextToVision()
	case "Provider.Save":
		var v struct {
			Config providers.Config `json:"config"`
			Key    string           `json:"apiKey"`
			Clear  bool             `json:"clearKey"`
		}
		if e := json.Unmarshal(raw, &v); e != nil {
			return nil, e
		}
		return s.Providers.Save(v.Config, v.Key, v.Clear)
	case "Provider.Test":
		return s.Providers.Test(context.Background(), r.ID, r.Kind)
	case "Settings.Get":
		return s.Store.WorkspaceSettings()
	case "Settings.Save":
		var settings storage.WorkspaceSettings
		if e := json.Unmarshal(raw, &settings); e != nil {
			return nil, e
		}
		return s.Store.SaveWorkspaceSettings(settings.ProjectsDirectory)
	case "Project.List":
		return s.Store.List()
	case "Project.Delete":
		s.mu.Lock()
		for _, upload := range s.uploads {
			if upload.Project == r.ProjectID && time.Since(upload.Created) <= 15*time.Minute {
				s.mu.Unlock()
				return nil, fmt.Errorf("PROJECT_BUSY: 项目正在导出，请完成或取消导出后再删除")
			}
		}
		s.mu.Unlock()
		var result storage.DeleteResult
		err := s.Runs.WithProjectIdle(r.ProjectID, func() error {
			var e error
			result, e = s.Store.Delete(r.ProjectID, r.DeleteFiles, func(tx *sql.Tx) error {
				return s.Runs.DeleteProjectRecords(tx, r.ProjectID)
			})
			return e
		})
		return result, err
	case "Project.Create":
		if r.Mode != "" {
			return nil, fmt.Errorf("INVALID_INPUT: 不支持的项目创建模式")
		}
		d := domain.Blank(r.Title)
		if strings.TrimSpace(r.Title) == "" {
			d.Title = "未命名演示文稿"
		}
		if r.Deck != nil {
			d = *r.Deck
			d.ID = domain.ID("deck")
			d.Revision = 1
		}
		return s.Store.Create(r.Directory, d)
	case "Project.PickDirectory":
		if s.Dialogs == nil {
			return map[string]string{"directory": ""}, nil
		}
		dir, e := s.Dialogs.Directory("选择项目保存目录")
		return map[string]string{"directory": dir}, e
	case "Project.Open":
		dir := r.Directory
		if dir == "" && s.Dialogs != nil {
			var e error
			dir, e = s.Dialogs.OpenProject()
			if e != nil {
				return nil, e
			}
		}
		if dir == "" {
			return nil, fmt.Errorf("CANCELLED: 未选择项目")
		}
		return s.Store.Open(dir)
	case "Project.Snapshot":
		return s.Store.Snapshot(r.ProjectID, r.Revision)
	case "Scene.Apply":
		return s.Store.Apply(r.ProjectID, r.BaseRevision, r.Commands, nil, "manual", "人工编辑")
	case "Scene.Restore":
		return s.Store.Restore(r.ProjectID, r.Revision, r.Mode)
	case "Scene.History":
		return s.Store.History(r.ProjectID)
	case "Scene.Replace":
		if r.Deck == nil {
			return nil, fmt.Errorf("SCHEMA_INVALID: 缺少页面")
		}
		return s.Store.Replace(r.ProjectID, r.BaseRevision, *r.Deck, "manual", "更新页面模型")
	case "Asset.Import":
		b, e := base64.StdEncoding.DecodeString(r.Data)
		if e != nil {
			return nil, e
		}
		a, e := s.Store.ImportAsset(r.ProjectID, b, r.Filename)
		if e != nil {
			return nil, e
		}
		d, e := s.Store.Snapshot(r.ProjectID, 0)
		if e != nil {
			return nil, e
		}
		found := false
		for _, x := range d.Assets {
			if x.ID == a.ID {
				found = true
			}
		}
		if !found {
			d.Assets = append(d.Assets, a)
			if _, e = s.Store.Replace(r.ProjectID, r.BaseRevision, d, "manual", "导入图片素材"); e != nil {
				return nil, e
			}
		}
		return a, nil
	case "Asset.Read":
		b, a, e := s.Store.ReadAsset(r.ProjectID, r.ID)
		if e != nil {
			return nil, e
		}
		return map[string]any{"asset": a, "dataURL": "data:" + a.Mime + ";base64," + base64.StdEncoding.EncodeToString(b)}, nil
	case "Record.List":
		return s.Store.Records(r.ProjectID, r.Kind)
	case "Record.Put":
		if !allowedRecord(r.Kind) {
			return nil, fmt.Errorf("RECORD_DENIED")
		}
		var value any
		if e := json.Unmarshal(r.Value, &value); e != nil {
			return nil, e
		}
		return true, s.Store.PutRecord(r.ProjectID, r.Kind, r.ID, value)
	case "Export.Preflight":
		d, e := s.Store.Snapshot(r.ProjectID, r.Revision)
		if e != nil {
			return nil, e
		}
		problems := []domain.Problem{}
		if e = d.Validate(); e != nil {
			return nil, e
		}
		for _, a := range d.Assets {
			if _, _, e = s.Store.ReadAsset(r.ProjectID, a.ID); e != nil {
				problems = append(problems, domain.Problem{Code: "ASSET_MISSING", Message: a.ID, Severity: "error"})
			}
		}
		reports, e := s.Store.Records(r.ProjectID, "pptx-import")
		if e != nil {
			return nil, e
		}
		for _, raw := range reports {
			var report struct {
				RequiresConsent bool `json:"requiresConsent"`
			}
			if e = json.Unmarshal(raw, &report); e != nil {
				return nil, e
			}
			if report.RequiresConsent {
				problems = append(problems, domain.Problem{Code: "IMPORT_LIMITATIONS", Severity: "warning", Message: "此项目来自有损PPTX导入，部分源样式或对象未保留。请在导入报告中核对。"})
			}
		}
		return map[string]any{"revision": d.Revision, "issues": problems, "importReports": reports, "structure": "passed", "htmlVisual": "unchecked", "nativeVisual": "unchecked", "officeEditing": "unchecked", "fontNotice": "字体及换行须在目标 Office 实际检查；未验证不视为通过。"}, nil
	case "Export.Begin":
		return s.beginExport(r)
	case "Export.Chunk":
		s.mu.Lock()
		defer s.mu.Unlock()
		u := s.uploads[r.ExportID]
		if u == nil {
			return nil, fmt.Errorf("EXPORT_EXPIRED")
		}
		if time.Since(u.Created) > 15*time.Minute {
			delete(s.uploads, r.ExportID)
			return nil, fmt.Errorf("EXPORT_EXPIRED")
		}
		b, e := base64.StdEncoding.DecodeString(r.Data)
		if e != nil || len(b) > 1<<20 {
			return nil, fmt.Errorf("EXPORT_CHUNK_INVALID")
		}
		if r.Sequence != u.Next {
			return nil, fmt.Errorf("EXPORT_SEQUENCE_INVALID")
		}
		if len(u.Bytes)+len(b) > u.Size {
			return nil, fmt.Errorf("EXPORT_SIZE_INVALID")
		}
		u.Bytes = append(u.Bytes, b...)
		u.Next++
		return map[string]int{"received": len(u.Bytes)}, nil
	case "Export.Finish":
		return s.finishExport(r.ExportID)
	case "Export.Cancel":
		s.mu.Lock()
		delete(s.uploads, r.ExportID)
		s.mu.Unlock()
		return true, nil
	case "App.Capabilities":
		return map[string]any{"desktop": s.Dialogs != nil, "sceneVersion": domain.SceneVersion, "liveAI": false, "templateAnalysis": false, "nativePreview": false}, nil
	default:
		return nil, fmt.Errorf("METHOD_NOT_FOUND: %s", method)
	}
}
func allowedRecord(kind string) bool {
	return kind == "annotation" || kind == "guides" || kind == "view" || kind == "conversation"
}

// Match workflow step IDs and their existing finite validation repairs. Count
// only unfinished work, so retrying a late scene never regenerates saved images.
func workflowRetryWork(task harness.Task) (harness.RetryWork, error) {
	var in WorkflowInput
	if err := json.Unmarshal(task.Input, &in); err != nil {
		return harness.RetryWork{}, err
	}
	done := map[string]bool{}
	for _, step := range task.Steps {
		if step.Status == "succeeded" {
			done[step.ID] = true
		}
	}
	work := harness.RetryWork{}
	add := func(id string, requests int, image bool) {
		if !done[id] {
			work.Requests += requests
			if image {
				work.Images += requests
			}
		}
	}
	switch task.Kind {
	case "outline", "edit":
		add(task.Kind, 1, false)
	case "review":
		if in.Review == nil || len(in.Review.Screenshots) != 1 {
			return work, fmt.Errorf("RETRY_INPUT_INVALID: 任务缺少页面截图")
		}
		add(in.Review.Screenshots[0].SlideID+".review", 1, false)
	case "reference":
		if in.SlideID == "" {
			return work, fmt.Errorf("RETRY_INPUT_INVALID: 任务缺少目标页面")
		}
		add(in.SlideID+".reference", 1, true)
	case "generate", "reconstruct":
		if in.Plan == nil || len(in.Plan.Pages) < 1 || len(in.Plan.Pages) > 100 {
			return work, fmt.Errorf("RETRY_INPUT_INVALID: 任务缺少有效页面计划")
		}
		for _, page := range in.Plan.Pages {
			if task.Kind == "generate" {
				add(page.ID+".image", 1, true)
			}
			add(page.ID+".scene", 3, false)
		}
	case "template":
		if len(in.ReferenceAssets) < 1 || len(in.ReferenceAssets) > 6 {
			return work, fmt.Errorf("RETRY_INPUT_INVALID: 任务缺少来源页面")
		}
		for i := range in.ReferenceAssets {
			add(fmt.Sprintf("template.%d", i+1), 1, false)
		}
	default:
		// Preserve compatibility with locally registered/legacy task handlers.
		work.Requests = max(1, min(500, task.Limits.Requests))
		work.Images = min(work.Requests, min(200, task.Limits.Images))
	}
	return work, nil
}
func (s *Service) beginExport(r request) (any, error) {
	d, e := s.Store.Snapshot(r.ProjectID, r.Revision)
	if e != nil {
		return nil, e
	}
	if r.Format != "pptx" && r.Format != "html" {
		return nil, fmt.Errorf("EXPORT_UNSUPPORTED")
	}
	if r.Size <= 0 || r.Size > 128<<20 || len(r.SHA) != 64 {
		return nil, fmt.Errorf("EXPORT_SIZE_INVALID")
	}
	p, e := s.Store.Project(r.ProjectID)
	if e != nil {
		return nil, e
	}
	name := filepath.Base(r.Filename)
	if name == "." || name == "" {
		name = d.Title + "." + r.Format
	}
	if !strings.HasSuffix(strings.ToLower(name), "."+r.Format) {
		return nil, fmt.Errorf("EXPORT_EXTENSION_INVALID")
	}
	target := filepath.Join(p.Info.Directory, "exports", name)
	if s.Dialogs != nil {
		target, e = s.Dialogs.Save(name, r.Format)
		if e != nil {
			return nil, e
		}
		if target == "" {
			return nil, fmt.Errorf("CANCELLED: 取消保存")
		}
	}
	// Source archives are immutable even if selected in the save dialog.
	absTarget, e := filepath.Abs(target)
	if e != nil {
		return nil, e
	}
	sourceDir := filepath.Join(p.Info.Directory, "sources")
	if rel, err := filepath.Rel(sourceDir, absTarget); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("EXPORT_SOURCE_PROTECTED: 请另存新文件，不能覆盖项目的原稿副本")
	}
	importReports, e := s.Store.Records(r.ProjectID, "pptx-import")
	if e != nil {
		return nil, e
	}
	id := domain.ID("export")
	s.mu.Lock()
	s.uploads[id] = &Upload{Project: r.ProjectID, Revision: d.Revision, Format: r.Format, Path: target, Size: r.Size, SHA: r.SHA, Created: time.Now(), ImportReports: importReports}
	s.mu.Unlock()
	return map[string]any{"exportId": id, "revision": d.Revision, "chunkBytes": 512 << 10}, nil
}
func (s *Service) finishExport(id string) (any, error) {
	s.mu.Lock()
	u := s.uploads[id]
	delete(s.uploads, id)
	s.mu.Unlock()
	if u == nil {
		return nil, fmt.Errorf("EXPORT_EXPIRED")
	}
	if len(u.Bytes) != u.Size {
		return nil, fmt.Errorf("EXPORT_SIZE_INVALID")
	}
	sum := sha256.Sum256(u.Bytes)
	digest := hex.EncodeToString(sum[:])
	if digest != u.SHA {
		return nil, fmt.Errorf("EXPORT_HASH_MISMATCH")
	}
	if u.Format == "pptx" {
		z, e := zip.NewReader(bytes.NewReader(u.Bytes), int64(len(u.Bytes)))
		if e != nil {
			return nil, fmt.Errorf("EXPORT_PACKAGE_INVALID")
		}
		found := false
		for _, f := range z.File {
			if f.Name == "ppt/presentation.xml" {
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("EXPORT_PACKAGE_INVALID")
		}
	}
	if e := storage.AtomicWrite(u.Path, u.Bytes); e != nil {
		return nil, fmt.Errorf("EXPORT_SAVE_FAILED: %w", e)
	}
	report := map[string]any{"path": u.Path, "sha256": digest, "revision": u.Revision, "bytes": u.Size, "structure": "passed", "htmlVisual": "unchecked", "nativeVisual": "unchecked", "officeEditing": "unchecked", "createdAt": time.Now().UTC().Format(time.RFC3339)}
	if len(u.ImportReports) > 0 {
		report["importReports"] = u.ImportReports
	}
	_ = s.Store.PutRecord(u.Project, "export", id, report)
	b, _ := json.MarshalIndent(report, "", "  ")
	_ = os.WriteFile(u.Path+".report.json", b, 0600)
	return report, nil
}
