package application

import (
	"strings"
	"testing"
)

func TestModelJSONRejectsTrailingValuesAndUnknownFields(t *testing.T) {
	for _, raw := range []string{
		`{"explanation":"已检查"} {"commands":[]}`,
		`{"explanation":"已检查"} null`,
		`{"explanation":"已检查","script":"unexpected"}`,
		`{"explanation":"已检查"} trailing`,
	} {
		var out struct {
			Explanation string `json:"explanation"`
		}
		if err := decodeStrict([]byte(raw), &out); err == nil || !strings.HasPrefix(err.Error(), "AI_OUTPUT_INVALID:") {
			t.Fatalf("untrusted response accepted: %s, %v", raw, err)
		}
	}
	var out struct {
		Explanation string `json:"explanation"`
	}
	if err := decodeStrict([]byte(`{"explanation":"已检查"}`+" \n "), &out); err != nil || out.Explanation != "已检查" {
		t.Fatalf("one JSON response rejected: %+v, %v", out, err)
	}
}
