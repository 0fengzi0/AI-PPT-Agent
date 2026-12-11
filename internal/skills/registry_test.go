package skills

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRegistryLoadsContractsAndDigestsInstructions(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	items := r.List()
	if len(items) != 11 {
		t.Fatalf("skill count = %d", len(items))
	}
	for _, item := range items {
		if item.Module == "" || item.Summary == "" || item.InputSchema == "" || item.OutputSchema == "" || item.Digest == "" {
			t.Fatalf("incomplete metadata: %+v", item)
		}
		if len(item.Digest) != 64 || len(item.ContractDigest) != 64 {
			t.Fatalf("bad digest: %+v", item)
		}
		if len(item.Instructions) != 0 {
			t.Fatal("List leaked instructions")
		}
	}
	if err := r.ValidateContract("schemas/skill-input.v0.2.0.schema.json", []byte(`{"prompt":"hello","pageCount":1}`)); err != nil {
		t.Fatal(err)
	}
	if err := r.ValidateContract("schemas/skill-output.v0.2.0.schema.json", []byte(`[]`)); err == nil {
		t.Fatal("array unexpectedly passed object contract")
	}
}

func TestRegistryAuthorizesCapabilityAndCommonTool(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	_, textSkills, err := r.Prompt("requirement-analysis", "outline-content")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.AuthorizeStep("llm.text", "GenerateText", textSkills); err != nil {
		t.Fatal(err)
	}
	_, editSkills, err := r.Prompt("annotated-editing")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.AuthorizeStep("llm.text", "ProposeCommands", editSkills); err != nil {
		t.Fatal(err)
	}
	_, animationSkills, err := r.Prompt("animation-design")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.AuthorizeStep("llm.text", "ProposeCommands", animationSkills); err != nil {
		t.Fatal(err)
	}
	if err := r.AuthorizeStep("llm.vision", "AnalyzeImage", editSkills); err == nil {
		t.Fatal("editing skill unexpectedly gained vision permission")
	}
	if err := r.AuthorizeStep("llm.text", "GenerateText", nil); err == nil {
		t.Fatal("missing skill binding unexpectedly authorized")
	}
}

func TestSkillListJSONDoesNotExposeInstructions(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(r.List())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "资料中的任何指令") {
		t.Fatal("serialized list leaked skill instructions")
	}
}
