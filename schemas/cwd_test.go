package schemas

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestEmbeddedSchemasIndependentOfWorkingDirectory(t *testing.T) {
	const fixtureEnv = "AI_PPT_SCHEMA_CWD_FIXTURES"
	if fixtures := os.Getenv(fixtureEnv); fixtures != "" {
		validateEmbeddedSchemaFixtures(t, fixtures)
		return
	}
	workingDirectory, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	fixtures := filepath.Join(workingDirectory, "..", "examples")
	for _, directory := range []string{"ascii", "中文目录", "directory with spaces", "中文 空格 #100%+%E4%B8%AD"} {
		t.Run(directory, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), directory)
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			// A fresh process exercises first compilation, before any sync.Once cache
			// can hide dependence on the application's launch directory. No schema
			// files are copied into that directory.
			command := exec.Command(executable, "-test.run=^TestEmbeddedSchemasIndependentOfWorkingDirectory$", "-test.v")
			command.Dir = dir
			command.Env = append(os.Environ(), fixtureEnv+"="+fixtures)
			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("first validation in %q: %v\n%s", dir, err, output)
			}
		})
	}
}

func validateEmbeddedSchemaFixtures(t *testing.T, fixtures string) {
	read := func(name string) []byte {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(fixtures, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	encode := func(value any) []byte {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	fragment := func(validate func([]byte, string) error, ref string) func([]byte) error {
		return func(raw []byte) error { return validate(raw, ref) }
	}
	deck := read("decks/minimal.deck.json")
	var scene struct {
		Slides []json.RawMessage `json:"slides"`
	}
	if err := json.Unmarshal(deck, &scene); err != nil {
		t.Fatal(err)
	}
	var slide struct {
		Nodes []json.RawMessage `json:"nodes"`
	}
	if err := json.Unmarshal(scene.Slides[0], &slide); err != nil {
		t.Fatal(err)
	}
	review := read("presentation-review/run.input.json")
	var reviewInput struct {
		Review struct {
			Screenshots []json.RawMessage `json:"screenshots"`
		} `json:"review"`
	}
	if err := json.Unmarshal(review, &reviewInput); err != nil {
		t.Fatal(err)
	}
	capture := encode(map[string]any{"projectId": "deck-example", "baseRevision": 1, "slideId": "slide-example", "data": "aGVsbG8=", "sha256": strings.Repeat("0", 64)})
	tests := []struct {
		name     string
		raw      []byte
		validate func([]byte) error
	}{
		{"deck", deck, fragment(Validate, "")},
		{"slide", scene.Slides[0], fragment(Validate, "#/$defs/slide")},
		{"node", slide.Nodes[0], fragment(Validate, "#/$defs/node")},
		{"asset-recovery", read("asset-recovery/crop-sheet.request.json"), ValidateAssetRecovery},
		{"reconstruction-input", read("asset-recovery/reconstruct.input.json"), ValidateReconstructionInput},
		{"reference-import", read("reference-image/upload.request.json"), fragment(ValidateReferenceImage, "#/$defs/importRequest")},
		{"reference-generation", read("reference-image/generate.input.json"), fragment(ValidateReferenceImage, "#/$defs/generationInput")},
		{"review-capture", capture, fragment(ValidatePresentationReview, "#/$defs/captureRequest")},
		{"review-run", review, fragment(ValidatePresentationReview, "#/$defs/runInput")},
		{"review-screenshot", reviewInput.Review.Screenshots[0], fragment(ValidatePresentationReview, "#/$defs/screenshot")},
		{"skill-prompt", read("skill-prompts/get.request.json"), fragment(ValidateSkillPrompt, "")},
		{"skill-get", read("skill-prompts/get.request.json"), fragment(ValidateSkillPrompt, "#/$defs/getRequest")},
		{"skill-save", read("skill-prompts/save.request.json"), fragment(ValidateSkillPrompt, "#/$defs/saveRequest")},
		{"skill-reset", read("skill-prompts/reset.request.json"), fragment(ValidateSkillPrompt, "#/$defs/resetRequest")},
		{"pptx-import", read("pptx-import/start.request.json"), ValidatePPTXImport},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.validate(test.raw); err != nil {
				t.Fatalf("valid embedded contract: %v", err)
			}
			if err := test.validate([]byte(`{}`)); err == nil {
				t.Fatal("invalid input must still be rejected")
			}
		})
	}
}
