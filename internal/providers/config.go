package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Config deliberately excludes credentials and can be returned to the UI.
type Config struct {
	Revision   int                   `json:"revision"`
	ID         string                `json:"id"`
	Name       string                `json:"name"`
	BaseURL    string                `json:"baseURL"`
	Model      string                `json:"model"`
	Mode       string                `json:"apiMode"`
	Timeout    int                   `json:"timeoutSeconds"`
	Parameters map[string]any        `json:"parameters"`
	HasKey     bool                  `json:"hasKey"`
	Tests      map[string]TestResult `json:"tests"`
}
type TestResult struct {
	Status       string `json:"status"`
	Message      string `json:"message"`
	At           string `json:"at"`
	Milliseconds int64  `json:"milliseconds"`
}
type Settings interface {
	SetSetting(string, any) error
	GetSetting(string, any) error
}
type Manager struct {
	mu       sync.Mutex
	settings Settings
	HTTP     *http.Client
}

func New(s Settings) *Manager {
	return &Manager{settings: s, HTTP: &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}}
}
func validID(id string) bool { return id == "llm" || id == "vision" || id == "image" }
func validate(c *Config) error {
	if !validID(c.ID) {
		return fmt.Errorf("CONFIG_INVALID: 连接用途无效")
	}
	c.BaseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	u, e := url.Parse(c.BaseURL)
	if e != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("CONFIG_INVALID: 请填写不含账号、查询参数的 HTTP(S) API 根地址")
	}
	if strings.TrimSpace(c.Model) == "" || len(c.Model) > 200 {
		return fmt.Errorf("CONFIG_INVALID: 请填写模型名称")
	}
	if c.Timeout == 0 {
		c.Timeout = 180
	}
	if c.Timeout < 5 || c.Timeout > 1800 {
		return fmt.Errorf("CONFIG_INVALID: 超时范围为 5–1800 秒")
	}
	if c.ID == "image" {
		if c.Mode != "images" {
			return fmt.Errorf("CONFIG_INVALID: 生图连接使用 images 协议")
		}
	} else if c.Mode != "chat-completions" && c.Mode != "responses" {
		return fmt.Errorf("CONFIG_INVALID: 文本/视觉协议无效")
	}
	allowed := map[string]bool{"temperature": true, "max_tokens": true, "max_completion_tokens": true, "max_output_tokens": true, "reasoning_effort": true, "size": true, "quality": true, "output_format": true, "response_format": true}
	for k := range c.Parameters {
		if !allowed[k] {
			return fmt.Errorf("CONFIG_INVALID: 不支持的可选参数 %s", k)
		}
	}
	return nil
}
func (m *Manager) load(id string) (Config, string, error) {
	var c Config
	if !validID(id) {
		return c, "", fmt.Errorf("CONFIG_INVALID")
	}
	if e := m.settings.GetSetting("provider."+id, &c); e != nil {
		return c, "", fmt.Errorf("CONFIG_MISSING: 请先在设置中保存 %s 连接", id)
	}
	var sealed []byte
	_ = m.settings.GetSetting("credential."+id, &sealed)
	key := ""
	if len(sealed) > 0 {
		b, e := unseal(sealed)
		if e != nil {
			return c, "", fmt.Errorf("CREDENTIAL_UNAVAILABLE: 无法解锁当前系统用户的密钥，请重新填写")
		}
		key = string(b)
	}
	c.HasKey = key != ""
	return c, key, nil
}
func (m *Manager) List() []Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Config{}
	for _, id := range []string{"llm", "vision", "image"} {
		c, _, e := m.load(id)
		if e != nil {
			c = Config{ID: id, Name: map[string]string{"llm": "文本模型", "vision": "视觉模型", "image": "生图模型"}[id], Mode: "chat-completions", Timeout: 180, Parameters: map[string]any{}, Tests: map[string]TestResult{}}
			if id == "image" {
				c.Mode = "images"
			}
		}
		out = append(out, c)
	}
	return out
}
func (m *Manager) Save(c Config, key string, clear bool) (Config, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e := validate(&c); e != nil {
		return c, e
	}
	old, _, _ := m.load(c.ID)
	c.Revision = old.Revision + 1
	c.Tests = map[string]TestResult{}
	c.HasKey = old.HasKey
	if clear || key != "" {
		var b []byte
		var e error
		if !clear {
			b, e = seal([]byte(key))
			if e != nil {
				return c, fmt.Errorf("CREDENTIAL_SAVE_FAILED: 系统密钥保护失败")
			}
		}
		if e = m.settings.SetSetting("credential."+c.ID, b); e != nil {
			return c, e
		}
		c.HasKey = !clear
	}
	if e := m.settings.SetSetting("provider."+c.ID, c); e != nil {
		return c, e
	}
	return c, nil
}

