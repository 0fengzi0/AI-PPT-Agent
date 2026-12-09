package schemas

import (
	"encoding/json"
	"os"
	"testing"
)

func TestReconstructionInputExplicitPermissionContract(t *testing.T) {
	raw, err := os.ReadFile("../examples/asset-recovery/reconstruct.input.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = ValidateReconstructionInput(raw); err != nil {
		t.Fatal(err)
	}
	var legacy map[string]any
	json.Unmarshal(raw, &legacy)
	delete(legacy, "sendRecoveredImages")
	b, _ := json.Marshal(legacy)
	if err = ValidateReconstructionInput(b); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(map[string]any){
		func(v map[string]any) { v["sendRecoveredImages"] = "true" },
		func(v map[string]any) { v["snapshot"] = map[string]any{} },
		func(v map[string]any) { v["recoveredAssets"] = []string{"asset-x", "asset-x"} },
		func(v map[string]any) { v["referenceAssets"] = []string{"asset-a", "asset-b"} },
		func(v map[string]any) { v["baseRevision"] = 0 },
		func(v map[string]any) { v["recoveredAssets"] = make([]string, 17) },
	} {
		var v map[string]any
		json.Unmarshal(raw, &v)
		mutate(v)
		b, _ := json.Marshal(v)
		if ValidateReconstructionInput(b) == nil {
			t.Fatal("invalid input accepted")
		}
	}
}
