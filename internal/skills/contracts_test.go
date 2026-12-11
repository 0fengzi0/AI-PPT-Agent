package skills

import (
	"ai-ppt-agent/internal/domain"
	"ai-ppt-agent/schemas"
	"ai-ppt-agent/skillpacks"
	"encoding/json"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

type contractFixture struct {
	id     string
	input  any
	output any
}

func contractJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func fixtures() []contractFixture {
	d := domain.Blank("中文契约")
	slide := d.Slides[0]
	digest := strings.Repeat("a", 64)
	usage := map[string]any{"inputTokens": 10, "outputTokens": 20}
	page := map[string]any{"id": slide.ID, "title": "准确标题", "points": []string{"正文"}, "notes": nil, "design": "保留原版式"}
	plan := map[string]any{"title": d.Title, "audience": "中文受众", "theme": d.Theme, "pages": []any{page}}
	asset := domain.Asset{ID: "asset-test", Path: "assets/sha256/" + digest + ".png", Mime: "image/png", SHA256: digest, WidthPx: 1920, HeightPx: 1080}
	scope := domain.Scope{SlideIDs: []string{slide.ID}}
	editInput := map[string]any{"snapshot": d, "scope": scope, "prompt": "修改标题", "annotations": nil, "animationOnly": false}
	candidate := map[string]any{"baseRevision": d.Revision, "commands": []any{map[string]any{"type": "SetSlideBackground", "slideId": slide.ID, "background": "#FAFAFA"}}, "scope": scope, "explanation": "修改背景", "reviewStatus": "unchecked"}
	animationInput := map[string]any{"snapshot": d, "scope": scope, "prompt": "阅读顺序动画", "annotations": nil, "animationOnly": true}
	animationCandidate := map[string]any{"baseRevision": d.Revision, "commands": []any{map[string]any{"type": "SetSlideAnimations", "slideId": slide.ID, "animations": []any{}}}, "scope": scope, "explanation": "清除动画", "reviewStatus": "unchecked"}
	source := map[string]any{"kind": "image", "filename": "参考.png", "sha256": digest, "pages": []int{1}, "warnings": []string{}}
	style := map[string]any{"fontFamily": "Microsoft YaHei", "fontSizePt": 28, "color": "#172033", "align": "left", "verticalAlign": "top", "paddingPx": []int{0, 0, 0, 0}}
	layout := map[string]any{"id": "layout-1", "name": "标题正文", "background": "#FFFFFF", "decorations": nil, "slots": []any{map[string]any{"id": "title", "kind": "title", "box": domain.Box{X: 10, Y: 10, W: 900, H: 80}, "style": style, "maxChars": 100}}}
	template := map[string]any{"id": "template-1", "version": 1, "name": "新模板", "canvas": d.Canvas, "theme": d.Theme, "layouts": []any{layout}, "source": source}
	review := map[string]any{"baseRevision": d.Revision, "slides": []any{map[string]any{"slideId": slide.ID, "assetId": asset.ID, "screenshotSHA256": digest, "sceneDigest": digest, "summary": "可读性需人工复核", "issues": []any{map[string]any{"severity": "warning", "code": "CROWDING", "message": "留白偏小", "nodeIds": []string{}, "suggestion": "增加正文间距"}}}}, "htmlVisual": "ai-reviewed", "nativeVisual": "unchecked", "officeEditing": "unchecked"}
	reviewOutput := map[string]any{
		"report": review, "promptSHA256": digest,
		"screenshots": []any{map[string]any{"slideId": slide.ID, "assetId": asset.ID, "screenshotSHA256": digest, "sceneDigest": digest}},
		"rawResponse": "保留响应证据", "usage": usage,
	}
	return []contractFixture{
		{"requirement-analysis", map[string]any{"prompt": "教案", "pageCount": 1}, map[string]any{"plan": plan, "usage": usage}},
		{"outline-content", map[string]any{"prompt": "教案", "pageCount": 1}, map[string]any{"plan": plan, "usage": usage}},
		{"visual-design", map[string]any{"prompt": "中文参考图", "canvas": d.Canvas, "slideId": slide.ID}, map[string]any{"asset": asset, "usage": usage}},
		{"scene-reconstruction", map[string]any{"page": page, "canvas": d.Canvas, "theme": d.Theme, "referenceAssetId": asset.ID, "recoveredAssets": nil, "sendRecoveredImages": false}, map[string]any{"promptSHA256": digest, "visualInputs": []any{map[string]any{"order": 1, "assetId": asset.ID, "sha256": digest, "mime": asset.Mime, "widthPx": asset.WidthPx, "heightPx": asset.HeightPx}}, "visualReview": "unchecked", "rawResponse": "{}", "usage": usage, "slide": slide}},
		{"layout-assistance", map[string]any{"snapshot": d, "scope": scope, "prompt": "整理版式"}, candidate},
		{"annotated-editing", editInput, candidate},
		{"animation-design", animationInput, animationCandidate},
		{"template-analysis", map[string]any{"source": source, "referenceAssetId": asset.ID, "canvas": d.Canvas}, map[string]any{"theme": d.Theme, "layout": layout, "usage": usage}},
		{"template-application", map[string]any{"template": template, "title": "新的主题", "content": []any{map[string]any{"title": "新标题", "body": []string{"新正文"}}}}, d},
		{"presentation-review", map[string]any{"slideId": slide.ID, "baseRevision": d.Revision, "sceneDigest": digest, "screenshotSHA256": digest, "slide": slide, "canvas": d.Canvas, "prompt": "检查排版"}, reviewOutput},
		{"export-delivery", map[string]any{"tool": "CompilePPTX", "snapshot": d, "sceneDigest": digest}, map[string]any{"tool": "CompilePPTX", "snapshotRevision": d.Revision, "sceneDigest": digest, "artifactSHA256": digest, "byteLength": 1024, "warnings": []string{}}},
	}
}

func TestAllSkillStepContractsValidateActualStructuresAndRejectLooseObjects(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures() {
		t.Run(fixture.id, func(t *testing.T) {
			_, refs, err := r.Prompt(fixture.id)
			if err != nil {
				t.Fatal(err)
			}
			for _, direction := range []struct {
				name     string
				value    any
				validate func(any, []byte) error
			}{
				{"input", fixture.input, r.ValidateStepInput},
				{"output", fixture.output, r.ValidateStepOutput},
			} {
				if err := direction.validate(refs, contractJSON(t, direction.value)); err != nil {
					t.Fatalf("%s valid callback failed: %v", direction.name, err)
				}
				unionRef := "schemas/skill-" + direction.name + ".v0.2.0.schema.json"
				if err := r.ValidateContract(unionRef, contractJSON(t, direction.value)); err != nil {
					t.Fatalf("shared union does not represent actual %s: %v", direction.name, err)
				}
				for _, bad := range []string{`{}`, `[]`, `null`, `{"prompt":"cannot replace actual input"}`, string(contractJSON(t, direction.value)) + ` {}`} {
					if err := direction.validate(refs, []byte(bad)); err == nil || !strings.HasPrefix(err.Error(), "SKILL_CONTRACT_INVALID") {
						t.Fatalf("%s accepted bad JSON %s: %v", direction.name, bad, err)
					}
				}
				var unknown map[string]any
				_ = json.Unmarshal(contractJSON(t, direction.value), &unknown)
				unknown["unapprovedExtraField"] = "blocked"
				if err := direction.validate(refs, contractJSON(t, unknown)); err == nil {
					t.Fatalf("%s accepted unknown field", direction.name)
				}
			}
		})
	}
}

func TestMultipleSkillBindingsValidateEveryContract(t *testing.T) {
	r, _ := New()
	_, refs, _ := r.Prompt("requirement-analysis", "outline-content")
	outline := fixtures()[0]
	if err := r.ValidateStepInput(refs, contractJSON(t, outline.input)); err != nil {
		t.Fatal(err)
	}
	if err := r.ValidateStepOutput(refs, contractJSON(t, outline.output)); err != nil {
		t.Fatal(err)
	}
	for _, ids := range [][]string{{"requirement-analysis", "visual-design"}, {"visual-design", "requirement-analysis"}} {
		_, refs, _ = r.Prompt(ids...)
		if err := r.ValidateStepInput(refs, contractJSON(t, outline.input)); err == nil {
			t.Fatal("only one skill input contract was checked")
		}
		if err := r.ValidateStepOutput(refs, contractJSON(t, outline.output)); err == nil {
			t.Fatal("only one skill output contract was checked")
		}
	}
}

func TestNestedStepContractsRejectInvalidSceneCommandsAndFalseReviewEvidence(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]contractFixture{}
	for _, fixture := range fixtures() {
		byID[fixture.id] = fixture
	}
	for _, test := range []struct {
		name   string
		id     string
		output bool
		mutate func(map[string]any)
	}{
		{"nested Scene unknown field", "annotated-editing", false, func(v map[string]any) { v["snapshot"].(map[string]any)["script"] = "unapproved" }},
		{"nested Scene unsupported version", "annotated-editing", false, func(v map[string]any) { v["snapshot"].(map[string]any)["schemaVersion"] = "9.0.0" }},
		{"animation requires explicit mode", "animation-design", false, func(v map[string]any) { v["animationOnly"] = false }},
		{"animation cannot change content", "animation-design", true, func(v map[string]any) {
			v["commands"].([]any)[0] = map[string]any{"type": "SetText", "slideId": "slide-1", "nodeId": "node-1", "text": "unapproved"}
		}},
		{"command cannot carry script", "annotated-editing", true, func(v map[string]any) { v["commands"].([]any)[0].(map[string]any)["script"] = "unapproved" }},
		{"partial reconstruction checkpoint", "scene-reconstruction", true, func(v map[string]any) { delete(v, "slide") }},
		{"reconstruction cannot claim visual acceptance", "scene-reconstruction", true, func(v map[string]any) { v["visualReview"] = "passed" }},
		{"usage cannot be negative", "outline-content", true, func(v map[string]any) { v["usage"].(map[string]any)["inputTokens"] = -1 }},
		{"review cannot claim Office check", "presentation-review", true, func(v map[string]any) { v["report"].(map[string]any)["officeEditing"] = "passed" }},
		{"review cannot contain apply commands", "presentation-review", true, func(v map[string]any) {
			v["report"].(map[string]any)["slides"].([]any)[0].(map[string]any)["commands"] = []any{}
		}},
		{"review severity is constrained", "presentation-review", true, func(v map[string]any) {
			v["report"].(map[string]any)["slides"].([]any)[0].(map[string]any)["issues"].([]any)[0].(map[string]any)["severity"] = "passed"
		}},
		{"review screenshot digest is constrained", "presentation-review", false, func(v map[string]any) { v["screenshotSHA256"] = "not-a-digest" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := byID[test.id]
			value, validate := fixture.input, r.ValidateStepInput
			if test.output {
				value, validate = fixture.output, r.ValidateStepOutput
			}
			var doc map[string]any
			_ = json.Unmarshal(contractJSON(t, value), &doc)
			test.mutate(doc)
			_, refs, _ := r.Prompt(test.id)
			if err := validate(refs, contractJSON(t, doc)); err == nil {
				t.Fatal("invalid nested contract passed")
			}
		})
	}
}

