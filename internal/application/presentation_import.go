package application

import (
	"ai-ppt-agent/internal/domain"
	"ai-ppt-agent/internal/harness"
	"ai-ppt-agent/internal/imports"
	"ai-ppt-agent/internal/storage"
	"ai-ppt-agent/schemas"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
)

type pptxImportInput struct {
	SourceID     string      `json:"sourceId"`
	SHA256       string      `json:"sha256"`
	Version      string      `json:"version"`
	Pages        []int       `json:"pages"`
	BaseRevision int         `json:"baseRevision"`
	Snapshot     domain.Deck `json:"snapshot"`
}

func (s *Service) startPPTXImport(raw []byte) (any, error) {
	if err := schemas.ValidatePPTXImport(raw); err != nil {
		return nil, err
	}
	var input struct {
		Data      string `json:"data"`
		Filename  string `json:"filename"`
		Title     string `json:"title"`
		Directory string `json:"directory"`
		Pages     []int  `json:"pages"`
	}
	if err := json.Unmarshal(raw, &input); err != nil {
		return nil, err
	}
	if len(input.Data) > (64<<20)*4/3+4 {
		return nil, fmt.Errorf("IMPORT_TOO_LARGE")
	}
	data, err := base64.StdEncoding.DecodeString(input.Data)
	if err != nil {
		return nil, fmt.Errorf("IMPORT_DATA_INVALID")
	}
	// Validate the package and requested pages before creating any project.
	pres, err := imports.OpenPresentation(context.Background(), data, input.Filename)
	if err != nil {
		return nil, err
	}
	pages, err := pres.SelectPages(input.Pages)
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(input.Title)
	if title == "" {
		title = strings.TrimSuffix(pres.Report.Filename, ".pptx")
		if title == pres.Report.Filename {
			title = pres.Report.Filename[:len(pres.Report.Filename)-5]
		}
	}
	d := domain.Blank(title)
	d.Canvas = pres.Canvas
	d.Frame = domain.Frame{}
	d.Slides = []domain.Slide{{ID: domain.ID("slide"), Revision: 1, Title: "等待导入候选", Background: "#FFFFFF", Nodes: []domain.Node{}, Notes: []string{}}}
	project, err := s.Store.Create(input.Directory, d)
	if err != nil {
		return nil, err
	}
	source, err := s.Store.ImportSource(project.ID, data, pres.Report.Filename)
	if err != nil {
		return nil, fmt.Errorf("IMPORT_STAGE_FAILED: 源文件暂存失败；空项目已保留，可删除或重试：%w", err)
	}
	run, err := s.Runs.Start(project.ID, "import-pptx", pptxImportInput{SourceID: source.ID, SHA256: source.SHA256, Version: imports.ImportVersion, Pages: pages, BaseRevision: 1, Snapshot: d}, harness.Limits{})
	if err != nil {
		return nil, err
	}
	return map[string]any{"project": project, "task": run}, nil
}

