package schemas

import (
	"bytes"
	_ "embed"
	"fmt"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"sync"
)

//go:embed pptx-import.schema.json
var PPTXImportJSON []byte
var pptxImportOnce sync.Once
var pptxImportSchema *jsonschema.Schema
var pptxImportError error

func ValidatePPTXImport(raw []byte) error {
	pptxImportOnce.Do(func() {
		compiler, location, err := newEmbeddedCompiler("pptx-import.json", PPTXImportJSON)
		if err != nil {
			pptxImportError = err
			return
		}
		pptxImportSchema, pptxImportError = compiler.Compile(location)
	})
	if pptxImportError != nil {
		return pptxImportError
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err == nil {
		err = pptxImportSchema.Validate(value)
	}
	if err != nil {
		return fmt.Errorf("IMPORT_INPUT_INVALID: %w", err)
	}
	return nil
}