// CopyTextToVision copies the already saved connection and sealed credential
// inside the backend. Credentials never travel back to the web view.
func (m *Manager) CopyTextToVision() (Config, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, _, e := m.load("llm")
	if e != nil {
		return c, e
	}
	old, _, _ := m.load("vision")
	c.ID = "vision"
	c.Name = "视觉模型（复用文本连接）"
	c.Revision = old.Revision + 1
	c.Tests = map[string]TestResult{}
	var sealed []byte
	_ = m.settings.GetSetting("credential.llm", &sealed)
	if e = m.settings.SetSetting("credential.vision", sealed); e != nil {
		return c, e
	}
	e = m.settings.SetSetting("provider.vision", c)
	return c, e
}
func Endpoint(base, path string) string {
	b := strings.TrimRight(base, "/")
	for _, p := range []string{"/chat/completions", "/responses", "/images/generations", "/models"} {
		b = strings.TrimSuffix(b, p)
	}
	return b + "/" + strings.TrimLeft(path, "/")
}
func (m *Manager) Config(id string) (Config, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, _, e := m.load(id)
	return c, e
}
func (m *Manager) record(id string, revision int, capability string, result TestResult) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	var c Config
	if m.settings.GetSetting("provider."+id, &c) != nil || c.Revision != revision {
		return false
	}
	if c.Tests == nil {
		c.Tests = map[string]TestResult{}
	}
	c.Tests[capability] = result
	return m.settings.SetSetting("provider."+id, c) == nil
}
func (m *Manager) Test(ctx context.Context, id, capability string) (TestResult, error) {
	started := time.Now()
	r := TestResult{Status: "failed", At: started.UTC().Format(time.RFC3339)}
	c, key, configErr := m.credentials(id)
	if configErr != nil {
		r.Message = configErr.Error()
		return r, nil
	}
	var err error
	switch capability {
	case "text":
		if id == "image" {
			err = fmt.Errorf("生图连接不支持文本测试")
			break
		}
		token := fmt.Sprintf("OK-%x", time.Now().UnixNano())
		var answer string
		answer, _, err = m.textImages(ctx, c, key, "只输出此字符串，不要附加其他文字："+token, nil)
		if err == nil && strings.TrimSpace(answer) != token {
			err = fmt.Errorf("服务响应可解析，但未返回测试要求的文本")
		}
	case "vision":
		if id == "image" {
			err = fmt.Errorf("生图连接不支持视觉测试")
			break
		}
		data, expected := visionProbe()
		var answer string
		answer, _, err = m.textImages(ctx, c, key, "图片中左上角方块是什么颜色？只输出英文颜色名 red、green、blue、yellow 中的一个。", []ImageInput{{DataURL: data}})
		if err == nil && strings.ToLower(strings.Trim(strings.TrimSpace(answer), ".。")) != expected {
			err = fmt.Errorf("未识别随机图片目标颜色，尚不能确认图片输入能力")
		}
	case "multi-image":
		if id == "image" {
			err = fmt.Errorf("生图连接不支持多图视觉测试")
			break
		}
		first, expectedFirst := visionProbe()
		colors := []string{"red", "green", "blue", "yellow"}
		index := 0
		for i, name := range colors {
			if name == expectedFirst {
				index = i
			}
		}
		second, expectedSecond := visionProbeAt((index + 1) % len(colors))
		var answer string
		answer, _, err = m.textImages(ctx, c, key, "按输入图片顺序，识别每张图片左上角方块的颜色。只输出两个英文颜色名组成的JSON数组，例如[\"red\",\"blue\"]。不得交换顺序或忽略第二张。", []ImageInput{{Label: "图片1", DataURL: first}, {Label: "图片2", DataURL: second}})
		var got []string
		if err == nil && (json.Unmarshal([]byte(strings.TrimSpace(answer)), &got) != nil || len(got) != 2 || got[0] != expectedFirst || got[1] != expectedSecond) {
			err = fmt.Errorf("未按顺序识别两张随机图片，尚不能确认多图视觉能力")
		}
	case "image":
		if id != "image" {
			err = fmt.Errorf("请选择生图连接")
			break
		}
		var data []byte
		data, _, err = m.Image(ctx, "One small blue ceramic cup on a plain ivory background. No text, no logos. Connection capability test.")
		if err == nil && len(data) == 0 {
			err = fmt.Errorf("未获得有效图片")
		}
	default:
		err = fmt.Errorf("CAPABILITY_UNKNOWN")
	}
	if err == nil {
		r.Status = "passed"
		r.Message = "本次实际调用通过"
		if capability == "multi-image" {
			r.Message = "本次两张图片按序识别通过；更多图片的服务上限仍以实际请求为准"
		}
	} else {
		r.Message = err.Error()
	}
	r.Milliseconds = time.Since(started).Milliseconds()
	if !m.record(id, c.Revision, capability, r) {
		r.Status = "failed"
		r.Message = "PROVIDER_CONFIG_CHANGED: 测试期间连接已变化或结果保存失败，请重新测试"
	}
	return r, nil
}
