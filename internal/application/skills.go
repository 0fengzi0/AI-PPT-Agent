package application

import (
	"ai-ppt-agent/schemas"
	"encoding/json"
	"fmt"
)

func (s *Service) skillInvoke(method string, raw []byte) (any, error) {
	fragment := map[string]string{"Skill.Get": "getRequest", "Skill.Save": "saveRequest", "Skill.Reset": "resetRequest"}[method]
	if fragment != "" {
		if err := schemas.ValidateSkillPrompt(raw, "#/$defs/"+fragment); err != nil {
			return nil, err
		}
	}
	var request struct {
		ID             string `json:"id"`
		Instructions   string `json:"instructions"`
		ExpectedDigest string `json:"expectedDigest"`
	}
	if err := json.Unmarshal(raw, &request); err != nil {
		return nil, err
	}
	switch method {
	case "Skill.List":
		return s.Skills.List(), nil
	case "Skill.Get":
		return s.Skills.Get(request.ID)
	case "Skill.Save":
		return s.Skills.SaveInstructions(request.ID, request.Instructions, request.ExpectedDigest)
	case "Skill.Reset":
		return s.Skills.ResetInstructions(request.ID, request.ExpectedDigest)
	default:
		return nil, fmt.Errorf("METHOD_NOT_FOUND: %s", method)
	}
}
