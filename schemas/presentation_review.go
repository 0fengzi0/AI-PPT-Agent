package schemas

import (
	"bytes"
	_ "embed"
	"fmt"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

//go:embed presentation-review.schema.json
var PresentationReviewJSON []byte

var presentationReviewOnce sync.Once
var presentationReviewSchemas map[string]*jsonschema.Schema
var presentationReviewCompileError error

func ValidatePresentationReview(raw []byte, fragment string) error {
	presentationReviewOnce.Do(func() {
		presentationReviewSchemas = map[string]*jsonschema.Schema{}
		document, err := jsonschema.UnmarshalJSON(bytes.NewReader(PresentationReviewJSON))
		if err != nil {
			presentationReviewCompileError = err
			return
		}
		compiler := jsonschema.NewCompiler()
		if err = compiler.AddResource("presentation-review.json", document); err != nil {
			presentationReviewCompileError = err
			return
		}
		for _, f := range []string{"#/$defs/captureRequest", "#/$defs/runInput", "#/$defs/screenshot"} {
			sch, err := compiler.Compile("presentation-review.json" + f)
			if err != nil {
				presentationReviewCompileError = err
				return
			}
			presentationReviewSchemas[f] = sch
		}
	})
	if presentationReviewCompileError != nil {
		return presentationReviewCompileError
	}
	sch := presentationReviewSchemas[fragment]
	if sch == nil {
		return fmt.Errorf("SCHEMA_UNKNOWN")
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err == nil {
		err = sch.Validate(value)
	}
	if err != nil {
		return fmt.Errorf("REVIEW_INPUT_INVALID: %w", err)
	}
	return nil
}
