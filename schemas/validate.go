package schemas

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"sync"
)

//go:embed deck.schema.json
var DeckJSON []byte

//go:embed asset-recovery.schema.json
var AssetRecoveryJSON []byte
var recoveryOnce sync.Once
var recoverySchema *jsonschema.Schema
var recoveryCompileError error

//go:embed reconstruction-input.schema.json
var ReconstructionInputJSON []byte
var reconstructionOnce sync.Once
var reconstructionSchema *jsonschema.Schema
var reconstructionCompileError error

//go:embed reference-image.schema.json
var ReferenceImageJSON []byte
var referenceOnce sync.Once
var referenceSchemas map[string]*jsonschema.Schema
var referenceCompileError error

func ValidateReferenceImage(raw []byte, fragment string) error {
	referenceOnce.Do(func() {
		referenceSchemas = map[string]*jsonschema.Schema{}
		document, e := jsonschema.UnmarshalJSON(bytes.NewReader(ReferenceImageJSON))
		if e != nil {
			referenceCompileError = e
			return
		}
		compiler := jsonschema.NewCompiler()
		if e = compiler.AddResource("reference-image.json", document); e != nil {
			referenceCompileError = e
			return
		}
		for _, f := range []string{"#/$defs/importRequest", "#/$defs/generationInput"} {
			sch, err := compiler.Compile("reference-image.json" + f)
			if err != nil {
				referenceCompileError = err
				return
			}
			referenceSchemas[f] = sch
		}
	})
	if referenceCompileError != nil {
		return referenceCompileError
	}
	sch := referenceSchemas[fragment]
	if sch == nil {
		return fmt.Errorf("SCHEMA_UNKNOWN")
	}
	value, e := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if e == nil {
		e = sch.Validate(value)
	}
	if e != nil {
		return fmt.Errorf("REFERENCE_INPUT_INVALID: %w", e)
	}
	return nil
}

func ValidateReconstructionInput(raw []byte) error {
	reconstructionOnce.Do(func() {
		document, e := jsonschema.UnmarshalJSON(bytes.NewReader(ReconstructionInputJSON))
		if e != nil {
			reconstructionCompileError = e
			return
		}
		compiler := jsonschema.NewCompiler()
		if e = compiler.AddResource("reconstruction-input.json", document); e != nil {
			reconstructionCompileError = e
			return
		}
		reconstructionSchema, reconstructionCompileError = compiler.Compile("reconstruction-input.json")
	})
	if reconstructionCompileError != nil {
		return reconstructionCompileError
	}
	value, e := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if e != nil {
		return fmt.Errorf("RECONSTRUCTION_INPUT_INVALID: %w", e)
	}
	if e = reconstructionSchema.Validate(value); e != nil {
		return fmt.Errorf("RECONSTRUCTION_INPUT_INVALID: %w", e)
	}
	return nil
}

func ValidateAssetRecovery(raw []byte) error {
	recoveryOnce.Do(func() {
		document, e := jsonschema.UnmarshalJSON(bytes.NewReader(AssetRecoveryJSON))
		if e != nil {
			recoveryCompileError = e
			return
		}
		compiler := jsonschema.NewCompiler()
		if e = compiler.AddResource("asset-recovery.json", document); e != nil {
			recoveryCompileError = e
			return
		}
		recoverySchema, recoveryCompileError = compiler.Compile("asset-recovery.json")
	})
	if recoveryCompileError != nil {
		return recoveryCompileError
	}
	value, e := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if e != nil {
		return fmt.Errorf("ASSET_RECOVERY_INVALID: %w", e)
	}
	if e = recoverySchema.Validate(value); e != nil {
		return fmt.Errorf("ASSET_RECOVERY_INVALID: %w", e)
	}
	return nil
}

var once sync.Once
var compiled map[string]*jsonschema.Schema
var compileError error

func initialize() {
	compiled = map[string]*jsonschema.Schema{}
	document, e := jsonschema.UnmarshalJSON(bytes.NewReader(DeckJSON))
	if e != nil {
		compileError = e
		return
	}
	c := jsonschema.NewCompiler()
	if e = c.AddResource("deck.json", document); e != nil {
		compileError = e
		return
	}
	for _, f := range []string{"", "#/$defs/slide", "#/$defs/node"} {
		sch, e := c.Compile("deck.json" + f)
		if e != nil {
			compileError = e
			return
		}
		compiled[f] = sch
	}
}
func Validate(raw []byte, fragment string) error {
	once.Do(initialize)
	if compileError != nil {
		return compileError
	}
	schema := compiled[fragment]
	if schema == nil {
		return fmt.Errorf("SCHEMA_UNKNOWN")
	}
	value, e := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if e != nil {
		return fmt.Errorf("SCHEMA_INVALID: %w", e)
	}
	if e = schema.Validate(value); e != nil {
		return fmt.Errorf("SCHEMA_INVALID: %w", e)
	}
	return nil
}
func ValidateValue(v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return Validate(b, "")
}
