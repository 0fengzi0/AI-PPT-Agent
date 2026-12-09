package schemas

import (
	"encoding/json"
	"os"
	"testing"
)

func TestAssetRecoveryExampleAndStrictPixelContract(t *testing.T) {
	raw, e := os.ReadFile("../examples/asset-recovery/crop-sheet.request.json")
	if e != nil {
		t.Fatal(e)
	}
	if e = ValidateAssetRecovery(raw); e != nil {
		t.Fatal(e)
	}
	for _, mutate := range []func(map[string]any){
		func(v map[string]any) { v["script"] = "untrusted" },
		func(v map[string]any) { v["sheetSizePx"] = []int{800, 400, 99} },
		func(v map[string]any) { v["regions"].([]any)[0].(map[string]any)["boxPx"] = []int{0, 0, 10, 10, 99} },
		func(v map[string]any) { v["regions"].([]any)[0].(map[string]any)["boxPx"] = []float64{0, 0, 1.5, 10} },
		func(v map[string]any) { v["regions"].([]any)[0].(map[string]any)["boxPx"] = []int{0, 0, 0, 10} },
	} {
		var v map[string]any
		json.Unmarshal(raw, &v)
		mutate(v)
		b, _ := json.Marshal(v)
		if ValidateAssetRecovery(b) == nil {
			t.Fatalf("invalid request accepted: %s", b)
		}
	}
}
