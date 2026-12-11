package skills

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"reflect"
	"sort"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Resource URLs are identities only. No schema may load from disk or network.
const contractBaseURL = "https://ai-ppt-agent.local/skillpacks/"

type denySchemaLoader struct{}

func (denySchemaLoader) Load(location string) (any, error) {
	return nil, fmt.Errorf("SKILL_SCHEMA_NOT_FOUND: unregistered resource %s", location)
}

type contractResources struct {
	compiler *jsonschema.Compiler
	raw      map[string][]byte
	deps     map[string][]string
}

func loadContracts(files fs.FS, deckSchema []byte) (*contractResources, error) {
	names, err := fs.Glob(files, "schemas/*.json")
	if err != nil {
		return nil, err
	}
	c := &contractResources{compiler: jsonschema.NewCompiler(), raw: map[string][]byte{}, deps: map[string][]string{}}
	c.compiler.UseLoader(denySchemaLoader{})
	for _, name := range names {
		if !schemaPathAllowed(name) || name == "schemas/deck.schema.json" {
			return nil, fmt.Errorf("SKILL_SCHEMA_INVALID: %s", name)
		}
		c.raw[name], err = fs.ReadFile(files, name)
		if err != nil {
			return nil, err
		}
	}
	// Reuse the authoritative Scene contract without copying it into skillpacks.
	c.raw["schemas/deck.schema.json"] = bytes.Clone(deckSchema)
	for name, raw := range c.raw {
		document, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("SKILL_SCHEMA_INVALID: %s: %w", name, err)
		}
		deps := map[string]bool{}
		if err := c.dependencies(document, name, true, deps); err != nil {
			return nil, err
		}
		for dep := range deps {
			c.deps[name] = append(c.deps[name], dep)
		}
		sort.Strings(c.deps[name])
		if err = c.compiler.AddResource(contractBaseURL+name, document); err != nil {
			return nil, fmt.Errorf("SKILL_SCHEMA_INVALID: %s: %w", name, err)
		}
	}
	return c, nil
}