func TestPresentationReviewOutputRequiresCompleteEvidenceWrapper(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	var output any
	for _, fixture := range fixtures() {
		if fixture.id == "presentation-review" {
			output = fixture.output
		}
	}
	_, refs, err := r.Prompt("presentation-review")
	if err != nil {
		t.Fatal(err)
	}
	copyOutput := func() map[string]any {
		var doc map[string]any
		if err := json.Unmarshal(contractJSON(t, output), &doc); err != nil {
			t.Fatal(err)
		}
		return doc
	}
	assertRejected := func(t *testing.T, value any) {
		t.Helper()
		if err := r.ValidateStepOutput(refs, contractJSON(t, value)); err == nil || !strings.HasPrefix(err.Error(), "SKILL_CONTRACT_INVALID") {
			t.Fatalf("incomplete review evidence accepted: %v", err)
		}
	}
	report := copyOutput()["report"]
	resources, err := loadContracts(skillpacks.Files, schemas.DeckJSON)
	if err != nil {
		t.Fatal(err)
	}
	reportSchema, err := resources.compile("schemas/presentation-review.v0.2.0.schema.json#/$defs/report")
	if err != nil {
		t.Fatal(err)
	}
	if err := reportSchema.Validate(report); err != nil {
		t.Fatalf("shared report definition rejected standalone report: %v", err)
	}
	t.Run("bare report is not callback output", func(t *testing.T) { assertRejected(t, report) })
	for _, field := range []string{"report", "promptSHA256", "screenshots", "rawResponse", "usage"} {
		t.Run("missing wrapper "+field, func(t *testing.T) {
			doc := copyOutput()
			delete(doc, field)
			assertRejected(t, doc)
		})
	}
	for _, field := range []string{"slideId", "assetId", "screenshotSHA256", "sceneDigest"} {
		t.Run("missing screenshot "+field, func(t *testing.T) {
			doc := copyOutput()
			delete(doc["screenshots"].([]any)[0].(map[string]any), field)
			assertRejected(t, doc)
		})
	}
	for _, test := range []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"no screenshots", func(v map[string]any) { v["screenshots"] = []any{} }},
		{"multiple screenshots", func(v map[string]any) {
			v["screenshots"] = append(v["screenshots"].([]any), v["screenshots"].([]any)[0])
		}},
		{"invalid prompt digest", func(v map[string]any) { v["promptSHA256"] = "not-a-digest" }},
		{"invalid screenshot digest", func(v map[string]any) {
			v["screenshots"].([]any)[0].(map[string]any)["screenshotSHA256"] = "not-a-digest"
		}},
		{"invalid screenshot scene digest", func(v map[string]any) { v["screenshots"].([]any)[0].(map[string]any)["sceneDigest"] = "not-a-digest" }},
		{"unknown screenshot field", func(v map[string]any) { v["screenshots"].([]any)[0].(map[string]any)["unapproved"] = true }},
	} {
		t.Run(test.name, func(t *testing.T) {
			doc := copyOutput()
			test.mutate(doc)
			assertRejected(t, doc)
		})
	}
}

