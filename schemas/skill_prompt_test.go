package schemas

import (
	"os"
	"strings"
	"testing"
)

func TestSkillPromptSchemaExamplesAndInvalidRequests(t *testing.T) {
	for _, name := range []string{"get", "save", "reset"} {
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile("../examples/skill-prompts/" + name + ".request.json")
			if err != nil {
				t.Fatal(err)
			}
			for _, fragment := range []string{"", "#/$defs/" + name + "Request"} {
				if err := ValidateSkillPrompt(raw, fragment); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	for _, test := range []struct{ fragment, raw string }{
		{"getRequest", `{}`},
		{"getRequest", `{"id":"requirement-analysis","unknown":true}`},
		{"saveRequest", `{"id":"requirement-analysis","instructions":"missing base digest"}`},
		{"saveRequest", `{"id":"requirement-analysis","instructions":"","expectedDigest":"` + strings.Repeat("0", 64) + `"}`},
		{"resetRequest", `{"id":"requirement-analysis","expectedDigest":"not-a-digest"}`},
	} {
		if err := ValidateSkillPrompt([]byte(test.raw), "#/$defs/"+test.fragment); err == nil {
			t.Fatalf("invalid request accepted: %s", test.raw)
		}
	}
}
