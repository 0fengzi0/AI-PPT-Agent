package providers

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Usage struct {
	Input  int `json:"inputTokens"`
	Output int `json:"outputTokens"`
}

func (m *Manager) request(ctx context.Context, c Config, key, path string, body any) (map[string]json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(c.Timeout)*time.Second)
	defer cancel()
	b, e := json.Marshal(body)
	if e != nil {
		return nil, e
	}
	req, e := http.NewRequestWithContext(ctx, "POST", Endpoint(c.BaseURL, path), bytes.NewReader(b))
	if e != nil {
		return nil, fmt.Errorf("PROVIDER_REQUEST_INVALID")
	}
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	res, e := m.HTTP.Do(req)
	if e != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("PROVIDER_INTERRUPTED: %v；远端可能已处理请求，请确认后重试", ctx.Err())
		}
		return nil, fmt.Errorf("PROVIDER_NETWORK_FAILED: 无法连接配置服务")
	}
	defer res.Body.Close()
	payload, e := io.ReadAll(io.LimitReader(res.Body, (64<<20)+1))
	if e != nil || len(payload) > 64<<20 {
		return nil, fmt.Errorf("PROVIDER_RESPONSE_TOO_LARGE")
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("PROVIDER_HTTP_%d: 请检查地址、模型、参数、密钥或服务额度", res.StatusCode)
	}
	var out map[string]json.RawMessage
	if json.Unmarshal(payload, &out) != nil {
		return nil, fmt.Errorf("PROVIDER_RESPONSE_INVALID: 预期 JSON 响应")
	}
	return out, nil
}
func (m *Manager) credentials(id string) (Config, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.load(id)
}
func (m *Manager) Text(ctx context.Context, id, prompt, dataURL string) (string, Usage, error) {
	var images []ImageInput
	if dataURL != "" {
		images = []ImageInput{{DataURL: dataURL}}
	}
	return m.TextImages(ctx, id, prompt, images)
}

// TextImages preserves the order and identity of explicitly approved images.
// It never fetches URLs or silently drops images to fit a provider's limits.
func (m *Manager) TextImages(ctx context.Context, id, prompt string, images []ImageInput) (string, Usage, error) {
	c, key, e := m.credentials(id)
	if e != nil {
		return "", Usage{}, e
	}
	return m.textImages(ctx, c, key, prompt, images)
}

func (m *Manager) textImages(ctx context.Context, c Config, key, prompt string, images []ImageInput) (string, Usage, error) {
	if e := ValidateImageInputs(images); e != nil {
		return "", Usage{}, e
	}
	if c.Mode == "images" {
		return "", Usage{}, fmt.Errorf("CAPABILITY_MISMATCH")
	}
	body := map[string]any{"model": c.Model}
	for k, v := range c.Parameters {
		body[k] = v
	}
	path := "chat/completions"
	if c.Mode == "responses" {
		path = "responses"
		content := []any{map[string]any{"type": "input_text", "text": prompt}}
		for _, image := range images {
			if image.Label != "" {
				content = append(content, map[string]any{"type": "input_text", "text": image.Label})
			}
			content = append(content, map[string]any{"type": "input_image", "image_url": image.DataURL})
		}
		body["input"] = []any{map[string]any{"role": "user", "content": content}}
	} else {
		var content any = prompt
		if len(images) > 0 {
			parts := []any{map[string]any{"type": "text", "text": prompt}}
			for _, image := range images {
				if image.Label != "" {
					parts = append(parts, map[string]any{"type": "text", "text": image.Label})
				}
				parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": image.DataURL}})
			}
			content = parts
		}
		body["messages"] = []any{map[string]any{"role": "user", "content": content}}
	}
	out, e := m.request(ctx, c, key, path, body)
	if e != nil {
		return "", Usage{}, e
	}
	var u struct {
		Input      int `json:"input_tokens"`
		Output     int `json:"output_tokens"`
		Prompt     int `json:"prompt_tokens"`
		Completion int `json:"completion_tokens"`
	}
	_ = json.Unmarshal(out["usage"], &u)
	usage := Usage{u.Input + u.Prompt, u.Output + u.Completion}
	text := ""
	if c.Mode == "responses" {
		var entries []struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		_ = json.Unmarshal(out["output"], &entries)
		for _, v := range entries {
			for _, part := range v.Content {
				if part.Type == "output_text" {
					text += part.Text
				}
			}
		}
	} else {
		var choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		}
		_ = json.Unmarshal(out["choices"], &choices)
		if len(choices) > 0 {
			text = choices[0].Message.Content
		}
	}
	if strings.TrimSpace(text) == "" {
		return "", usage, fmt.Errorf("PROVIDER_EMPTY_TEXT: 响应中没有可用的文本")
	}
	return text, usage, nil
}
func (m *Manager) Image(ctx context.Context, prompt string) ([]byte, Usage, error) {
	c, key, e := m.credentials("image")
	if e != nil {
		return nil, Usage{}, e
	}
	body := map[string]any{"model": c.Model, "prompt": prompt}
	for k, v := range c.Parameters {
		body[k] = v
	}
	out, e := m.request(ctx, c, key, "images/generations", body)
	if e != nil {
		return nil, Usage{}, e
	}
	var entries []struct {
		Base64 string `json:"b64_json"`
		URL    string `json:"url"`
	}
	if json.Unmarshal(out["data"], &entries) != nil || len(entries) == 0 {
		return nil, Usage{}, fmt.Errorf("PROVIDER_EMPTY_IMAGE")
	}
	var b []byte
	if entries[0].Base64 != "" {
		b, e = base64.StdEncoding.DecodeString(entries[0].Base64)
	} else if entries[0].URL != "" {
		u, err := url.Parse(entries[0].URL)
		if err != nil || u.Scheme != "https" || u.User != nil {
			return nil, Usage{}, fmt.Errorf("PROVIDER_IMAGE_URL_INVALID: 仅接受无凭据 HTTPS 图片链接")
		}
		downloadCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(downloadCtx, "GET", u.String(), nil)
		res, err := m.HTTP.Do(req)
		if err != nil {
			return nil, Usage{}, fmt.Errorf("PROVIDER_IMAGE_DOWNLOAD_FAILED")
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return nil, Usage{}, fmt.Errorf("PROVIDER_IMAGE_DOWNLOAD_FAILED")
		}
		b, e = io.ReadAll(io.LimitReader(res.Body, (32<<20)+1))
	}
	if e != nil || len(b) > 32<<20 {
		return nil, Usage{}, fmt.Errorf("PROVIDER_IMAGE_INVALID")
	}
	cfg, _, e := image.DecodeConfig(bytes.NewReader(b))
	if e != nil || cfg.Width > 16384 || cfg.Height > 16384 || cfg.Width*cfg.Height > 40000000 {
		return nil, Usage{}, fmt.Errorf("PROVIDER_IMAGE_INVALID: 当前支持 PNG/JPEG 位图")
	}
	return b, Usage{}, nil
}
func visionProbe() (string, string) {
	var b [1]byte
	_, _ = rand.Read(b[:])
	return visionProbeAt(int(b[0]) % 4)
}

func visionProbeAt(idx int) (string, string) {
	colors := []color.RGBA{{220, 30, 40, 255}, {20, 170, 70, 255}, {20, 70, 230, 255}, {245, 210, 20, 255}}
	names := []string{"red", "green", "blue", "yellow"}
	im := image.NewRGBA(image.Rect(0, 0, 256, 256))
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			i := (x/128 + (y/128)*2 + idx) % 4
			im.SetRGBA(x, y, colors[i])
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, im)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), names[idx]
}