func TestBindingRejectsForgedMetadataBeforeValidationOrAuthorization(t *testing.T) {
	r, _ := New()
	_, refs, _ := r.Prompt("requirement-analysis")
	outline := fixtures()[0]
	mutations := map[string]func(*Skill){
		"id":           func(s *Skill) { s.ID = "unknown" },
		"version":      func(s *Skill) { s.Version = "9.0.0" },
		"digest":       func(s *Skill) { s.Digest = strings.Repeat("b", 64) },
		"contract":     func(s *Skill) { s.ContractDigest = strings.Repeat("b", 64) },
		"capabilities": func(s *Skill) { s.RequiredCapabilities = []string{"llm.vision"} },
		"tools":        func(s *Skill) { s.AllowedTools = []string{"AnalyzeImage"} },
		"legacy caps":  func(s *Skill) { s.Capabilities = []string{"llm.vision"} },
		"legacy tools": func(s *Skill) { s.Tools = []string{"AnalyzeImage"} },
		"input schema": func(s *Skill) { s.InputSchema = "schemas/skill-input.v0.2.0.schema.json" },
		"output schema": func(s *Skill) {
			s.OutputSchema = "schemas/skill-output.v0.2.0.schema.json"
		},
		"module":       func(s *Skill) { s.Module = "unapproved" },
		"summary":      func(s *Skill) { s.Summary = "unapproved" },
		"customized":   func(s *Skill) { s.Customized = !s.Customized },
		"instructions": func(s *Skill) { s.Instructions = "forged prompt" },
		"builtin":      func(s *Skill) { s.Builtin = false },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			forged := cloneSkill(refs[0])
			mutate(&forged)
			binding := []Skill{forged}
			for _, err := range []error{
				r.AuthorizeStep("llm.text", "GenerateText", binding),
				r.ValidateStepInput(binding, contractJSON(t, outline.input)),
				r.ValidateStepOutput(binding, contractJSON(t, outline.output)),
			} {
				if err == nil || !strings.HasPrefix(err.Error(), "SKILL_BINDING_INVALID") {
					t.Fatalf("forged %s was not rejected: %v", name, err)
				}
			}
		})
	}
	var decoded any
	_ = json.Unmarshal(contractJSON(t, refs), &decoded)
	for _, binding := range []any{nil, []Skill{}, []*Skill{&refs[0]}, decoded, []Skill{refs[0], refs[0]}} {
		if err := r.ValidateStepInput(binding, contractJSON(t, outline.input)); err == nil {
			t.Fatalf("accepted malformed refs: %#v", binding)
		}
	}
}

