package schemas

import (
	"bytes"
	_ "embed"
	"fmt"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

//go:embed skill-prompt.schema.json
var SkillPromptJSON []byte

var skillPromptOnce sync.Once
var skillPromptSchemas map[string]*jsonschema.Schema
var skillPromptCompileError error

func ValidateSkillPrompt(raw []byte, fragment string) error {
	skillPromptOnce.Do(func() {
		skillPromptSchemas = map[string]*jsonschema.Schema{}
		document, err := jsonschema.UnmarshalJSON(bytes.NewReader(SkillPromptJSON))
		if err != nil {
			skillPromptCompileError = err
			return
		}
		compiler := jsonschema.NewCompiler()
		if err = compiler.AddResource("skill-prompt.json", document); err != nil {
			skillPromptCompileError = err
			return
		}
		for _, fragment := range []string{"", "#/$defs/getRequest", "#/$defs/saveRequest", "#/$defs/resetRequest"} {
			schema, err := compiler.Compile("skill-prompt.json" + fragment)
			if err != nil {
				skillPromptCompileError = err
				return
			}
			skillPromptSchemas[fragment] = schema
		}
	})
	if skillPromptCompileError != nil {
		return skillPromptCompileError
	}
	schema := skillPromptSchemas[fragment]
	if schema == nil {
		return fmt.Errorf("SCHEMA_UNKNOWN")
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err == nil {
		err = schema.Validate(value)
	}
	if err != nil {
		return fmt.Errorf("SKILL_INPUT_INVALID: %w", err)
	}
	return nil
}
