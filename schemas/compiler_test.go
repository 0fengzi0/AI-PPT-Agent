package schemas

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEmbeddedSchemasRejectUnregisteredReferences(t *testing.T) {
	for _, ref := range []string{"missing.json", "file:///unregistered.json", "https://example.invalid/unregistered.json"} {
		t.Run(ref, func(t *testing.T) {
			raw, err := json.Marshal(map[string]string{"$ref": ref})
			if err != nil {
				t.Fatal(err)
			}
			compiler, location, err := newEmbeddedCompiler("test.json", raw)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := compiler.Compile(location); err == nil || !strings.Contains(err.Error(), "SCHEMA_NOT_FOUND: unregistered embedded resource") {
				t.Fatalf("must reject external loading: %v", err)
			}
		})
	}
}
