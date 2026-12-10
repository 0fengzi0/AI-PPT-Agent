package skills

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

const MaxInstructionsBytes = 256 * 1024

// InstructionStore keeps user overrides in the application's local settings.
type InstructionStore interface {
	GetSetting(string, any) error
	SetSetting(string, any) error
	DeleteSetting(string) error
}

type Detail struct {
	Skill
	OriginalInstructions string `json:"originalInstructions"`
}

func cloneSkill(skill Skill) Skill {
	clone := func(values []string) []string {
		if values == nil {
			return nil
		}
		return append([]string{}, values...)
	}
	skill.Capabilities = clone(skill.Capabilities)
	skill.Tools = clone(skill.Tools)
	skill.RequiredCapabilities = clone(skill.RequiredCapabilities)
	skill.AllowedTools = clone(skill.AllowedTools)
	return skill
}

func instructionsKey(id string) string { return "skill.instructions." + id }

func validateInstructions(body string) error {
	if strings.TrimSpace(body) == "" {
		return fmt.Errorf("SKILL_PROMPT_EMPTY: 提示词不能为空")
	}
	if len(body) > MaxInstructionsBytes {
		return fmt.Errorf("SKILL_PROMPT_TOO_LARGE: 提示词不能超过256 KiB")
	}
	return nil
}

func (r *Registry) applyInstructions(index int, body string) {
	skill := &r.list[index]
	skill.Instructions = body
	skill.Customized = body != r.original[skill.ID]
	digest := sha256.Sum256([]byte(body))
	skill.Digest = hex.EncodeToString(digest[:])
}

func NewWithStore(store InstructionStore) (*Registry, error) {
	if store == nil {
		return nil, fmt.Errorf("SKILL_STORAGE_UNAVAILABLE: 无法保存提示词")
	}
	r, err := New()
	if err != nil {
		return nil, err
	}
	r.store = store
	for i, skill := range r.list {
		var body string
		err := store.GetSetting(instructionsKey(skill.ID), &body)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("SKILL_PROMPT_LOAD_FAILED: %s: %w", skill.ID, err)
		}
		if err = validateInstructions(body); err != nil {
			return nil, fmt.Errorf("%w (%s)", err, skill.ID)
		}
		r.applyInstructions(i, body)
	}
	return r, nil
}

func (r *Registry) Get(id string) (Detail, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	skill, err := r.resolveLocked(id)
	if err != nil {
		return Detail{}, err
	}
	return Detail{Skill: skill, OriginalInstructions: r.original[id]}, nil
}

func (r *Registry) SaveInstructions(id, body, expectedDigest string) (Detail, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.saveInstructionsLocked(id, body, expectedDigest)
}

func (r *Registry) ResetInstructions(id, expectedDigest string) (Detail, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.saveInstructionsLocked(id, r.original[id], expectedDigest)
}

func (r *Registry) saveInstructionsLocked(id, body, expectedDigest string) (Detail, error) {
	index := -1
	for i, skill := range r.list {
		if skill.ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return Detail{}, fmt.Errorf("SKILL_NOT_FOUND: %s", id)
	}
	if expectedDigest == "" {
		return Detail{}, fmt.Errorf("SKILL_REVISION_REQUIRED: 请重新打开提示词后保存")
	}
	if r.list[index].Digest != expectedDigest {
		return Detail{}, fmt.Errorf("SKILL_PROMPT_CONFLICT: 提示词已更新，请重新打开后修改")
	}
	if err := validateInstructions(body); err != nil {
		return Detail{}, err
	}
	if r.store == nil {
		return Detail{}, fmt.Errorf("SKILL_STORAGE_UNAVAILABLE: 无法保存提示词")
	}
	var err error
	if body == r.original[id] {
		err = r.store.DeleteSetting(instructionsKey(id))
	} else {
		err = r.store.SetSetting(instructionsKey(id), body)
	}
	if err != nil {
		return Detail{}, fmt.Errorf("SKILL_PROMPT_SAVE_FAILED: 保存失败，修改仍保留在编辑框中: %w", err)
	}
	r.applyInstructions(index, body)
	return Detail{Skill: cloneSkill(r.list[index]), OriginalInstructions: r.original[id]}, nil
}