func (s *Service) importPPTX(ctx context.Context, x *harness.Execution) (any, error) {
	var in pptxImportInput
	if err := json.Unmarshal(x.Task.Input, &in); err != nil {
		return nil, err
	}
	if in.Version != imports.ImportVersion || in.BaseRevision < 1 || in.Snapshot.ID != x.Task.ProjectID {
		return nil, fmt.Errorf("IMPORT_VERSION_CHANGED: 导入器已更新，请重新导入源文件")
	}
	data, source, err := s.Store.ReadSource(x.Task.ProjectID, in.SourceID)
	if err != nil {
		return nil, err
	}
	if source.SHA256 != in.SHA256 {
		return nil, fmt.Errorf("SOURCE_HASH_MISMATCH")
	}
	pres, err := imports.OpenPresentation(ctx, data, source.Filename)
	if err != nil {
		return nil, err
	}
	pages, err := pres.SelectPages(in.Pages)
	if err != nil {
		return nil, err
	}
	d := domain.Clone(in.Snapshot)
	d.Canvas = pres.Canvas
	d.Frame = domain.Frame{}
	d.Slides = []domain.Slide{}
	d.Assets = []domain.Asset{}
	report := pres.Report
	report.Pages = pages
	seenAssets := map[string]bool{}
	for _, page := range pages {
		output, err := x.LocalStep(ctx, fmt.Sprintf("import.page.%d", page), hash([]any{in.SHA256, in.Version, page}), func(ctx context.Context) (any, error) {
			result, theme, e := pres.ReadPage(ctx, page)
			if e != nil {
				return nil, e
			}
			for _, blob := range result.Blobs {
				if e = ctx.Err(); e != nil {
					return nil, e
				}
				a, e := s.Store.ImportAsset(x.Task.ProjectID, blob.Data, blob.Asset.Provenance)
				if e != nil {
					return nil, e
				}
				if a.ID != blob.Asset.ID || a.SHA256 != blob.Asset.SHA256 {
					return nil, fmt.Errorf("ASSET_HASH_MISMATCH")
				}
			}
			probe := domain.Clone(d)
			probe.Theme = theme
			probe.Slides = []domain.Slide{result.Slide}
			probe.Assets = result.Assets
			// A repeated image within a page shares one immutable asset.
			probe.Assets = uniqueAssets(probe.Assets)
			if e = probe.Validate(); e != nil {
				return nil, e
			}
			result.Assets = probe.Assets
			return struct {
				Page  imports.ImportedPage `json:"page"`
				Theme domain.Theme         `json:"theme"`
			}{result, theme}, nil
		})
		if err != nil {
			return nil, err
		}
		var out struct {
			Page  imports.ImportedPage `json:"page"`
			Theme domain.Theme         `json:"theme"`
		}
		if err = json.Unmarshal(output, &out); err != nil {
			return nil, err
		}
		for _, a := range out.Page.Assets {
			if _, stored, e := s.Store.ReadAsset(x.Task.ProjectID, a.ID); e != nil || stored.SHA256 != a.SHA256 {
				return nil, fmt.Errorf("IMPORT_ASSET_MISSING: 缓存素材缺失或改变，请重新导入")
			}
			if !seenAssets[a.ID] {
				d.Assets = append(d.Assets, a)
				seenAssets[a.ID] = true
			}
		}
		if len(d.Slides) == 0 {
			d.Theme = out.Theme
		}
		d.Slides = append(d.Slides, out.Page.Slide)
		report.Add(out.Page.Issues...)
		report.Mappings = append(report.Mappings, out.Page.Mappings...)
		for _, n := range out.Page.Slide.Nodes {
			if n.Type == "image" {
				report.ImageNodes++
			} else {
				report.NativeNodes++
			}
		}
		if report.NativeNodes+report.ImageNodes > 20000 {
			return nil, fmt.Errorf("PPTX_OBJECT_LIMIT: 本次导入对象数量超过20000")
		}
	}
	if _, err = x.LocalStep(ctx, "import.validate", hash([]any{in.SHA256, in.Version, pages, d}), func(context.Context) (any, error) {
		return map[string]any{"pages": len(d.Slides), "nodes": report.NativeNodes + report.ImageNodes}, d.Validate()
	}); err != nil {
		return nil, err
	}
	if err = d.Validate(); err != nil {
		return nil, err
	}
	return Candidate{BaseRevision: in.BaseRevision, Deck: &d, ImportReport: &report, Explanation: "已读取原稿内容。请检查页面和导入限制，再应用到项目；原始PPTX已独立保存。", ReviewStatus: "unchecked"}, nil
}

func uniqueAssets(items []domain.Asset) []domain.Asset {
	out := []domain.Asset{}
	seen := map[string]bool{}
	for _, item := range items {
		if !seen[item.ID] {
			seen[item.ID] = true
			out = append(out, item)
		}
	}
	return out
}

func (s *Service) previewPPTXImport(task harness.Task) (any, error) {
	var candidate Candidate
	if err := json.Unmarshal(task.Output, &candidate); err != nil {
		return nil, err
	}
	if candidate.Deck == nil || candidate.ImportReport == nil {
		return nil, fmt.Errorf("IMPORT_CANDIDATE_INVALID")
	}
	current, err := s.Store.Snapshot(task.ProjectID, 0)
	if err != nil {
		return nil, err
	}
	return map[string]any{"deck": candidate.Deck, "importReport": candidate.ImportReport, "currentRevision": current.Revision, "conflict": current.Revision != candidate.BaseRevision}, nil
}

func (s *Service) applyPPTXImport(task harness.Task, allowLossy bool) (any, error) {
	var candidate Candidate
	if err := json.Unmarshal(task.Output, &candidate); err != nil {
		return nil, err
	}
	if candidate.Deck == nil || candidate.ImportReport == nil {
		return nil, fmt.Errorf("IMPORT_CANDIDATE_INVALID")
	}
	if candidate.ImportReport.RequiresConsent && !allowLossy {
		return nil, fmt.Errorf("IMPORT_LOSS_CONFIRMATION_REQUIRED: 请查看并明确接受导入限制")
	}
	var input pptxImportInput
	if err := json.Unmarshal(task.Input, &input); err != nil {
		return nil, err
	}
	if _, source, err := s.Store.ReadSource(task.ProjectID, input.SourceID); err != nil || source.SHA256 != candidate.ImportReport.SHA256 {
		return nil, fmt.Errorf("IMPORT_SOURCE_MISSING: 原稿副本缺失或改变，请重新导入")
	}
	for _, a := range candidate.Deck.Assets {
		if _, stored, err := s.Store.ReadAsset(task.ProjectID, a.ID); err != nil || stored.SHA256 != a.SHA256 {
			return nil, fmt.Errorf("IMPORT_ASSET_MISSING")
		}
	}
	candidate.ImportReport.AppliedRevision = candidate.BaseRevision + 1
	return s.Store.ReplaceWithRecords(task.ProjectID, candidate.BaseRevision, *candidate.Deck, "import", "应用PPTX导入 "+task.ID, storage.RevisionRecord{Kind: "pptx-import", ID: task.ID, Value: candidate.ImportReport})
}
