package schemas

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestPresentationReviewRequestContract(t *testing.T) {
	raw, err := os.ReadFile("../examples/presentation-review/run.input.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = ValidatePresentationReview(raw, "#/$defs/runInput"); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(map[string]any){
		func(v map[string]any) { v["baseRevision"] = 0 },
		func(v map[string]any) { v["snapshot"] = map[string]any{} },
		func(v map[string]any) { v["connections"] = []any{} },
		func(v map[string]any) { v["prompt"] = strings.Repeat("中", 30001) },
		func(v map[string]any) { v["review"].(map[string]any)["screenshots"] = []any{} },
		func(v map[string]any) { delete(v["review"].(map[string]any), "providerRevision") },
		func(v map[string]any) { v["review"].(map[string]any)["providerRevision"] = 0 },
		func(v map[string]any) {
			r := v["review"].(map[string]any)
			r["screenshots"] = append(r["screenshots"].([]any), r["screenshots"].([]any)[0])
		},
		func(v map[string]any) {
			v["review"].(map[string]any)["screenshots"].([]any)[0].(map[string]any)["sceneDigest"] = "not-bound"
		},
	} {
		var value map[string]any
		if err = json.Unmarshal(raw, &value); err != nil {
			t.Fatal(err)
		}
		mutate(value)
		changed, _ := json.Marshal(value)
		if ValidatePresentationReview(changed, "#/$defs/runInput") == nil {
			t.Fatalf("invalid request passed: %s", changed)
		}
	}
	capture := map[string]any{"projectId": "deck-example", "baseRevision": 1, "slideId": "slide-example", "data": "aGVsbG8=", "sha256": strings.Repeat("0", 64)}
	bytes, _ := json.Marshal(capture)
	if err = ValidatePresentationReview(bytes, "#/$defs/captureRequest"); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"sha256", "data", "slideId", "baseRevision", "unknown"} {
		var value map[string]any
		json.Unmarshal(bytes, &value)
		if key == "unknown" {
			value[key] = true
		} else {
			delete(value, key)
		}
		changed, _ := json.Marshal(value)
		if ValidatePresentationReview(changed, "#/$defs/captureRequest") == nil {
			t.Fatalf("invalid capture passed: %s", changed)
		}
	}
}
