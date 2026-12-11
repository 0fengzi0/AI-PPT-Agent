package schemas

import (
	"bytes"
	"fmt"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// These URLs identify embedded resources; they are never fetched. Relative
// filenames would tie $ref resolution to the application's launch directory,
// where Unicode, spaces and percent signs can produce different resource keys.
const embeddedSchemaBaseURL = "https://ai-ppt-agent.local/schemas/embedded/"

type embeddedSchemaLoader struct{}

func (embeddedSchemaLoader) Load(location string) (any, error) {
	return nil, fmt.Errorf("SCHEMA_NOT_FOUND: unregistered embedded resource %s", location)
}

func newEmbeddedCompiler(name string, raw []byte) (*jsonschema.Compiler, string, error) {
	document, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, "", err
	}
	location := embeddedSchemaBaseURL + name
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(embeddedSchemaLoader{})
	if err := compiler.AddResource(location, document); err != nil {
		return nil, "", err
	}
	return compiler, location, nil
}