func TestAcceptedFrozenPromptSurvivesEditWithoutAcceptingFabricatedDigest(t *testing.T) {
	r, _, original := promptRegistry(t)
	_, oldRefs, _ := r.Prompt(original.ID)
	outline := fixtures()[0]
	if err := r.ValidateStepInput(oldRefs, contractJSON(t, outline.input)); err != nil {
		t.Fatal(err)
	}
	saved, err := r.SaveInstructions(original.ID, "supplier is still running", original.Digest)
	if err != nil || saved.ContractDigest != original.ContractDigest {
		t.Fatalf("prompt edit changed contract: %v", err)
	}
	if err := r.ValidateStepOutput(oldRefs, contractJSON(t, outline.output)); err != nil {
		t.Fatalf("already-accepted paid result was discarded: %v", err)
	}
	if err := r.ValidateStepInput(oldRefs, contractJSON(t, outline.input)); err == nil {
		t.Fatal("new input accepted stale prompt")
	}
	if err := r.AuthorizeStep("llm.text", "GenerateText", oldRefs); err == nil {
		t.Fatal("new authorization accepted stale prompt")
	}
	forged := cloneSkill(oldRefs[0])
	forged.Digest = strings.Repeat("c", 64)
	if err := r.ValidateStepOutput([]Skill{forged}, contractJSON(t, outline.output)); err == nil {
		t.Fatal("arbitrary old digest bypassed binding")
	}
	forged = cloneSkill(oldRefs[0])
	forged.AllowedTools = []string{"AnalyzeImage"}
	if err := r.ValidateStepOutput([]Skill{forged}, contractJSON(t, outline.output)); err == nil {
		t.Fatal("accepted old prompt granted altered tools")
	}
	// An unvalidated old prompt is not a paid/accepted execution binding.
	r, _, original = promptRegistry(t)
	_, oldRefs, _ = r.Prompt(original.ID)
	_, _ = r.SaveInstructions(original.ID, "edited before input validation", original.Digest)
	if err := r.ValidateStepOutput(oldRefs, contractJSON(t, outline.output)); err == nil {
		t.Fatal("unaccepted stale prompt was accepted")
	}
}