// Reject aliases and out-of-package references so the compiler and the digest
// traverse the same closed set of resources. Nested IDs are not used by these
// contracts and would introduce a second reference-resolution base.
func (c *contractResources) dependencies(value any, name string, root bool, deps map[string]bool) error {
	switch value := value.(type) {
	case map[string]any:
		if id, ok := value["$id"]; ok && (!root || id != contractBaseURL+name) {
			return fmt.Errorf("SKILL_SCHEMA_INVALID: noncanonical $id in %s", name)
		}
		for _, keyword := range []string{"$ref", "$dynamicRef", "$recursiveRef"} {
			if ref, ok := value[keyword].(string); ok {
				base, _ := url.Parse(contractBaseURL + name)
				relative, err := url.Parse(ref)
				if err != nil {
					return fmt.Errorf("SKILL_SCHEMA_INVALID: invalid %s in %s", keyword, name)
				}
				resolved := base.ResolveReference(relative)
				resolved.Fragment, resolved.RawFragment = "", ""
				target := strings.TrimPrefix(resolved.String(), contractBaseURL)
				if _, ok := c.raw[target]; !ok {
					return fmt.Errorf("SKILL_SCHEMA_NOT_FOUND: %s references %s", name, ref)
				}
				deps[target] = true
			}
		}
		for _, child := range value {
			if err := c.dependencies(child, name, false, deps); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range value {
			if err := c.dependencies(child, name, false, deps); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *contractResources) compile(ref string) (*jsonschema.Schema, error) {
	name, _, _ := strings.Cut(ref, "#")
	if _, ok := c.raw[name]; !ok || !schemaPathAllowed(ref) {
		return nil, fmt.Errorf("SKILL_SCHEMA_NOT_FOUND: %s", ref)
	}
	sch, err := c.compiler.Compile(contractBaseURL + ref)
	if err != nil {
		return nil, fmt.Errorf("SKILL_SCHEMA_INVALID: %s: %w", ref, err)
	}
	return sch, nil
}

func (c *contractResources) digest(skill Skill) (string, error) {
	resources := map[string]string{}
	var visit func(string)
	visit = func(name string) {
		if _, seen := resources[name]; seen {
			return
		}
		sum := sha256.Sum256(c.raw[name])
		resources[name] = hex.EncodeToString(sum[:])
		for _, dep := range c.deps[name] {
			visit(dep)
		}
	}
	for _, ref := range []string{skill.InputSchema, skill.OutputSchema} {
		name, _, _ := strings.Cut(ref, "#")
		visit(name)
	}
	// Prompt bytes and customization state have their own optimistic-edit digest.
	skill.Digest, skill.ContractDigest, skill.Instructions = "", "", ""
	skill.Customized = false
	data, err := json.Marshal(struct {
		Skill     Skill             `json:"skill"`
		Resources map[string]string `json:"resources"`
	}{skill, resources})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func bindingKey(skill Skill) string {
	skill.Instructions = ""
	raw, _ := json.Marshal(skill)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// bindingsLocked returns registry-owned metadata. Caller-supplied capabilities,
// schema paths and digests cannot grant permissions or select another contract.
func (r *Registry) bindingsLocked(refs any, allowAccepted bool) ([]Skill, error) {
	list, ok := refs.([]Skill)
	if !ok || len(list) == 0 {
		return nil, fmt.Errorf("SKILL_BINDING_INVALID: expected nonempty []Skill")
	}
	bound := make([]Skill, 0, len(list))
	seen := map[string]bool{}
	for _, supplied := range list {
		current, err := r.resolveLocked(supplied.ID)
		if err != nil || seen[supplied.ID] {
			return nil, fmt.Errorf("SKILL_BINDING_INVALID: %s", supplied.ID)
		}
		seen[supplied.ID] = true
		if supplied.Instructions != "" {
			sum := sha256.Sum256([]byte(supplied.Instructions))
			if hex.EncodeToString(sum[:]) != supplied.Digest {
				return nil, fmt.Errorf("SKILL_BINDING_INVALID: instructions differ for %s", supplied.ID)
			}
		}
		supplied.Instructions, current.Instructions = "", ""
		// Keep an already-paid result when its validated prompt is edited while
		// the provider is running. A fabricated or merely observed old digest is
		// insufficient: this exact binding must have passed input validation.
		if allowAccepted && r.accepted[bindingKey(supplied)] {
			current.Digest, current.Customized = supplied.Digest, supplied.Customized
		}
		if !reflect.DeepEqual(supplied, current) {
			return nil, fmt.Errorf("SKILL_BINDING_INVALID: stale or altered metadata for %s", supplied.ID)
		}
		bound = append(bound, current)
	}
	return bound, nil
}

// ValidateStepInput validates the actual business payload, not a prompt hash or
// a lossy wrapper. The runner authorizes the tool independently.
func (r *Registry) ValidateStepInput(refs any, raw []byte) error {
	return r.validateStep(refs, raw, false)
}

// ValidateStepOutput applies only to a successful callback result. Partial
// checkpoints and failure evidence intentionally are not final step outputs.
func (r *Registry) ValidateStepOutput(refs any, raw []byte) error {
	return r.validateStep(refs, raw, true)
}

func (r *Registry) validateStep(refs any, raw []byte, output bool) error {
	// Input validation also records the frozen binding before external work.
	r.mu.Lock()
	defer r.mu.Unlock()
	bound, err := r.bindingsLocked(refs, output)
	if err != nil {
		return err
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("SKILL_CONTRACT_INVALID: invalid JSON: %w", err)
	}
	for _, skill := range bound {
		ref, direction := skill.InputSchema, "input"
		if output {
			ref, direction = skill.OutputSchema, "output"
		}
		sch := r.schemas[ref]
		if sch == nil {
			return fmt.Errorf("SKILL_SCHEMA_NOT_FOUND: %s", ref)
		}
		if err = sch.Validate(value); err != nil {
			return fmt.Errorf("SKILL_CONTRACT_INVALID: %s %s: %w", skill.ID, direction, err)
		}
	}
	if !output {
		for _, skill := range bound {
			r.accepted[bindingKey(skill)] = true
		}
	}
	return nil
}
