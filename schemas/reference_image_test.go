package schemas

import (
	"encoding/json"
	"os"
	"testing"
)

func TestReferenceImageExamplesAndStrictInputs(t *testing.T) {
	for _, test := range []struct{ file, fragment string }{
		{"upload.request.json", "#/$defs/importRequest"},
		{"generate.input.json", "#/$defs/generationInput"},
	} {
		t.Run(test.file, func(t *testing.T) {
			raw, err := os.ReadFile("../examples/reference-image/" + test.file)
			if err != nil {
				t.Fatal(err)
			}
			if err = ValidateReferenceImage(raw, test.fragment); err != nil {
				t.Fatal(err)
			}
			for _, mutate := range []func(map[string]any){
				func(v map[string]any) { v["baseRevision"] = 0 },
				func(v map[string]any) { v["slideId"] = "" },
				func(v map[string]any) { v["script"] = "untrusted" },
				func(v map[string]any) { v["connections"] = []any{} },
			} {
				var input map[string]any
				json.Unmarshal(raw, &input)
				mutate(input)
				changed, _ := json.Marshal(input)
				if ValidateReferenceImage(changed, test.fragment) == nil {
					t.Fatalf("invalid reference request accepted: %s", changed)
				}
			}
		})
	}
}