func skillFiles(t *testing.T) fstest.MapFS {
	t.Helper()
	files := fstest.MapFS{}
	err := fs.WalkDir(skillpacks.Files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		body, err := skillpacks.Files.ReadFile(name)
		if err == nil {
			files[name] = &fstest.MapFile{Data: body}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func editSchema(t *testing.T, files fstest.MapFS, name string, mutate func(map[string]any)) {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(files[name].Data, &doc); err != nil {
		t.Fatal(err)
	}
	mutate(doc)
	files[name].Data = contractJSON(t, doc)
}

func TestContractDigestCoversMetadataAndTransitiveResourcesSeparatelyFromPrompt(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	before, _ := r.Resolve("requirement-analysis")
	again, _ := New()
	same, _ := again.Resolve(before.ID)
	if before.ContractDigest != same.ContractDigest {
		t.Fatal("identical embedded resources produced unstable contract digests")
	}
	for _, name := range []string{"metadata", "direct schema", "shared schema", "scene schema"} {
		t.Run(name, func(t *testing.T) {
			files := skillFiles(t)
			deck := schemas.DeckJSON
			switch name {
			case "metadata":
				var manifest []Skill
				_ = json.Unmarshal(files["manifest.json"].Data, &manifest)
				manifest[0].RequiredCapabilities = append(manifest[0].RequiredCapabilities, "llm.vision")
				files["manifest.json"].Data = contractJSON(t, manifest)
			case "direct schema":
				editSchema(t, files, "schemas/requirement-analysis.v0.2.0.schema.json", func(doc map[string]any) { doc["description"] = "updated direct contract" })
			case "shared schema":
				editSchema(t, files, "schemas/common.v0.2.0.schema.json", func(doc map[string]any) { doc["description"] = "updated transitive contract" })
			case "scene schema":
				var doc map[string]any
				_ = json.Unmarshal(deck, &doc)
				doc["description"] = "updated authoritative Scene contract"
				deck = contractJSON(t, doc)
			}
			reloaded, err := newRegistry(files, deck)
			if err != nil {
				t.Fatal(err)
			}
			after, _ := reloaded.Resolve(before.ID)
			if before.ContractDigest == after.ContractDigest || before.Digest != after.Digest {
				t.Fatal("contract change did not invalidate binding independently of instruction digest")
			}
			before.Instructions = ""
			if err := reloaded.ValidateStepInput([]Skill{before}, contractJSON(t, fixtures()[0].input)); err == nil {
				t.Fatal("stale contract binding was accepted")
			}
		})
	}
	files := skillFiles(t)
	files["schemas/unused.v0.2.0.schema.json"] = &fstest.MapFile{Data: []byte(`{"type":"boolean"}`)}
	reloaded, err := newRegistry(files, schemas.DeckJSON)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := reloaded.Resolve(before.ID)
	if after.ContractDigest != before.ContractDigest {
		t.Fatal("unreferenced schema unnecessarily invalidated binding")
	}
}

func TestContractResourcesAreClosedAndNeverLoadRemoteOrFilesystemSchemas(t *testing.T) {
	for _, target := range []string{"https://example.invalid/remote.json", "file:///C:/not-a-skill-schema.json", "../unregistered.json", "deck.schema.json?alternate=1"} {
		t.Run(target, func(t *testing.T) {
			files := skillFiles(t)
			editSchema(t, files, "schemas/requirement-analysis.v0.2.0.schema.json", func(doc map[string]any) {
				doc["$defs"].(map[string]any)["input"] = map[string]any{"$ref": target}
			})
			if _, err := newRegistry(files, schemas.DeckJSON); err == nil || !strings.HasPrefix(err.Error(), "SKILL_SCHEMA_NOT_FOUND") {
				t.Fatalf("outside reference was not rejected: %v", err)
			}
		})
	}
	if _, err := (denySchemaLoader{}).Load("https://example.invalid"); err == nil {
		t.Fatal("fallback loader may load unregistered resources")
	}
	for _, ref := range []string{"../schemas/skill.json", "schemas/../outside.json", "https://example.invalid/schema.json", "schemas/C:/schema.json", "schemas/schema.json?query", "schemas/schema.json#arbitrary-anchor"} {
		if schemaPathAllowed(ref) {
			t.Fatalf("invalid manifest schema path allowed: %s", ref)
		}
	}
}
